// Copyright © 2026 Jaime C. Acosta

package library

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

func TestMediaTimelineOrdersAndVersionsScopedMonthPages(t *testing.T) {
	workspace, mux := testLibrary(t)
	for _, folder := range []string{"Album/Nested", "Albums"} {
		if err := workspace.Root.MkdirAll("files/"+folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	photo := func(name, date string) {
		t.Helper()
		if err := workspace.Root.WriteFile("files/"+name, timelineTIFF(date, "-07:00"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	photo("Album/earlier.tiff", "2021:06:30 21:00:00")
	photo("Album/Nested/later.tiff", "2021:06:30 23:00:00")
	photo("Album/next-month.tiff", "2021:07:01 01:00:00")
	photo("Albums/outside.tiff", "2021:06:30 22:00:00")
	if err := workspace.Root.WriteFile("files/Album/audio.mp3", []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	type timelinePage struct {
		Months            []mediaMonthSummary
		Total             int
		Revision          string
		WorkspaceRevision string
	}
	timeline := func(refresh string) timelinePage {
		t.Helper()
		resp := request(t, mux, "GET", "/api/media/timeline?path=Album&kind=image"+refresh, "", http.StatusOK)
		var page timelinePage
		if err := json.Unmarshal(resp.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := timeline("")
	if first.Total != 3 || len(first.Months) != 2 || first.Months[0] != (mediaMonthSummary{"2021-07", 1, 1}) || first.Months[1] != (mediaMonthSummary{"2021-06", 2, 2}) {
		t.Fatalf("unexpected month order or scoped counts: %+v", first)
	}
	if identical := timeline("&refresh=1"); identical.Revision != first.Revision {
		t.Fatalf("unchanged scan advanced the timeline revision: %+v", identical)
	}
	monthURL := "/api/media/month?path=Album&kind=image&month=2021-06&offset=1&limit=1&revision=" + first.Revision
	photo("Album/new.tiff", "2021:06:30 22:00:00")
	response := request(t, mux, "GET", monthURL, "", http.StatusOK)
	var month struct {
		Items    []datedMedia
		Total    int
		Offset   int
		Revision string
	}
	if err := json.Unmarshal(response.Body.Bytes(), &month); err != nil {
		t.Fatal(err)
	}
	if month.Total != 2 || month.Offset != 1 || month.Revision != first.Revision || len(month.Items) != 1 || month.Items[0].Path != "Album/earlier.tiff" || month.Items[0].Date.Format("2006-01-02T15:04:05Z07:00") != "2021-06-30T21:00:00-07:00" {
		t.Fatalf("unexpected month page after a direct disk change: %s", response.Body)
	}
	updated := timeline("&refresh=1")
	if updated.Total != 4 || updated.Revision == first.Revision || updated.WorkspaceRevision != first.WorkspaceRevision {
		t.Fatalf("direct disk change did not update the snapshot: %+v", updated)
	}
	retained := request(t, mux, "GET", monthURL, "", http.StatusOK)
	if retained.Body.String() != response.Body.String() {
		t.Fatalf("the prior snapshot changed after publishing an update: %s", retained.Body)
	}
	selectionURL := "/api/media/selection?path=Album&kind=image&month=2021-06&revision=" + first.Revision
	expectSelection(t, mux, selectionURL, []string{"Album/Nested/later.tiff", "Album/earlier.tiff"})
	response = request(t, mux, "GET", selectionURL+"&includeKinds=1", "", http.StatusOK)
	var selected struct {
		Paths []string
		Kinds []string
	}
	if err := json.Unmarshal(response.Body.Bytes(), &selected); err != nil ||
		!slices.Equal(selected.Paths, []string{"Album/Nested/later.tiff", "Album/earlier.tiff"}) ||
		!slices.Equal(selected.Kinds, []string{"image", "image"}) {
		t.Fatalf("unexpected selection with media types: %s, %v", response.Body, err)
	}
	if err := workspace.Root.Remove("files/Album/earlier.tiff"); err != nil {
		t.Fatal(err)
	}
	workspace.MarkChanged()
	updated = timeline("")
	if updated.Total != 3 || updated.WorkspaceRevision != "1" {
		t.Fatalf("workspace change did not update the snapshot: %+v", updated)
	}
	request(t, mux, "GET", monthURL, "", http.StatusConflict)
	request(t, mux, "GET", selectionURL, "", http.StatusConflict)
}

// The fixture only needs the TIFF directory and its EXIF strings.
func timelineTIFF(date, timezone string) []byte {
	const directory = 8
	const count = 2
	data := make([]byte, directory+2+12*count+4)
	copy(data, "II\x2a\x00")
	order := binary.LittleEndian
	order.PutUint32(data[4:], directory)
	order.PutUint16(data[directory:], count)
	for index, tag := range []struct {
		id   uint16
		text string
	}{{0x9003, date}, {0x9011, timezone}} {
		offset := directory + 2 + index*12
		order.PutUint16(data[offset:], tag.id)
		order.PutUint16(data[offset+2:], 2)
		order.PutUint32(data[offset+4:], uint32(len(tag.text)+1))
		order.PutUint32(data[offset+8:], uint32(len(data)))
		data = append(data, tag.text...)
		data = append(data, 0)
	}
	return data
}
