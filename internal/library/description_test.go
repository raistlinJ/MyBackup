// Copyright © 2026 Jaime C. Acosta

package library

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"mybackup/internal/description"
	"mybackup/internal/storage"
)

func TestDescriptionETA(t *testing.T) {
	for _, test := range []struct {
		name                 string
		elapsed              time.Duration
		processed, remaining int
		want                 int64
	}{
		{"warming up", 10 * time.Second, 4, 100, 0},
		{"steady pace", 20 * time.Second, 10, 35, 70},
		{"rounds up", time.Second, 5, 1, 1},
		{"finished", 10 * time.Second, 5, 0, 0},
	} {
		if got := descriptionETA(test.elapsed, test.processed, test.remaining); got != test.want {
			t.Errorf("%s: got %d seconds, want %d", test.name, got, test.want)
		}
	}
}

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

type interruptibleDescriptionModel struct {
	testDescriptionModel
	secondPhoto, stopped chan struct{}
}

func (m *interruptibleDescriptionModel) Image(ctx context.Context, jpeg []byte) ([]float32, error) {
	vector, err := m.testDescriptionModel.Image(ctx, jpeg)
	if m.images == 2 {
		close(m.secondPhoto)
		<-ctx.Done()
		close(m.stopped)
		return nil, ctx.Err()
	}
	return vector, err
}

func TestBackgroundIndexSurvivesRequestCancellationAndResumes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	workspace, _ := testLibrary(t)
	index, err := openDescriptionIndex(ctx, t.TempDir())
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	model := &interruptibleDescriptionModel{secondPhoto: make(chan struct{}), stopped: make(chan struct{})}
	index.model = model
	h := &handler{workspace: func(*http.Request) *storage.Workspace { return workspace },
		mediaIndex: newMediaIndex(), descriptionIndex: index}
	mux := http.NewServeMux()
	h.descriptionRoutes(mux)
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"files/a.png", "files/b.png"} {
		if err := workspace.Root.WriteFile(path, photo.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		index.run(ctx, h, func(_ context.Context, visit func(*storage.Workspace)) { visit(workspace) })
	}()
	defer func() { cancel(); <-done }()

	requestContext, disconnect := context.WithCancel(ctx)
	req := httptest.NewRequest(http.MethodPost, descriptionAPI+"/start", nil).WithContext(requestContext)
	disconnect()
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("disconnected start request failed: %d %s", response.Code, response.Body)
	}
	select {
	case <-model.secondPhoto:
	case <-time.After(5 * time.Second):
		t.Fatal("background indexing did not continue after the start request ended")
	}

	request(t, mux, http.MethodPost, descriptionAPI+"/stop", "", http.StatusOK)
	select {
	case <-model.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("stopping did not cancel the active job")
	}
	state, err := index.status(ctx, workspace.Root.Name())
	if err != nil || state.Enabled || state.Indexing || state.Indexed != 1 || state.IndexBytes != 2048 || state.Finished != "" {
		t.Fatalf("stopping discarded partial progress or changed search visibility: %+v %v", state, err)
	}
	request(t, mux, http.MethodPost, descriptionAPI+"/start", "", http.StatusOK)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		state, err = index.status(ctx, workspace.Root.Name())
		if err != nil {
			t.Fatal(err)
		}
		if state.Phase == "ready" {
			if state.Enabled || !state.Indexing || state.Indexed != 2 || state.IndexBytes != 4096 {
				t.Fatalf("resuming did not finish the remaining index: %+v", state)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("resumed indexing did not complete: %+v", state)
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
	if state := status(""); state.Phase != "ready" || state.Indexed != 1 || state.Skipped != 1 || state.Total != 2 || state.Finished == "" || state.IndexBytes != 2048 {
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
	if state := status(""); state.Enabled || !state.Indexing || state.Indexed != 1 {
		t.Fatalf("disabling search disturbed the background job or removed its data: %+v", state)
	}
	request(t, mux, "POST", descriptionAPI+"/search", `{"query":"a dog"}`, http.StatusConflict)
	request(t, mux, "POST", descriptionAPI+"/stop", "", http.StatusOK)
	if state := status(""); state.Indexing || state.Phase != "stopped" || state.Indexed != 1 || state.IndexBytes != 2048 {
		t.Fatalf("stopping indexing did not preserve the index: %+v", state)
	}
	request(t, mux, "PUT", descriptionAPI+"/settings", `{"enabled":true}`, http.StatusOK)
	if state := status(""); state.Indexed != 1 {
		t.Fatalf("toggling search discarded the existing index: %+v", state)
	}
	generation := status("").Generation
	request(t, mux, "POST", descriptionAPI+"/reindex", "", http.StatusOK)
	if state := status(""); state.Phase != "queued" || state.Indexed != 0 || state.IndexBytes != 0 || state.Generation == generation {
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
	if state := status(""); !state.Enabled || state.Phase != "ready" || state.Indexed != 1 || state.Skipped != 1 || state.IndexBytes != 2048 {
		t.Fatalf("index status did not survive reopening: %+v", state)
	}
	if err := workspace.Root.Remove("files/Trip/DSC_0001.png"); err != nil {
		t.Fatal(err)
	}
	workspace.MarkChanged()
	reopened.indexWorkspace(ctx, h, workspace)
	if state := status(""); state.Indexed != 0 || state.IndexBytes != 0 || state.Total != 1 {
		t.Fatalf("deleted photo remained indexed: %+v", state)
	}
	request(t, mux, "DELETE", descriptionAPI+"/index", "", http.StatusOK)
	if state := status(""); state.Indexing || state.Skipped != 0 || state.Finished != "" || state.Phase != "stopped" {
		t.Fatalf("deleting the index did not clear its data and stop the job: %+v", state)
	}
}
