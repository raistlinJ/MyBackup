// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOneTimeClaimSurvivesRestart(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	share, token, err := store.Create("alex", "alex-id", "Photos", "folder", "write", LinkOptions{Lifetime: 24 * time.Hour, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(store.path)
	if err != nil || strings.Contains(string(data), token) {
		t.Fatalf("registry did not store the token securely: %v", err)
	}
	info, err := os.Stat(store.path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected share registry permissions: %v", err)
	}

	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	const attempts = 8
	type outcome struct {
		secret string
		err    error
	}
	results := make(chan outcome, attempts)
	var attemptsDone sync.WaitGroup
	for range attempts {
		attemptsDone.Go(func() {
			_, secret, _, err := store.Claim(token, func(owner Share) bool {
				return owner.Username == "alex" && owner.UserID == "alex-id"
			})
			results <- outcome{secret, err}
		})
	}
	attemptsDone.Wait()
	close(results)
	var secret string
	for result := range results {
		if result.err == nil {
			if secret != "" {
				t.Fatal("the same link issued two sessions")
			}
			secret = result.secret
		} else if !errors.Is(result.err, ErrUnavailable) {
			t.Fatalf("claim failed unexpectedly: %v", result.err)
		}
	}
	if secret == "" {
		t.Fatal("the link did not issue a session")
	}
	data, err = os.ReadFile(store.path)
	if err != nil || strings.Contains(string(data), secret) || strings.Contains(string(data), token) {
		t.Fatalf("registry did not store the credentials securely: %v", err)
	}

	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.Claim(token, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("reopened registry allowed a second claim: %v", err)
	}
	claimed, err := store.Session(share.ID, secret)
	if err != nil || claimed.ClaimedAt == nil || claimed.Mode != "write" || !claimed.SessionExpiresAt.Equal(claimed.ClaimedAt.Add(time.Hour)) {
		t.Fatalf("session was not restored: %+v, %v", claimed, err)
	}
	if _, err := store.Session(share.ID, strings.Repeat("0", len(secret))); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("invalid session secret unexpectedly passed: %v", err)
	}
	public, err := json.Marshal(claimed)
	if err != nil || strings.Contains(string(public), "alex") || strings.Contains(string(public), secret) || strings.Contains(string(public), "sessionExpires") {
		t.Fatalf("unexpected fields in public share: %s, %v", public, err)
	}
	if len(store.List("different-id")) != 0 || len(store.List("alex-id")) != 1 {
		t.Fatal("shares must be listed by their owner ID")
	}
	if err := store.Revoke("different-id", share.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("different account was allowed to revoke: %v", err)
	}
	if err := store.Revoke("alex-id", share.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Session(share.ID, secret); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("revocation did not invalidate the guest session: %v", err)
	}
}

func TestShareExpiryAndClaimWriteFailure(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	share, token, err := store.Create("alex", "alex-id", "report.txt", "file", "read", LinkOptions{Lifetime: 10 * time.Minute, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.Claim(token, func(Share) bool { return false }); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("an inactive owner did not block redemption: %v", err)
	}
	// Force the atomic rename to fail while preserving the saved registry.
	recoveryPath := store.path + ".original"
	if err := os.Rename(store.path, recoveryPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(store.path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.Claim(token, nil); err == nil || errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected a share registry write failure, got %v", err)
	}
	if err := os.Remove(store.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(recoveryPath, store.path); err != nil {
		t.Fatal(err)
	}
	_, secret, until, err := store.Claim(token, nil)
	if err != nil || !until.Equal(share.ExpiresAt) {
		t.Fatalf("claim after retry gave expiry %s, %v", until, err)
	}
	now = share.ExpiresAt
	if _, err := store.Session(share.ID, secret); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("session remained valid at link expiry: %v", err)
	}
	if len(store.List("alex-id")) != 0 {
		t.Fatal("expired link still listed")
	}
}

func TestLimitedAndPublicShareClaims(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	share, token, err := store.Create("alex", "alex-id", "Photos", "folder", "read", LinkOptions{Lifetime: 24 * time.Hour, MaxUses: 2})
	if err != nil {
		t.Fatal(err)
	}
	_, first, firstUntil, err := store.Claim(token, nil)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Minute)
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return now }
	secondShare, second, secondUntil, err := store.Claim(token, nil)
	if err != nil || secondShare.Uses != 2 || *secondShare.MaxUses != 2 {
		t.Fatalf("second claim did not exhaust the link: %+v, %v", secondShare, err)
	}
	if _, _, _, err := store.Claim(token, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("third claim unexpectedly succeeded: %v", err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return now }
	if session, err := store.Session(share.ID, first); err != nil || !session.SessionExpiresAt.Equal(firstUntil) {
		t.Fatalf("second claim replaced the first session: %+v, %v", session, err)
	}
	now = firstUntil
	if _, err := store.Session(share.ID, first); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("first session did not expire: %v", err)
	}
	if session, err := store.Session(share.ID, second); err != nil || !session.SessionExpiresAt.Equal(secondUntil) {
		t.Fatalf("second session ended with the first: %+v, %v", session, err)
	}
	public, publicToken, err := store.Create("alex", "alex-id", "Photos", "folder", "read", LinkOptions{})
	if err != nil || !public.NeverExpires || *public.MaxUses != 0 {
		t.Fatalf("invalid public link: %+v, %v", public, err)
	}
	_, publicSecret, _, err := store.Claim(publicToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(365 * 24 * time.Hour)
	if _, err := store.Session(public.ID, publicSecret); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("never-expiring links should still issue timed sessions: %v", err)
	}
	_, publicSecret, _, err = store.Claim(publicToken, nil)
	if err != nil {
		t.Fatalf("public link did not remain claimable: %v", err)
	}
	if err := store.Revoke("alex-id", public.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Session(public.ID, publicSecret); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("revoked public link still grants access: %v", err)
	}
}

func TestLegacyClaimedLinkKeepsItsSession(t *testing.T) {
	directory := t.TempDir()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	id := strings.Repeat("1", idBytes*2)
	secret := strings.Repeat("2", secretBytes*2)
	legacy, err := json.Marshal([]map[string]any{{
		"id": id, "ownerUsername": "alex", "ownerId": "alex-id", "path": "Photos", "kind": "folder", "mode": "read",
		"createdAt": now.Add(-time.Hour), "expiresAt": now.Add(time.Hour), "claimedAt": now.Add(-time.Minute),
		"sessionDigest": digest(secret), "sessionExpires": now.Add(59 * time.Minute),
	}})
	if err != nil {
		t.Fatal(err)
	}
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return now }
	link, err := store.Session(id, secret)
	if err != nil || link.Uses != 1 || *link.MaxUses != 1 {
		t.Fatalf("legacy session was not migrated: %+v, %v", link, err)
	}
}
