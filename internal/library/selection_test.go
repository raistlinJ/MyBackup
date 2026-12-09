// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestFileSelectionIncludesAllDirectChildren(t *testing.T) {
	workspace, mux := testLibrary(t)
	for _, folder := range []string{"Album/Extras", "Empty"} {
		if err := workspace.Root.MkdirAll("files/"+folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Album/Extras/nested.txt", "other.txt"} {
		if err := workspace.Root.WriteFile("files/"+name, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := workspace.Root.Symlink("Extras", "files/Album/interior-link"); err != nil {
		t.Fatal(err)
	}
	want := []string{"Album/Extras"}
	for index := range 205 {
		name := fmt.Sprintf("Album/File %03d & copy.txt", index)
		if err := workspace.Root.WriteFile("files/"+name, nil, 0600); err != nil {
			t.Fatal(err)
		}
		want = append(want, name)
	}
	expectSelection(t, mux, "/api/files/selection?path=Album&offset=201&limit=1", want)
	expectSelection(t, mux, "/api/files/selection?path=Empty", []string{})
	request(t, mux, "GET", "/api/files/selection?path=Album/..", "", http.StatusBadRequest)
	request(t, mux, "GET", "/api/files/selection?path=Album/interior-link", "", http.StatusNotFound)
}

func TestMediaSelectionIncludesUnloadedPagesInFilteredMonth(t *testing.T) {
	workspace, mux := testLibrary(t)
	for _, folder := range []string{"Album/Trip", "Albums"} {
		if err := workspace.Root.MkdirAll("files/"+folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := workspace.Root.WriteFile("files/"+name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	const june = "2021:06:30 22:00:00"
	want := []string{"Album/z.jpg.tiff"}
	write(want[0], timelineTIFF("2021:06:30 23:00:00", "-07:00"))
	for index := range 205 {
		name := fmt.Sprintf("Album/Trip/Frame %03d.tiff", index)
		write(name, timelineTIFF(june, "-07:00"))
		want = append(want, name)
	}
	write("Albums/outside.tiff", timelineTIFF(june, "-07:00"))
	write("Album/next-month.tiff", timelineTIFF("2021:07:01 01:00:00", "-07:00"))
	// A movie header provides a capture date for exercising the media type filter.
	epoch := time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	created := time.Date(2021, 6, 15, 17, 0, 0, 0, time.UTC)
	movieHeader := []byte{0, 0, 0, 28, 'm', 'o', 'o', 'v', 0, 0, 0, 20, 'm', 'v', 'h', 'd', 1, 0, 0, 0}
	write("Album/movie.mov", binary.BigEndian.AppendUint64(movieHeader, uint64(created.Unix()-epoch.Unix())))

	resp := request(t, mux, "GET", "/api/media/timeline?path=Album&kind=image", "", http.StatusOK)
	var timeline struct{ Revision string }
	if err := json.Unmarshal(resp.Body.Bytes(), &timeline); err != nil || timeline.Revision == "" {
		t.Fatalf("invalid timeline response: %s", resp.Body)
	}
	selection := "/api/media/selection?path=Album&month=2021-06&offset=201&limit=1&revision=" + timeline.Revision
	expectSelection(t, mux, selection+"&kind=image", want)
	expectSelection(t, mux, selection+"&kind=video", []string{"Album/movie.mov"})
	expectSelection(t, mux, selection+"&kind=audio", []string{})
	request(t, mux, "GET", "/api/media/selection?month=2021-13", "", http.StatusBadRequest)
	request(t, mux, "GET", "/api/media/selection?month=2021-06&revision=unknown", "", http.StatusConflict)
}

func expectSelection(t *testing.T, mux *http.ServeMux, url string, want []string) {
	t.Helper()
	response := request(t, mux, "GET", url, "", http.StatusOK)
	var result pathSelection
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Paths == nil || !slices.Equal(result.Paths, want) {
		t.Fatalf("%s: unexpected selection of %d paths, want %d: %s", url, len(result.Paths), len(want), response.Body)
	}
}
