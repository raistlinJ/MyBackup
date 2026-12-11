// Copyright © 2026 Jaime C. Acosta

package library

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"testing"

	"mybackup/internal/description"
	"mybackup/internal/storage"
)

type testDescriptionModel struct{ images int }

func (m *testDescriptionModel) Ready(context.Context) error { return nil }
func (m *testDescriptionModel) Close()                      {}
func (m *testDescriptionModel) Image(context.Context, []byte) ([]float32, error) {
	m.images++
	return m.Text(context.Background(), "")
}
func (m *testDescriptionModel) Text(context.Context, string) ([]float32, error) {
	vector := make([]float32, description.Dimensions)
	vector[0] = 1
	return vector, nil
}

func TestDescriptionIndexLifecycle(t *testing.T) {
	ctx := context.Background()
	workspace, _ := testLibrary(t)
	other, _ := testLibrary(t)
	dir := t.TempDir()
	index, err := openDescriptionIndex(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { index.db.Close() })
	model := &testDescriptionModel{}
	index.model = model
	h := &handler{
		workspace: func(r *http.Request) *storage.Workspace {
			if r.URL.Query().Has("other") {
				return other
			}
			return workspace
		},
		mediaIndex: newMediaIndex(), descriptionIndex: index,
	}
	mux := http.NewServeMux()
	h.descriptionRoutes(mux)
	if err := workspace.Root.Mkdir("files/Trip", 0700); err != nil {
		t.Fatal(err)
	}
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"Trip/DSC_0001.png": photo.Bytes(), "damaged.png": []byte("damaged photo"), "notes.txt": []byte("dog")} {
		if err := workspace.Root.WriteFile("files/"+name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	status := func(query string) descriptionStatus {
		t.Helper()
		var status descriptionStatus
		response := request(t, mux, "GET", descriptionAPI+"/status"+query, "", http.StatusOK)
		if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		return status
	}
	search := func(query, body string) []datedMedia {
		t.Helper()
		var result struct{ Items []datedMedia }
		response := request(t, mux, "POST", descriptionAPI+"/search"+query, body, http.StatusOK)
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Items
	}
	if state := status(""); state.Enabled || state.Phase != "off" {
		t.Fatalf("description search should be off by default: %+v", state)
	}
	request(t, mux, "POST", descriptionAPI+"/search", `{"query":"a dog"}`, http.StatusConflict)
	request(t, mux, "PUT", descriptionAPI+"/settings", `{"enabled":true}`, http.StatusOK)
	if status("?other=1").Enabled {
		t.Fatal("enabling a library affected an unrelated vault")
	}
	if state := status(""); state.Phase != "queued" || state.Indexed != 0 {
		t.Fatalf("description indexing should be queued: %+v", state)
	}
	index.indexWorkspace(ctx, h, workspace)
	if state := status(""); state.Phase != "ready" || state.Indexed != 1 || state.Skipped != 1 || state.Total != 2 || state.Finished == "" {
		t.Fatalf("unexpected index progress: %+v", state)
	}
	if items := search("?path=Trip", `{"query":"a dog"}`); len(items) != 1 || items[0].Path != "Trip/DSC_0001.png" {
		t.Fatalf("unexpected search results: %+v", items)
	}
	if items := search("", `{"query":"a dog","through":"1980-01-01"}`); len(items) != 0 {
		t.Fatalf("returned photos outside the date range: %+v", items)
	}
	request(t, mux, "POST", descriptionAPI+"/search?other=1", `{"query":"a dog"}`, http.StatusConflict)
	index.indexWorkspace(ctx, h, workspace)
	if model.images != 1 {
		t.Fatalf("encoded unchanged photos again: %d calls", model.images)
	}

	request(t, mux, "PUT", descriptionAPI+"/settings", `{"enabled":false}`, http.StatusOK)
	request(t, mux, "POST", descriptionAPI+"/reindex", "", http.StatusConflict)
	request(t, mux, "PUT", descriptionAPI+"/settings", `{"enabled":true}`, http.StatusOK)
	if state := status(""); state.Indexed != 1 {
		t.Fatalf("toggling search discarded the existing index: %+v", state)
	}
	generation := status("").Generation
	request(t, mux, "POST", descriptionAPI+"/reindex", "", http.StatusOK)
	if state := status(""); state.Phase != "queued" || state.Indexed != 0 || state.Generation == generation {
		t.Fatalf("re-index did not clear and queue the index: %+v", state)
	}
	snapshot, err := h.mediaIndex.forWorkspace(workspace).snapshot(ctx, h, false)
	if err != nil {
		t.Fatal(err)
	}
	vector, _ := model.Text(ctx, "a dog")
	if err = index.savePhoto(ctx, workspace.Root.Name(), generation, snapshot.records["Trip/DSC_0001.png"], vector); err != nil {
		t.Fatal(err)
	}
	if state := status(""); state.Indexed != 0 {
		t.Fatalf("a stale job updated the rebuilt index: %+v", state)
	}
	index.indexWorkspace(ctx, h, workspace)
	if model.images != 2 {
		t.Fatalf("re-index did not re-encode the photo: %d calls", model.images)
	}

	if err := index.db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDescriptionIndex(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.db.Close()
	reopened.model = model
	h.descriptionIndex = reopened
	if state := status(""); !state.Enabled || state.Phase != "ready" || state.Indexed != 1 || state.Skipped != 1 {
		t.Fatalf("index status did not survive reopening: %+v", state)
	}
	if err := workspace.Root.Remove("files/Trip/DSC_0001.png"); err != nil {
		t.Fatal(err)
	}
	workspace.MarkChanged()
	reopened.indexWorkspace(ctx, h, workspace)
	if state := status(""); state.Indexed != 0 || state.Total != 1 {
		t.Fatalf("deleted photo remained indexed: %+v", state)
	}
}
