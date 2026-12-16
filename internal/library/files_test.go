// Copyright © 2026 Jaime C. Acosta

package library

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"mybackup/internal/storage"
)

func TestFileChecksumReadsTheCurrentOriginal(t *testing.T) {
	workspace, mux := testLibrary(t)
	catalog, err := storage.OpenCatalog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { catalog.Close() })
	workspace.SetUploadCatalog(catalog, "checksum-test")
	const name = "photo.bin"
	const data = "current file"
	if err := workspace.Root.WriteFile("files/"+name, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := workspace.Root.Stat("files/" + name)
	if err != nil {
		t.Fatal(err)
	}
	// A receipt with matching metadata must not substitute for reading the bytes.
	stale := fmt.Sprintf("%x", sha256.Sum256([]byte("previous file")))
	workspace.RememberUploadHash(t.Context(), name, stale, info)
	if got := workspace.UploadHash(t.Context(), name, info); got != stale {
		t.Fatalf("fixture failed to cache checksum: %q", got)
	}
	request(t, mux, "HEAD", "/api/file/checksum", "", http.StatusNoContent)
	response := request(t, mux, "GET", fmt.Sprintf("/api/file/checksum?path=%s&size=%d", name, len(data)), "", http.StatusOK)
	var result struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(data))) {
		t.Fatalf("unexpected fresh digest: %+v, %v", result, err)
	}
	if cache := response.Header().Get("Cache-Control"); cache != "private, no-store" {
		t.Fatalf("checksum response can be cached: %s", cache)
	}
	request(t, mux, "GET", "/api/file/checksum?path=photo.bin&size=1", "", http.StatusConflict)
	request(t, mux, "GET", "/api/file/checksum?path=missing.bin&size=1", "", http.StatusNotFound)
	request(t, mux, "GET", "/api/file/checksum?path=..%2Fprivate.bin&size=1", "", http.StatusBadRequest)
}

func TestTextPreview(t *testing.T) {
	workspace, mux := testLibrary(t)
	const markup = "<script>plain text</script>"
	const limit = 256 << 10
	for name, content := range map[string]string{
		"literal.TXT": markup, "large.log": strings.Repeat("x", limit+8),
		"opaque.bin": "original only", "binary.txt": "a\x00b",
	} {
		if err := workspace.Root.WriteFile("files/"+name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, text string
		truncated  bool
	}{{"literal.TXT", markup, false}, {"large.log", strings.Repeat("x", limit), true}} {
		response := request(t, mux, http.MethodGet, "/api/preview?path="+tc.name, "", http.StatusOK)
		var result struct {
			Text      string
			Truncated bool
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.Text != tc.text || result.Truncated != tc.truncated {
			t.Fatalf("preview %s returned %d bytes, truncated=%t", tc.name, len(result.Text), result.Truncated)
		}
	}
	request(t, mux, http.MethodGet, "/api/preview?path=opaque.bin", "", http.StatusUnsupportedMediaType)
	request(t, mux, http.MethodGet, "/api/preview?path=binary.txt", "", http.StatusUnsupportedMediaType)
}

func TestFilesSortBeforePagination(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	base := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, folder := range []string{"Album/Alley", "Album/Ridge"} {
		if err := root.MkdirAll("files/"+folder, 0700); err != nil {
			t.Fatal(err)
		}
		if err := root.Chtimes("files/"+folder, base, base); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []struct {
		name, contents string
		day            int
	}{
		{"apple.txt", "large", 2},
		{"banana.txt", "a", 1},
		{"coconut.txt", "b", 2},
	} {
		name := "files/Album/" + file.name
		if err := root.WriteFile(name, []byte(file.contents), 0600); err != nil {
			t.Fatal(err)
		}
		modified := base.AddDate(0, 0, file.day)
		if err := root.Chtimes(name, modified, modified); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name, query string
		want        []string
	}{
		{"default", "", []string{"Alley", "Ridge", "apple.txt", "banana.txt", "coconut.txt"}},
		{"reverse name", "&sort=name&order=desc", []string{"Ridge", "Alley", "coconut.txt", "banana.txt", "apple.txt"}},
		{"oldest", "&sort=modified", []string{"Alley", "Ridge", "banana.txt", "apple.txt", "coconut.txt"}},
		{"newest", "&sort=modified&order=desc", []string{"Alley", "Ridge", "apple.txt", "coconut.txt", "banana.txt"}},
		{"smallest", "&sort=size", []string{"Alley", "Ridge", "banana.txt", "coconut.txt", "apple.txt"}},
		{"largest", "&sort=size&order=desc", []string{"Alley", "Ridge", "apple.txt", "banana.txt", "coconut.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseURL := "/api/files?path=Album&limit=3" + tc.query
			expectFilePage(t, mux, baseURL, tc.want[:3], 5, 0)
			expectFilePage(t, mux, baseURL+"&offset=3", tc.want[3:], 5, 3)
		})
	}
	request(t, mux, "GET", "/api/files?sort=unknown", "", http.StatusBadRequest)
	request(t, mux, "GET", "/api/files?order=unknown", "", http.StatusBadRequest)
}

func TestFilesFilterMatchesSelection(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	if err := root.MkdirAll("files/Album/Project", 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Album/Project/Project nested.txt", "Album/Project final.TXT", "Album/Project rough.txt", "Album/summary.txt", "Project outside.txt"} {
		if err := root.WriteFile("files/"+name, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := root.Symlink("summary.txt", "files/Album/Project link"); err != nil {
		t.Fatal(err)
	}

	expectFilePage(t, mux, "/api/files?path=Album&q=PROJECT&sort=name&order=desc&limit=1&offset=1", []string{"Project rough.txt"}, 3, 1)
	expectSelection(t, mux, "/api/files/selection?path=Album&q=PROJECT&limit=1", []string{"Album/Project", "Album/Project final.TXT", "Album/Project rough.txt"})

	filter := "?path=Album&regex=1&q=" + url.QueryEscape(`^Project (final|rough)\.txt$`)
	expectFilePage(t, mux, "/api/files"+filter, []string{"Project rough.txt"}, 1, 0)
	expectSelection(t, mux, "/api/files/selection"+filter, []string{"Album/Project rough.txt"})

	filter = "?path=Album&regex=1&q=" + url.QueryEscape(`(?i)^project (final|rough)\.txt$`)
	expectFilePage(t, mux, "/api/files"+filter, []string{"Project final.TXT", "Project rough.txt"}, 2, 0)
	expectSelection(t, mux, "/api/files/selection"+filter, []string{"Album/Project final.TXT", "Album/Project rough.txt"})
	expectFilePage(t, mux, "/api/files?path=Album&q=absent&offset=60&clamp=1", nil, 0, 0)
	expectSelection(t, mux, "/api/files/selection?path=Album&q=absent", nil)

	for _, endpoint := range []string{"/api/files", "/api/files/selection"} {
		invalid := request(t, mux, "GET", endpoint+"?path=Album&regex=1&q=%5B", "", http.StatusBadRequest)
		if !strings.Contains(invalid.Body.String(), "Invalid regular expression") {
			t.Fatalf("%s: missing regular expression error: %s", endpoint, invalid.Body)
		}
		longFilter := url.QueryEscape(strings.Repeat("🌿", 512))
		request(t, mux, "GET", endpoint+"?q="+longFilter, "", http.StatusOK)
		request(t, mux, "GET", endpoint+"?q="+longFilter+"x", "", http.StatusBadRequest)
	}
}

func expectFilePage(t *testing.T, mux *http.ServeMux, address string, want []string, total, offset int) {
	t.Helper()
	response := request(t, mux, "GET", address, "", http.StatusOK)
	var page struct {
		Items  []entry
		Total  int
		Offset int
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		names = append(names, item.Name)
	}
	if !slices.Equal(names, want) || page.Total != total || page.Offset != offset {
		t.Fatalf("%s: got %v, total %d and offset %d; want %v, total %d and offset %d", address, names, page.Total, page.Offset, want, total, offset)
	}
}
