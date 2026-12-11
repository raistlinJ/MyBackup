// Copyright © 2026 Jaime C. Acosta

package library

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestFilesMatchesRequireOriginalBytes(t *testing.T) {
	work, mux := testLibrary(t)
	if err := work.Root.Mkdir("files/Elsewhere", 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, value string) {
		t.Helper()
		if err := work.Root.WriteFile("files/"+path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		work.MarkChanged()
	}
	write("photo.jpg", "aaaa")
	write("Elsewhere/renamed.jpg", "bbbb")
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("bbbb")))
	lookup := func(size int, query string) []string {
		t.Helper()
		result := request(t, mux, "POST", "/api/media/matches"+query, fmt.Sprintf(`{"originals":[{"sha256":"%s","size":%d}]}`, hash, size), http.StatusOK)
		var matches map[string][]string
		if err := json.Unmarshal(result.Body.Bytes(), &matches); err != nil {
			t.Fatal(err)
		}
		return matches[hash]
	}
	if got := lookup(4, ""); !slices.Equal(got, []string{"Elsewhere/renamed.jpg"}) {
		t.Fatal(got)
	}
	write("Elsewhere/renamed.jpg", "cccc")
	if got := lookup(4, ""); len(got) != 0 {
		t.Fatal("stale match", got)
	}
	write("photo.jpg", "bbbb")
	write("Elsewhere/renamed.jpg", "bbbb")
	got := lookup(4, "")
	slices.Sort(got)
	if !slices.Equal(got, []string{"Elsewhere/renamed.jpg", "photo.jpg"}) {
		t.Fatal(got)
	}
	write("copy.jpg", "bbbb")
	if got := lookup(4, ""); len(got) != 2 {
		t.Fatalf("badge lookup should stay bounded: %v", got)
	}
	got = lookup(4, "?copies=all")
	slices.Sort(got)
	if !slices.Equal(got, []string{"Elsewhere/renamed.jpg", "copy.jpg", "photo.jpg"}) {
		t.Fatalf("expected all verified aliases: %v", got)
	}
	request(t, mux, "POST", "/api/media/matches", `{"originals":[{"sha256":"bad"}]}`, 400)
}
