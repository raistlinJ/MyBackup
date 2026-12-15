// Copyright © 2026 Jaime C. Acosta

package library

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"mybackup/internal/mediainfo"
	"mybackup/internal/storage"
)

func testLibrary(t *testing.T) (*storage.Workspace, *http.ServeMux) {
	t.Helper()
	base, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	workspace, err := storage.CreateVault(base, "test-account")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workspace.Root.Close() })
	mux := http.NewServeMux()
	t.Cleanup(Register(mux, func(*http.Request) *storage.Workspace { return workspace }, nil))
	return workspace, mux
}

func request(t *testing.T, mux http.Handler, method, url, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	result := httptest.NewRecorder()
	mux.ServeHTTP(result, httptest.NewRequest(method, url, strings.NewReader(body)))
	if result.Code != status {
		t.Fatalf("%s %s returned %d, want %d: %s", method, url, result.Code, status, result.Body)
	}
	return result
}

func TestNonMediaFileInfo(t *testing.T) {
	workspace, mux := testLibrary(t)
	const name = "files/archive.bin"
	if err := workspace.Root.WriteFile(name, []byte{0, 1, 2}, 0600); err != nil {
		t.Fatal(err)
	}
	modified := time.Date(2022, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := workspace.Root.Chtimes(name, modified, modified); err != nil {
		t.Fatal(err)
	}
	result := request(t, mux, "GET", "/api/file/info?path=archive.bin", "", http.StatusOK)
	var details struct {
		entry
		Created *time.Time
	}
	if err := json.Unmarshal(result.Body.Bytes(), &details); err != nil {
		t.Fatal(err)
	}
	if details.Path != "archive.bin" || details.Size != 3 || !details.Modified.Equal(modified) {
		t.Fatalf("unexpected file metadata: %+v", details)
	}
	file, err := workspace.Root.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	want := creationTime(localHandle(file), info)
	if (want == nil) != (details.Created == nil) || (want != nil && !want.Equal(*details.Created)) {
		t.Fatalf("created = %v, want %v", details.Created, want)
	}
	request(t, mux, "GET", "/api/file/info?path=../archive.bin", "", http.StatusBadRequest)
}

func TestLibraryTracksRevisionsAndFileVersions(t *testing.T) {
	workspace, mux := testLibrary(t)
	modified := time.Date(2025, 1, 3, 14, 15, 16, 0, time.UTC)
	write := func(name, contents string) {
		t.Helper()
		file := "files/" + name
		if err := workspace.Root.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if err := workspace.Root.Chtimes(file, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	readPage := func(url string) (items []entry, offset int, revision string) {
		t.Helper()
		response := request(t, mux, "GET", url, "", http.StatusOK)
		var page struct {
			Items    []entry
			Offset   int
			Revision string
		}
		if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return page.Items, page.Offset, page.Revision
	}
	write("photo.png", "old")
	before, _, revision := readPage("/api/media")
	if revision != "0" || len(before) != 1 {
		t.Fatalf("unexpected initial page: %v revision %q", before, revision)
	}
	write("photo.png", "new")
	workspace.MarkChanged()
	changes := request(t, mux, "GET", "/api/changes", "", http.StatusOK)
	var current struct{ Revision string }
	if err := json.Unmarshal(changes.Body.Bytes(), &current); err != nil || current.Revision != "1" {
		t.Fatalf("unexpected change response: %s", changes.Body)
	}
	after, offset, revision := readPage("/api/media?limit=1&offset=1&clamp=1")
	if offset != 0 || revision != current.Revision || len(after) != 1 {
		t.Fatalf("unexpected clamped page: %v offset %d revision %q", after, offset, revision)
	}
	if !after[0].Modified.Equal(before[0].Modified) || after[0].Size != before[0].Size {
		t.Fatal("overwrite test must retain the original modification time and size")
	}
	if info, err := workspace.Root.Stat("files/photo.png"); err == nil && changeTime(info) != 0 && before[0].Version == after[0].Version {
		t.Fatal("file overwrite retained the original preview version")
	}
}

func TestDuplicatesAndTrash(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	if err := root.MkdirAll("files/Photos/Trips", 0700); err != nil {
		t.Fatal(err)
	}
	date := time.Date(2026, 10, 6, 23, 50, 0, 0, time.UTC)
	for name, content := range map[string]string{
		"Photos/original.jpg": "same", "Photos/Trips/copy.jpg": "same",
		"Photos/different.jpg": "else", "outside.jpg": "same",
	} {
		if err := root.WriteFile("files/"+name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		modified := date
		if name == "outside.jpg" {
			modified = date.AddDate(0, 0, 1)
		}
		if err := root.Chtimes("files/"+name, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	if err := root.Link("files/outside.jpg", "files/outside-alias.jpg"); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"scope=folder&folder=Photos", "scope=date&from=2026-10-06&to=2026-10-06"} {
		result := request(t, mux, "GET", "/api/duplicates?"+query, "", http.StatusOK)
		var duplicates duplicateResults
		if err := json.Unmarshal(result.Body.Bytes(), &duplicates); err != nil {
			t.Fatal(err)
		}
		if len(duplicates.Groups) != 1 || len(duplicates.Groups[0].Files) != 2 || duplicates.FilesScanned != 3 || duplicates.ReclaimableBytes != 4 {
			t.Fatalf("unexpected duplicate scan: %s", result.Body)
		}
	}
	result := request(t, mux, "GET", "/api/duplicates?scope=all", "", http.StatusOK)
	var duplicates duplicateResults
	if err := json.Unmarshal(result.Body.Bytes(), &duplicates); err != nil {
		t.Fatal(err)
	}
	if len(duplicates.Groups) != 1 || duplicates.SkippedFiles != 2 {
		t.Fatalf("expected hard-linked files to be excluded on Unix: %s", result.Body)
	}
	body, err := json.Marshal(map[string][]removalGroup{"groups": {{
		Hash: duplicates.Groups[0].Hash, Keep: "Photos/original.jpg", Remove: []string{"Photos/Trips/copy.jpg"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	workspace.Writers = 1
	request(t, mux, "POST", "/api/duplicates/trash", string(body), http.StatusConflict)
	workspace.Writers = 0
	removed := "files/Photos/Trips/copy.jpg"
	if err := root.WriteFile(removed, []byte("edit"), 0600); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "POST", "/api/duplicates/trash", string(body), http.StatusConflict)
	if err := root.WriteFile(removed, []byte("same"), 0600); err != nil {
		t.Fatal(err)
	}
	result = request(t, mux, "POST", "/api/duplicates/trash", string(body), http.StatusOK)
	var moved struct{ Moved []trashEntry }
	if err := json.Unmarshal(result.Body.Bytes(), &moved); err != nil || len(moved.Moved) != 1 {
		t.Fatalf("unexpected move response: %s", result.Body)
	}
	if _, err := root.Stat(removed); !os.IsNotExist(err) {
		t.Fatalf("copy still present: %v", err)
	}
	if content, err := root.ReadFile("files/Photos/original.jpg"); err != nil || string(content) != "same" {
		t.Fatalf("keeper was altered: %s, %v", content, err)
	}
	if err := root.WriteFile(removed, []byte("new!"), 0600); err != nil {
		t.Fatal(err)
	}
	id := `{"id":"` + moved.Moved[0].ID + `"}`
	request(t, mux, "POST", "/api/trash/restore", id, http.StatusConflict)
	if err := root.RemoveAll("files/Photos/Trips"); err != nil {
		t.Fatal(err)
	}
	request(t, mux, "POST", "/api/trash/restore", id, http.StatusNoContent)
	if content, err := root.ReadFile(removed); err != nil || string(content) != "same" {
		t.Fatalf("copy was not restored: %s, %v", content, err)
	}
	result = request(t, mux, "POST", "/api/duplicates/trash", string(body), http.StatusOK)
	if err := json.Unmarshal(result.Body.Bytes(), &moved); err != nil || len(moved.Moved) != 1 {
		t.Fatalf("unexpected move response: %s", result.Body)
	}
	result = request(t, mux, "GET", "/api/trash", "", http.StatusOK)
	if !strings.Contains(result.Body.String(), `"totalBytes":4`) {
		t.Fatalf("unexpected trash totals: %s", result.Body)
	}
	id = `{"id":"` + moved.Moved[0].ID + `"}`
	request(t, mux, "DELETE", "/api/trash", id, http.StatusNoContent)
	request(t, mux, "POST", "/api/trash/restore", id, http.StatusNotFound)
	if revision := workspace.Revision(); revision != 4 {
		t.Fatalf("expected one revision for each completed Trash operation, got %d", revision)
	}
}

func TestMediaAndPathBoundaries(t *testing.T) {
	workspace, mux := testLibrary(t)
	root := workspace.Root
	if err := root.WriteFile("files/page.html", []byte("<script>alert(1)</script>"), 0600); err != nil {
		t.Fatal(err)
	}
	photo := image.NewRGBA(image.Rect(0, 0, 8, 8))
	photo.Set(0, 0, color.White)
	file, err := root.Create("files/a + b.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, photo); err != nil {
		t.Fatal(err)
	}
	file.Close()
	request(t, mux, "GET", "/api/file?path=../trash/info.json", "", http.StatusBadRequest)
	if err := root.Symlink("../trash", "files/linked"); err == nil {
		request(t, mux, "GET", "/api/files?path=linked", "", http.StatusNotFound)
	} else if !os.IsPermission(err) {
		t.Fatal(err)
	}
	request(t, mux, "GET", "/api/preview?path=page.html", "", http.StatusUnsupportedMediaType)
	result := request(t, mux, "GET", "/api/file?path=page.html", "", http.StatusOK)
	if attachment := result.Header().Get("Content-Disposition"); !strings.HasPrefix(attachment, "attachment;") {
		t.Fatalf("original file must be downloaded: %s", attachment)
	}
	result = request(t, mux, "GET", "/api/media?kind=image", "", http.StatusOK)
	if !strings.Contains(result.Body.String(), `"path":"a + b.png"`) {
		t.Fatalf("image is missing from gallery: %s", result.Body)
	}
	result = request(t, mux, "GET", "/api/thumb?path=a+%2B+b.png", "", http.StatusOK)
	if _, err := jpeg.Decode(result.Body); err != nil {
		t.Fatal(err)
	}
	rangeRequest := httptest.NewRequest("GET", "/api/preview?path=a+%2B+b.png", nil)
	rangeRequest.Header.Set("Range", "bytes=0-3")
	result = httptest.NewRecorder()
	mux.ServeHTTP(result, rangeRequest)
	if result.Code != http.StatusPartialContent || result.Body.Len() != 4 {
		t.Fatalf("unexpected range response: %d, length %d", result.Code, result.Body.Len())
	}
}

func TestFFmpegVideoThumbnail(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg is optional")
	}
	workspace, mux := testLibrary(t)
	file := filepath.Join(workspace.Root.Name(), "files", "video.mp4")
	command := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=size=16x16:duration=1:rate=2", "-c:v", "mpeg4", "-movflags", "+faststart", file)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("create test clip: %v\n%s", err, output)
	}
	result := request(t, mux, "GET", "/api/thumb?path=video.mp4", "", http.StatusOK)
	if _, err := jpeg.Decode(result.Body); err != nil {
		t.Fatal(err)
	}
	photos, err := fs.ReadDir(workspace.Root.FS(), "files")
	if err != nil || len(photos) != 1 {
		t.Fatalf("video preview created files in the vault: %v, %v", photos, err)
	}
}

func TestHEIFRenderUsesPrimaryItem(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg is optional")
	}
	workspace, mux := testLibrary(t)
	original, err := os.ReadFile("testdata/primary-second.heic")
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.WriteFile("files/photo.heic", original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"thumb", "preview"} {
		t.Run(endpoint, func(t *testing.T) {
			url := "/api/" + endpoint + "?path=photo.heic"
			req := httptest.NewRequest(http.MethodGet, url, nil)
			req.Header.Set("If-Modified-Since", time.Now().Add(time.Minute).UTC().Format(http.TimeFormat))
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			if response.Code != http.StatusOK {
				t.Fatalf("render from an older browser cache: %d", response.Code)
			}
			image, err := jpeg.Decode(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			if image.Bounds().Dx() != 480 || image.Bounds().Dy() != 120 {
				t.Fatalf("expected the 480×120 primary image, got %v", image.Bounds())
			}
			etag := response.Header().Get("ETag")
			if etag == "" {
				t.Fatal("expected a validator for the rendered image")
			}
			req = httptest.NewRequest(http.MethodGet, url, nil)
			req.Header.Set("If-None-Match", etag)
			response = httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			if response.Code != http.StatusNotModified {
				t.Fatalf("expected cached primary image, got %d", response.Code)
			}
		})
	}
}

func TestTiledHEIFThumbnailAndPreview(t *testing.T) {
	if _, err := exec.LookPath("heif-thumbnailer"); err != nil && runtime.GOOS != "darwin" {
		t.Skip("A HEIF converter is optional for native installs")
	}
	workspace, mux := testLibrary(t)
	// A 2560×1920 image with 20 independently encoded 512×512 tiles.
	original, err := os.ReadFile("testdata/tiled-primary.heic")
	if err != nil {
		t.Fatal(err)
	}
	if _, kind := mediainfo.HEIFPrimaryItem(bytes.NewReader(original), int64(len(original))); kind != "grid" {
		t.Fatalf("tiled HEIF primary item is %q, want grid", kind)
	}
	if err := workspace.Root.WriteFile("files/Camera photo.HEIC", original, 0600); err != nil {
		t.Fatal(err)
	}
	const cachedThumb = "/api/thumb?path=Camera+photo.HEIC&cached=1"
	miss := request(t, mux, "GET", cachedThumb, "", http.StatusNotFound)
	if !strings.Contains(miss.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("the browser must be able to retry after a cached thumbnail becomes available")
	}
	for _, test := range []struct {
		endpoint      string
		query         string
		width, height int
	}{
		{"thumb", "", 480, 360},
		{"preview", "", 1920, 1440},
		{"preview", "&size=full", 2560, 1920},
	} {
		t.Run(test.endpoint+test.query, func(t *testing.T) {
			result := request(t, mux, "GET", "/api/"+test.endpoint+"?path=Camera+photo.HEIC"+test.query, "", http.StatusOK)
			photo, err := jpeg.Decode(result.Body)
			if err != nil {
				t.Fatal(err)
			}
			if want := image.Rect(0, 0, test.width, test.height); photo.Bounds() != want {
				t.Fatalf("tiled image bounds: %v, want %v", photo.Bounds(), want)
			}
		})
	}
	cached := request(t, mux, "GET", cachedThumb, "", http.StatusOK)
	photo, err := jpeg.DecodeConfig(cached.Body)
	if err != nil || photo.Width != 480 || photo.Height != 360 {
		t.Fatalf("cached thumbnail: %dx%d, %v", photo.Width, photo.Height, err)
	}
	const download = "/api/file?path=Camera+photo.HEIC&download=1"
	heic := request(t, mux, http.MethodGet, download, "", http.StatusOK)
	disposition, params, _ := mime.ParseMediaType(heic.Header().Get("Content-Disposition"))
	if disposition != "attachment" || params["filename"] != "Camera photo.HEIC" || !bytes.Equal(heic.Body.Bytes(), original) {
		t.Fatalf("original download did not preserve the HEIC: %v", heic.Header())
	}
	jpg := request(t, mux, http.MethodGet, download+"&format=jpg", "", http.StatusOK)
	disposition, params, _ = mime.ParseMediaType(jpg.Header().Get("Content-Disposition"))
	if disposition != "attachment" || params["filename"] != "Camera photo.jpg" || jpg.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("invalid JPG download headers: %v", jpg.Header())
	}
	photo, err = jpeg.DecodeConfig(jpg.Body)
	if err != nil || photo.Width != 2560 || photo.Height != 1920 {
		t.Fatalf("full-size JPG download: %dx%d, %v", photo.Width, photo.Height, err)
	}
}

func TestNativeFullSizeHEIF(t *testing.T) {
	workspace, mux := testLibrary(t)
	original, err := os.ReadFile("testdata/tiled-primary.heic")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"photo.HEIC", "photo.HEIF"} {
		if err := workspace.Root.WriteFile("files/"+name, original, 0600); err != nil {
			t.Fatal(err)
		}
		target := "/api/preview?path=" + name + "&size=full&original=1"
		response := request(t, mux, http.MethodGet, target, "", http.StatusOK)
		if response.Header().Get("Content-Type") != mediaFor(name).mime || response.Header().Get("Content-Disposition") != "" ||
			!bytes.Equal(response.Body.Bytes(), original) {
			t.Fatalf("native %s preview did not return the original for inline display", name)
		}
	}
}

func TestFullSizeHEIFReusesCachedJPEG(t *testing.T) {
	converter, err := exec.LookPath("heif-thumbnailer")
	if err != nil {
		if runtime.GOOS != "darwin" {
			t.Skip("A HEIF converter is optional for native installs")
		}
		converter = "/usr/bin/sips"
	}
	workspace, _ := testLibrary(t)
	original, err := os.ReadFile("testdata/tiled-primary.heic")
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.WriteFile("files/photo.heic", original, 0600); err != nil {
		t.Fatal(err)
	}
	h := &handler{
		workspace:     func(*http.Request) *storage.Workspace { return workspace },
		heifConverter: converter, workers: make(chan struct{}, 2),
	}
	preview := http.HandlerFunc(h.preview)
	const target = "/api/preview?path=photo.heic&size=full"
	first := request(t, preview, http.MethodGet, target, "", http.StatusOK)
	h.heifConverter = filepath.Join(t.TempDir(), "unavailable-converter")
	second := request(t, preview, http.MethodGet, target, "", http.StatusOK)
	if !bytes.Equal(second.Body.Bytes(), first.Body.Bytes()) || second.Header().Get("ETag") != first.Header().Get("ETag") {
		t.Fatal("repeat full-size preview did not reuse the converted JPEG")
	}
	request(t, preview, http.MethodGet, "/api/preview?path=photo.heic", "", http.StatusNotFound)
}
