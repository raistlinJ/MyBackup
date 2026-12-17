// Copyright © 2026 Jaime C. Acosta

package shares

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
	if info, err := os.Stat(filepath.Join(directory, "share-link-key.json")); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected share link key permissions: %v", err)
	}
	if copied, recovered, err := store.CopyLink("alex-id", share.ID); err != nil || recovered != token || copied.Uses != 0 {
		t.Fatalf("copy did not recover the same unredeemed link: %+v, %v", copied, err)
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

func TestCopyLegacyRandomLinkKeepsOriginalAndUseLimit(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	share, _, err := store.Create("alex", "alex-id", "Photos", "folder", "read", LinkOptions{MaxUses: 2})
	if err != nil {
		t.Fatal(err)
	}
	original := randomHex(secretBytes)
	entry := store.records[share.ID]
	entry.LinkDigest = digest(original)
	if err := store.save(map[string]record{share.ID: entry}); err != nil {
		t.Fatal(err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.CopyLink("other-id", share.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("another account copied the link: %v", err)
	}
	copied, token, err := store.CopyLink("alex-id", share.ID)
	if err != nil || token == "" || token == original || copied.Uses != 0 {
		t.Fatalf("unexpected recovered legacy link: %+v, %v", copied, err)
	}
	for index, link := range []string{original, token} {
		claimed, _, _, err := store.Claim(link, nil)
		if err != nil || claimed.ID != share.ID || claimed.Uses != int64(index+1) {
			t.Fatalf("the two URLs do not share a use limit: %+v, %v", claimed, err)
		}
	}
	if _, _, _, err := store.Claim(token, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("the copied URL bypassed the use limit: %v", err)
	}
	if err := store.Revoke("alex-id", share.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.CopyLink("alex-id", share.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("revoked share URL was still recoverable: %v", err)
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

func TestConfigurableShareSessionDeadlines(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	store.now = func() time.Time { return now }
	never, day := 0, 24
	link, token, err := store.Create("alex", "alex-id", "", "folder", "read", LinkOptions{SessionHours: &never})
	if err != nil {
		t.Fatal(err)
	}
	_, first, expires, err := store.Claim(token, nil)
	if err != nil || !expires.IsZero() {
		t.Fatalf("expected a session with no deadline: %v, %v", expires, err)
	}
	now = now.Add(8 * 24 * time.Hour)
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return now }
	if session, err := store.Session(link.ID, first); err != nil || !session.SessionExpiresAt.IsZero() {
		t.Fatalf("the unbounded session did not survive restart: %v, %v", session.SessionExpiresAt, err)
	}
	if _, err := store.Session(link.ID, strings.Repeat("f", 64)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("an unknown session was accepted: %v", err)
	}
	if _, _, err := store.Update("alex-id", link.ID, LinkUpdate{SessionHours: &day}); err != nil {
		t.Fatal(err)
	}
	dayEnd := now.Add(24 * time.Hour)
	if session, err := store.Session(link.ID, first); err != nil || !session.SessionExpiresAt.Equal(dayEnd) {
		t.Fatalf("the shorter duration did not cap the active session: %v, %v", session.SessionExpiresAt, err)
	}
	if _, _, err := store.Update("alex-id", link.ID, LinkUpdate{SessionHours: &never}); err != nil {
		t.Fatal(err)
	}
	if session, err := store.Session(link.ID, first); err != nil || !session.SessionExpiresAt.Equal(dayEnd) {
		t.Fatalf("a longer duration changed an existing session: %v, %v", session.SessionExpiresAt, err)
	}
	_, second, expires, err := store.Claim(token, nil)
	if err != nil || !expires.IsZero() {
		t.Fatalf("the updated duration did not apply to the next opening: %v, %v", expires, err)
	}
	linkLifetime := time.Hour
	if _, _, err := store.Update("alex-id", link.ID, LinkUpdate{Lifetime: &linkLifetime}); err != nil {
		t.Fatal(err)
	}
	linkEnd := now.Add(linkLifetime)
	_, third, expires, err := store.Claim(token, nil)
	if err != nil || !expires.Equal(linkEnd) {
		t.Fatalf("the link deadline did not cap a new session: %v, %v", expires, err)
	}
	for _, secret := range []string{first, second, third} {
		if session, err := store.Session(link.ID, secret); err != nil || !session.SessionExpiresAt.Equal(linkEnd) {
			t.Fatalf("the link deadline did not cap a session: %v, %v", session.SessionExpiresAt, err)
		}
	}
	now = linkEnd
	for _, secret := range []string{first, second, third} {
		if _, err := store.Session(link.ID, secret); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("a session outlived its link: %v", err)
		}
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
	if !link.NeedsNewURL {
		t.Fatal("exhausted legacy link no longer has a reusable URL")
	}
	limit := int64(2)
	updated, token, err := store.Update("alex-id", id, LinkUpdate{MaxUses: &limit})
	if err != nil || token == "" || updated.ID != id || updated.NeedsNewURL || updated.Uses != 1 {
		t.Fatalf("legacy link did not reopen with a replacement URL: %+v, %v", updated, err)
	}
	if _, err := store.Session(id, secret); err != nil {
		t.Fatalf("replacing the unused link secret ended the existing guest session: %v", err)
	}
	if claimed, _, _, err := store.Claim(token, nil); err != nil || claimed.Uses != 2 {
		t.Fatalf("replacement link did not retain the prior use count: %+v, %v", claimed, err)
	}
}

func TestUpdateLinkKeepsURLAndSessions(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	link, token, err := store.Create("alex", "alex-id", "Photos", "folder", "read", LinkOptions{Lifetime: time.Hour, MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	_, first, _, err := store.Claim(token, nil)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	short := 5 * time.Minute
	limit := int64(2)
	allowUpload := true
	uploadLimit := int64(20)
	edit := LinkUpdate{MaxUses: &limit, Lifetime: &short, AllowUpload: &allowUpload, MaxUploadMB: &uploadLimit}
	if _, _, err := store.Update("other-id", link.ID, edit); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("different account updated the link: %v", err)
	}
	updated, replacement, err := store.Update("alex-id", link.ID, edit)
	if err != nil || replacement != "" || updated.Uses != 1 || *updated.MaxUses != limit || !updated.ExpiresAt.Equal(now.Add(short)) {
		t.Fatalf("unexpected updated settings: %+v, %v", updated, err)
	}
	claimed, _, _, err := store.Claim(token, nil)
	if err != nil || claimed.Uses != 2 {
		t.Fatalf("the original URL did not accept one more use: %+v, %v", claimed, err)
	}
	limit = 1
	neverExpires := time.Duration(0)
	updated, _, err = store.Update("alex-id", link.ID, LinkUpdate{MaxUses: &limit, Lifetime: &neverExpires})
	if err != nil || !updated.NeverExpires || updated.Uses != 2 || *updated.MaxUses != 1 {
		t.Fatalf("reducing a limit lost the past usage: %+v, %v", updated, err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return now }
	if _, _, _, err := store.Claim(token, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("the reduced limit accepted another claim after restart: %v", err)
	}
	if session, err := store.Session(link.ID, first); err != nil || !session.SessionExpiresAt.Equal(now.Add(short)) ||
		session.Mode != "write" || session.MaxUploadMB != uploadLimit {
		t.Fatalf("editing the link changed the already-issued session unexpectedly: %+v, %v", session, err)
	}
	limit = 0
	if _, replacement, err := store.Update("alex-id", link.ID, LinkUpdate{MaxUses: &limit}); err != nil || replacement != "" {
		t.Fatalf("changing a link to unlimited after restart replaced its URL: %v", err)
	}
	now = now.Add(short)
	if _, err := store.Session(link.ID, first); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("the old guest session was extended: %v", err)
	}
	if claimed, _, _, err := store.Claim(token, nil); err != nil || claimed.Uses != 3 {
		t.Fatalf("the unlimited link did not accept another use: %+v, %v", claimed, err)
	}
}
