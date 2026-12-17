// Copyright © 2026 Jaime C. Acosta

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"maps"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"mybackup/internal/accounts"
	"mybackup/internal/shares"
	"mybackup/internal/storage"
)

func TestPublicShares(t *testing.T) {
	const password = "temporary test password"
	state := t.TempDir()
	users, err := accounts.Open(state, filepath.Join(state, "vaults"), "admin", password)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(users.Close)
	owner, _ := users.Lookup("admin")
	if _, err := users.Create(owner, "member", password, false, nil); err != nil {
		t.Fatal(err)
	}
	vault, err := users.Workspace(owner.Username, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Root.Mkdir("files/Shared", 0700); err != nil {
		t.Fatal(err)
	}
	for path, contents := range map[string]string{
		"files/Shared/photo.txt": "shared photo", "files/private.txt": "private contents",
	} {
		if err := vault.Root.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := shares.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	assets, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	app := &webApp{users: users, shares: store, sessions: make(map[string]browserSession), loginLimits: make(map[string]loginLimit)}
	server := httptest.NewServer(app.handler(assets))
	t.Cleanup(app.stopDuplicateMoves)
	t.Cleanup(server.Close)

	newClient := func() *http.Client {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Jar: jar}
	}
	call := func(client *http.Client, method, path, body, origin string, status int) []byte {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost || method == http.MethodPatch {
			contentType := "application/json"
			if strings.HasSuffix(path, "/archive") {
				contentType = "application/x-www-form-urlencoded"
			}
			r.Header.Set("Content-Type", contentType)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != status {
			t.Fatalf("%s %s returned %d, want %d: %s, %v", method, path, response.StatusCode, status, data, err)
		}
		if status == 200 && strings.HasSuffix(path, "/archive") &&
			(response.Header.Get("Content-Type") != "application/zip" ||
				!strings.HasPrefix(response.Header.Get("Content-Disposition"), "attachment")) {
			t.Fatalf("ZIP response lacks download headers: %v", response.Header)
		}
		return data
	}
	ownerClient, member, guest, otherGuest := newClient(), newClient(), newClient(), newClient()
	call(ownerClient, "POST", "/api/login", `{"username":"admin","password":"temporary test password"}`, "", 200)
	call(member, "POST", "/api/login", `{"username":"member","password":"temporary test password"}`, "", 200)
	call(guest, "POST", "/api/shares", `{"path":"Shared","mode":"read"}`, "", 401)
	call(guest, "GET", "/share", "", "", 200)
	create := func(mode, path string) (id, token string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"mode": mode, "path": path})
		var link struct{ ID, URL string }
		if err := json.Unmarshal(call(ownerClient, "POST", "/api/shares", string(body), "", 201), &link); err != nil || !strings.HasPrefix(link.URL, "/share#") {
			t.Fatalf("invalid link response: %v", err)
		}
		return link.ID, strings.TrimPrefix(link.URL, "/share#")
	}
	claim := func(token string) string {
		body, _ := json.Marshal(map[string]string{"token": token})
		return string(body)
	}
	readID, readToken := create("read", "Shared")
	readPath := "/api/public/shares/" + readID
	if list := call(ownerClient, "GET", "/api/shares", "", "", 200); !bytes.Contains(list, []byte(readID)) || bytes.Contains(list, []byte(readToken)) {
		t.Fatal("owner list should include share IDs and keep link secrets private")
	}
	copyPath := "/api/shares/" + readID + "/url"
	call(guest, "GET", copyPath, "", "", 401)
	call(member, "GET", copyPath, "", "", 404)
	var recovered struct {
		shares.Share
		URL string
	}
	body := call(ownerClient, "GET", copyPath, "", "", 200)
	if err := json.Unmarshal(body, &recovered); err != nil || recovered.URL != "/share#"+readToken || recovered.Uses != 0 {
		t.Fatalf("owner did not recover the original unused URL: %v", err)
	}
	qrPath := copyPath + "?format=qr&origin=" + url.QueryEscape("https://vault.example:8443")
	call(guest, "GET", qrPath, "", "", 401)
	call(member, "GET", qrPath, "", "", 404)
	call(ownerClient, "GET", copyPath+"?format=qr&origin="+url.QueryEscape("https://vault.example/path"), "", "", 400)
	response, err := ownerClient.Get(server.URL + qrPath)
	if err != nil {
		t.Fatal(err)
	}
	qr, err := png.DecodeConfig(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "image/png" ||
		response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Cross-Origin-Resource-Policy") != "same-origin" ||
		qr.Width == 0 || qr.Height != qr.Width {
		t.Fatalf("invalid private share QR code: %d, %v, %v", response.StatusCode, response.Header, err)
	}
	body = call(ownerClient, "GET", copyPath, "", "", 200)
	if err := json.Unmarshal(body, &recovered); err != nil || recovered.Uses != 0 {
		t.Fatalf("showing the QR code consumed a share use: %v", err)
	}
	call(member, "DELETE", "/api/shares/"+readID, "", "", 404)
	call(guest, "GET", readPath, "", "", 404)
	call(guest, "POST", "/api/public/shares/claim", claim(readToken), "https://other.example", 403)
	call(guest, "POST", "/api/public/shares/claim", claim(readToken), "", 200)
	call(otherGuest, "POST", "/api/public/shares/claim", claim(readToken), "", 404)
	listing := call(guest, "GET", readPath, "", "", 200)
	if !bytes.Contains(listing, []byte(`"path":"photo.txt"`)) || bytes.Contains(listing, []byte("private.txt")) {
		t.Fatalf("share listed unexpected files: %s", listing)
	}
	if original := call(guest, "GET", readPath+"/file?path=photo.txt", "", "", 200); string(original) != "shared photo" {
		t.Fatalf("shared download had unexpected bytes: %q", original)
	}
	fileSelection := shareArchiveForm("photo.txt")
	call(member, "POST", readPath+"/archive", fileSelection, "", 404)
	call(guest, "POST", readPath+"/archive", fileSelection, "https://other.example", 403)
	call(guest, "POST", readPath+"/archive", "", "", 400)
	assertSharedArchive(t, call(guest, "POST", readPath+"/archive", fileSelection, "", 200), map[string]string{"photo.txt": "shared photo"})
	t.Run("guest download progress", func(t *testing.T) {
		var link struct{ ID, URL string }
		body := call(ownerClient, "POST", "/api/shares", `{"path":"Shared","mode":"read","maxUses":0}`, "", 201)
		if err := json.Unmarshal(body, &link); err != nil {
			t.Fatal(err)
		}
		first, second := newClient(), newClient()
		for _, client := range []*http.Client{first, second} {
			call(client, "POST", "/api/public/shares/claim", claim(strings.TrimPrefix(link.URL, "/share#")), "", 200)
		}
		base := "/api/public/shares/" + link.ID
		check := func(id string, size, total int) {
			t.Helper()
			var status struct {
				State                 string
				BytesSent, TotalBytes int
			}
			path := base + "/downloads/" + id
			body := call(first, "GET", path, "", "", 200)
			if err := json.Unmarshal(body, &status); err != nil || status.State != "completed" || status.BytesSent != size || status.TotalBytes != total {
				t.Fatalf("unexpected download progress: %s (%v)", body, err)
			}
			call(second, "GET", path, "", "", 404)
		}
		const originalID = "00000000000000000000000000000001"
		original := call(first, "GET", base+"/file?path=photo.txt&progress="+originalID, "", "", 200)
		if string(original) != "shared photo" {
			t.Fatalf("tracked original bytes: %q", original)
		}
		check(originalID, len(original), len(original))
		const archiveID = "00000000000000000000000000000002"
		archive, err := first.PostForm(server.URL+base+"/archive?progress="+archiveID, url.Values{"paths": {`["photo.txt"]`}})
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Body.Close()
		data, err := io.ReadAll(archive.Body)
		if err != nil || archive.StatusCode != http.StatusOK {
			t.Fatalf("tracked archive response: %d, %v", archive.StatusCode, err)
		}
		assertSharedArchive(t, data, map[string]string{"photo.txt": "shared photo"})
		check(archiveID, len(data), 0)
	})
	call(guest, "PUT", readPath+"/file?path=photo.txt&replace=1", "deny", "", 403)

	writeID, writeToken := create("write", "Shared")
	writePath := "/api/public/shares/" + writeID
	call(guest, "POST", "/api/public/shares/claim", claim(writeToken), "", 200)
	call(guest, "GET", readPath, "", "", 200)
	call(guest, "PUT", writePath+"/file?path=new.txt", "uploaded", "", 204)
	call(guest, "PUT", writePath+"/file?path=new.txt", "overwrite", "", 409)
	call(guest, "PUT", writePath+"/file?path=new.txt&replace=1", "overwrite", "", 403)
	call(guest, "DELETE", writePath+"/file?path=new.txt", "", "", 401)
	if saved, err := vault.Root.ReadFile("files/Shared/new.txt"); err != nil || string(saved) != "uploaded" || vault.Revision() != 1 {
		t.Fatalf("uploads did not update the shared workspace: %q, %v, revision %d", saved, err, vault.Revision())
	}
	call(ownerClient, "PATCH", "/api/shares/"+writeID, `{"maxUploadMB":1}`, "", 200)
	tooLarge := strings.Repeat("x", shares.BytesPerMB+1)
	call(guest, "PUT", writePath+"/file?path=too-large.txt", tooLarge, "", 413)
	if _, err := vault.Root.Stat("files/Shared/too-large.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an oversized direct-folder upload was published: %v", err)
	}
	call(ownerClient, "DELETE", "/api/shares/"+writeID, "", "", 204)
	call(guest, "GET", writePath, "", "", 404)
	call(guest, "GET", readPath, "", "", 200)
	call(ownerClient, "DELETE", "/api/shares/"+readID, "", "", 204)
	call(ownerClient, "GET", copyPath, "", "", 404)
	call(guest, "GET", readPath, "", "", 404)
	call(guest, "POST", readPath+"/archive", fileSelection, "", 404)
	t.Run("use limit and no expiration", func(t *testing.T) {
		var link struct {
			ID, URL      string
			MaxUses      int
			NeverExpires bool
		}
		body := call(ownerClient, "POST", "/api/shares", `{"path":"Shared","mode":"read","maxUses":2,"neverExpires":true}`, "", 201)
		if err := json.Unmarshal(body, &link); err != nil || link.MaxUses != 2 || !link.NeverExpires {
			t.Fatalf("unexpected link settings: %+v, %v", link, err)
		}
		claimBody := claim(strings.TrimPrefix(link.URL, "/share#"))
		call(guest, "POST", "/api/public/shares/claim", claimBody, "", 200)
		call(otherGuest, "POST", "/api/public/shares/claim", claimBody, "", 200)
		call(newClient(), "POST", "/api/public/shares/claim", claimBody, "", 404)
		for _, browser := range []*http.Client{guest, otherGuest} {
			var expiry struct {
				ExpiresAt     time.Time
				LinkExpiresAt *time.Time
				NeverExpires  bool
			}
			listing := call(browser, "GET", "/api/public/shares/"+link.ID, "", "", 200)
			if err := json.Unmarshal(listing, &expiry); err != nil || !expiry.NeverExpires ||
				expiry.LinkExpiresAt != nil || !expiry.ExpiresAt.After(time.Now()) {
				t.Fatalf("unexpected expiration for a link without a deadline: %s, %v", listing, err)
			}
		}
		call(ownerClient, "DELETE", "/api/shares/"+link.ID, "", "", 204)
		call(guest, "GET", "/api/public/shares/"+link.ID, "", "", 404)
		call(ownerClient, "POST", "/api/shares", `{"path":"Shared","mode":"read","maxUses":-1}`, "", 400)
		call(ownerClient, "POST", "/api/shares", `{"path":"Shared","mode":"read","neverExpires":true,"expiresInHours":1}`, "", 400)
	})
	t.Run("reopen a one-use share in the same browser", func(t *testing.T) {
		id, token := create("read", "Shared")
		path := "/api/public/shares/" + id
		body := claim(token)
		browser := newClient()
		// Older pages may already have issued a path-scoped guest cookie.
		call(browser, "POST", "/api/public/shares/claim", body, "", 200)
		resolved := call(browser, "POST", "/api/public/shares/resolve", body, "", 200)
		var target struct{ ID string }
		if err := json.Unmarshal(resolved, &target); err != nil || target.ID != id {
			t.Fatalf("could not resolve the used share: %s, %v", resolved, err)
		}
		call(browser, "POST", path+"/claim", body, "", 200)
		call(browser, "GET", path, "", "", 200)
		call(newClient(), "POST", path+"/claim", body, "", 404)
		call(browser, "POST", readPath+"/claim", body, "", 404)
		call(ownerClient, "DELETE", "/api/shares/"+id, "", "", 204)
		call(browser, "POST", path+"/claim", body, "", 404)
	})
	t.Run("edit link settings", func(t *testing.T) {
		id, token := create("read", "Shared")
		path := "/api/shares/" + id
		claimBody := claim(token)
		call(guest, "POST", "/api/public/shares/claim", claimBody, "", 200)
		call(otherGuest, "POST", "/api/public/shares/claim", claimBody, "", 404)
		const settings = `{"maxUses":2,"neverExpires":true,"sessionHours":0}`
		call(newClient(), "PATCH", path, settings, "", 401)
		call(member, "PATCH", path, settings, "", 404)
		call(ownerClient, "PATCH", path, settings, "https://other.example", 403)
		call(ownerClient, "PATCH", path, `{"neverExpires":true,"expiresInHours":1}`, "", 400)
		call(ownerClient, "PATCH", path, `{"maxUses":9007199254740992}`, "", 400)
		call(ownerClient, "PATCH", path, `{"sessionHours":169}`, "", 400)
		call(ownerClient, "PATCH", path, `{"mode":"write"}`, "", 400)
		var update struct {
			shares.Share
			URL string
		}
		data := call(ownerClient, "PATCH", path, settings, "", 200)
		if err := json.Unmarshal(data, &update); err != nil || update.ID != id || update.URL != "" ||
			update.Uses != 1 || update.MaxUses == nil || *update.MaxUses != 2 || !update.NeverExpires ||
			update.SessionHours == nil || *update.SessionHours != 0 {
			t.Fatalf("unexpected share edit: %s, %v", data, err)
		}
		if listing := call(guest, "GET", "/api/public/shares/"+id, "", "", 200); bytes.Contains(listing, []byte(`"sessionNeverExpires":true`)) {
			t.Fatalf("editing the link extended the existing session: %s", listing)
		}
		call(otherGuest, "POST", "/api/public/shares/claim", claimBody, "", 200)
		if listing := call(otherGuest, "GET", "/api/public/shares/"+id, "", "", 200); !bytes.Contains(listing, []byte(`"sessionNeverExpires":true`)) {
			t.Fatalf("a new session missed the updated expiration setting: %s", listing)
		}
		call(newClient(), "POST", "/api/public/shares/claim", claimBody, "", 404)
		data = call(ownerClient, "PATCH", path, `{"expiresInHours":7}`, "", 200)
		update.Share = shares.Share{}
		if err := json.Unmarshal(data, &update); err != nil || update.NeverExpires || update.Uses != 2 ||
			update.MaxUses == nil || *update.MaxUses != 2 {
			t.Fatalf("changing only the expiration affected link uses: %s, %v", data, err)
		}
	})

	testSharedFolderRoutes(t, vault, ownerClient, member, guest, otherGuest, call)
	testRemoveSharedFolderRoutes(t, vault, ownerClient, member, guest, otherGuest, call)
	t.Run("total guest upload limits", func(t *testing.T) {
		const foldersPath = "/api/shared-folders"
		if err := vault.Root.Mkdir("files/Quota checks", 0700); err != nil {
			t.Fatal(err)
		}
		var folder shares.Folder
		if err := json.Unmarshal(call(ownerClient, "POST", foldersPath, `{"name":"Quota checks"}`, "", 201), &folder); err != nil {
			t.Fatal(err)
		}
		for _, test := range []struct {
			target string
			status int
		}{{`"path":"Quota checks"`, 204}, {`"folderId":"` + folder.ID + `"`, 201}} {
			var link struct{ ID, URL string }
			settings := `{` + test.target + `,"allowUpload":true,"maxUses":2,"maxUploadMB":1,"maxTotalUploadMB":1}`
			if err := json.Unmarshal(call(ownerClient, "POST", "/api/shares", settings, "", 201), &link); err != nil {
				t.Fatal(err)
			}
			for _, recipient := range []*http.Client{guest, otherGuest} {
				call(recipient, "POST", "/api/public/shares/claim", claim(strings.TrimPrefix(link.URL, "/share#")), "", 200)
			}
			path := "/api/public/shares/" + link.ID
			first := call(guest, "PUT", path+"/file?path=first.jpg", strings.Repeat("a", 600_000), "", test.status)
			denied := call(otherGuest, "PUT", path+"/file?path=second.jpg", strings.Repeat("b", 400_001), "", 413)
			if !bytes.Contains(denied, []byte("total upload limit")) {
				t.Fatalf("the rejection did not explain the total limit: %s", denied)
			}
			listing := call(otherGuest, "GET", path, "", "", 200)
			if !bytes.Contains(listing, []byte(`"remainingUploadBytes":400000`)) || bytes.Contains(listing, []byte("second.jpg")) {
				t.Fatalf("a rejected upload affected the share: %s", listing)
			}
			call(otherGuest, "PUT", path+"/file?path=second.jpg", strings.Repeat("b", 400_000), "", test.status)
			if test.status == 201 {
				call(ownerClient, "DELETE", foldersPath+"/"+folder.ID+"/items", string(first), "", 204)
				call(ownerClient, "PUT", foldersPath+"/"+folder.ID+"/file?path=owner.jpg", "owner file", "", 201)
			}
			call(guest, "PUT", path+"/file?path=third.jpg", "c", "", 413)
			edit := "/api/shares/" + link.ID
			call(ownerClient, "PATCH", edit, `{"maxTotalUploadMB":0}`, "", 200)
			call(guest, "PUT", path+"/file?path=third.jpg", "c", "", test.status)
			call(ownerClient, "PATCH", edit, `{"maxTotalUploadMB":1}`, "", 200)
			call(guest, "PUT", path+"/file?path=fourth.jpg", "d", "", 413)
		}
	})
	t.Run("media views", func(t *testing.T) {
		for _, folder := range []string{"Pictures", "Pictures/Nested", "Empty"} {
			if err := vault.Root.Mkdir("files/"+folder, 0700); err != nil {
				t.Fatal(err)
			}
		}
		var original bytes.Buffer
		if err := png.Encode(&original, image.NewNRGBA(image.Rect(0, 0, 12, 8))); err != nil {
			t.Fatal(err)
		}
		if err := vault.Root.WriteFile("files/Pictures/Nested/Photo.PNG", original.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		open := func(id, token string) string {
			call(guest, "POST", "/api/public/shares/claim", claim(token), "", 200)
			return "/api/public/shares/" + id
		}
		checkDefault := func(link string, mediaOnly bool) {
			t.Helper()
			var listing struct{ MediaOnly bool }
			body := call(guest, "GET", link+"?classify=1", "", "", 200)
			if err := json.Unmarshal(body, &listing); err != nil || listing.MediaOnly != mediaOnly {
				t.Fatalf("expected mediaOnly=%t: %s, %v", mediaOnly, body, err)
			}
		}
		folderLink := open(create("read", "Pictures"))
		fileLink := open(create("read", "Pictures/Nested/Photo.PNG"))
		checkDefault(folderLink, true)
		checkDefault(fileLink, true)
		checkDefault(open(create("read", "Empty")), false)
		if items := call(guest, "GET", folderLink+"?path=Nested", "", "", 200); !bytes.Contains(items, []byte(`"kind":"file","media":"image","mediaType":"image/png"`)) {
			t.Fatalf("shared photo should include its original media type: %s", items)
		}
		if data := call(guest, "GET", fileLink+"/file?view=preview", "", "", 200); !bytes.Equal(data, original.Bytes()) {
			t.Fatal("direct image preview did not return the original PNG")
		}
		thumb := folderLink + "/file?view=thumbnail&path=Nested%2FPhoto.PNG"
		call(otherGuest, "GET", thumb, "", "", 404)
		call(guest, "GET", thumb+"&cached=1", "", "", 404)
		thumbnail := call(guest, "GET", thumb, "", "", 200)
		if _, err := jpeg.Decode(bytes.NewReader(thumbnail)); err != nil {
			t.Fatalf("folder thumbnail was not valid JPEG: %v", err)
		}
		if cached := call(guest, "GET", thumb+"&cached=1", "", "", 200); !bytes.Equal(cached, thumbnail) {
			t.Fatal("cached-only request did not reuse the thumbnail")
		}
		call(guest, "GET", folderLink+"/file?view=preview&path=..%2Fprivate.txt", "", "", 400)

		heic, err := os.ReadFile("internal/library/testdata/tiled-primary.heic")
		if err != nil {
			t.Fatal(err)
		}
		if err := vault.Root.WriteFile("files/Pictures/Nested/Camera.HEIC", heic, 0600); err != nil {
			t.Fatal(err)
		}
		heicPreview := folderLink + "/file?view=preview&path=Nested%2FCamera.HEIC"
		for _, query := range []string{"", "&size=full"} {
			nativePreview := heicPreview + "&original=1" + query
			call(otherGuest, "GET", nativePreview, "", "", 404)
			response, err := guest.Get(server.URL + nativePreview)
			if err != nil {
				t.Fatal(err)
			}
			data, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			if readErr != nil || response.StatusCode != http.StatusOK || !bytes.Equal(data, heic) ||
				response.Header.Get("Content-Type") != "image/heic" || response.Header.Get("Content-Disposition") != "" ||
				response.Header.Get("Cache-Control") != "private, no-store" {
				t.Fatalf("guest native preview did not return the original inline: %d, %v, %v", response.StatusCode, response.Header, readErr)
			}
		}
		call(guest, "GET", fileLink+"/file?view=preview&size=full", "", "", 415)
		t.Run("HEIC JPEG sizes", func(t *testing.T) {
			if _, err := exec.LookPath("heif-thumbnailer"); err != nil && runtime.GOOS != "darwin" {
				t.Skip("A HEIF converter is optional for native installs")
			}
			for _, preview := range []struct {
				query string
				width int
			}{
				{"", 1920},
				{"&size=full", 2560},
			} {
				result := call(guest, "GET", heicPreview+preview.query, "", "", 200)
				photo, err := jpeg.DecodeConfig(bytes.NewReader(result))
				if err != nil || photo.Width != preview.width {
					t.Fatalf("guest HEIC preview width is %d, want %d: %v", photo.Width, preview.width, err)
				}
			}
			target := folderLink + "/file?path=Nested%2FCamera.HEIC&format=jpg"
			call(otherGuest, "GET", target, "", "", 404)
			response, err := guest.Get(server.URL + target)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			disposition, params, _ := mime.ParseMediaType(response.Header.Get("Content-Disposition"))
			if response.StatusCode != http.StatusOK || disposition != "attachment" || params["filename"] != "Camera.jpg" ||
				response.Header.Get("Content-Type") != "image/jpeg" || response.Header.Get("Cache-Control") != "private, no-store" {
				t.Fatalf("invalid guest JPG download: %d, %v", response.StatusCode, response.Header)
			}
			photo, err := jpeg.DecodeConfig(response.Body)
			if err != nil || photo.Width != 2560 || photo.Height != 1920 {
				t.Fatalf("guest JPG download: %dx%d, %v", photo.Width, photo.Height, err)
			}
		})

		var collection shares.Folder
		body := call(ownerClient, "POST", "/api/shared-folders", `{"name":"Picture links","paths":["Pictures","Pictures/Nested/Photo.PNG"]}`, "", 201)
		if err := json.Unmarshal(body, &collection); err != nil {
			t.Fatal(err)
		}
		var link struct{ ID, URL string }
		body = call(ownerClient, "POST", "/api/shares", `{"folderId":"`+collection.ID+`","mode":"read"}`, "", 201)
		if err := json.Unmarshal(body, &link); err != nil {
			t.Fatal(err)
		}
		collectionLink := open(link.ID, strings.TrimPrefix(link.URL, "/share#"))
		checkDefault(collectionLink, true)
		call(guest, "GET", collectionLink+"/file?view=preview&path=Photo.PNG", "", "", 200)
		call(guest, "GET", collectionLink+"/file?view=preview&path=private.txt", "", "", 404)

		if err := vault.Root.WriteFile("files/Pictures/Nested/notes.txt", []byte("Notes"), 0600); err != nil {
			t.Fatal(err)
		}
		checkDefault(folderLink, false)
		checkDefault(collectionLink, false)
		call(guest, "GET", folderLink+"/file?view=preview&original=1&path=Nested%2Fnotes.txt", "", "", 415)
		call(ownerClient, "DELETE", "/api/shares/"+link.ID, "", "", 204)
		call(guest, "GET", collectionLink+"/file?view=preview&path=Photo.PNG", "", "", 404)
	})
	t.Run("large selection", func(t *testing.T) {
		const directory = "Bulk selection"
		if err := vault.Root.Mkdir("files/"+directory, 0700); err != nil {
			t.Fatal(err)
		}
		for number := range 310 {
			path := fmt.Sprintf("files/%s/%03d-%s.txt", directory, number, strings.Repeat("long", 55))
			if err := vault.Root.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		var selection struct{ Paths []string }
		body := call(ownerClient, "GET", "/api/files/selection?path="+url.QueryEscape(directory), "", "", 200)
		if err := json.Unmarshal(body, &selection); err != nil || len(selection.Paths) != 310 {
			t.Fatalf("unexpected full folder selection count %d: %v", len(selection.Paths), err)
		}
		payload, err := json.Marshal(struct {
			Name  string   `json:"name"`
			Paths []string `json:"paths"`
		}{"Large selection", selection.Paths})
		if err != nil || len(payload) <= 64<<10 {
			t.Fatalf("expected a bulk selection beyond the ordinary JSON request limit: %d bytes, %v", len(payload), err)
		}
		var saved shares.Folder
		body = call(ownerClient, "POST", "/api/shared-folders", string(payload), "", 201)
		if err := json.Unmarshal(body, &saved); err != nil || len(saved.Items) != len(selection.Paths) {
			t.Fatalf("unexpected saved selection count %d: %v", len(saved.Items), err)
		}
	})
}

func shareArchiveForm(paths ...string) string {
	selection, _ := json.Marshal(paths)
	return url.Values{"paths": {string(selection)}}.Encode()
}

func assertSharedArchive(t *testing.T, contents []byte, expected map[string]string) {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(contents), int64(len(contents)))
	if err != nil {
		t.Fatal(err)
	}
	actual := make(map[string]string)
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if _, duplicate := actual[file.Name]; duplicate {
			t.Fatalf("duplicate archive member %q", file.Name)
		}
		input, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(input)
		input.Close()
		if err != nil {
			t.Fatal(err)
		}
		actual[file.Name] = string(body)
	}
	if !maps.Equal(actual, expected) {
		t.Fatalf("archive contains %v, want %v", actual, expected)
	}
}

func testRemoveSharedFolderRoutes(t *testing.T, vault *storage.Workspace, owner, member, guest, otherGuest *http.Client, call func(*http.Client, string, string, string, string, int) []byte) {
	t.Helper()
	const foldersPath = "/api/shared-folders"
	var folder shares.Folder
	created := call(owner, "POST", foldersPath, `{"name":"Deleted album","paths":["Shared/photo.txt"],"uploadDestination":"photos"}`, "", 201)
	if err := json.Unmarshal(created, &folder); err != nil || folder.ID == "" {
		t.Fatalf("invalid shared folder: %s, %v", created, err)
	}
	folderPath := foldersPath + "/" + folder.ID
	type link struct{ ID, URL string }
	issue := func(body string) link {
		t.Helper()
		var issued link
		data := call(owner, "POST", "/api/shares", body, "", 201)
		if err := json.Unmarshal(data, &issued); err != nil || !strings.HasPrefix(issued.URL, "/share#") {
			t.Fatalf("invalid link: %s, %v", data, err)
		}
		return issued
	}
	claim := func(client *http.Client, issued link, status int) string {
		t.Helper()
		token := `{"token":"` + strings.TrimPrefix(issued.URL, "/share#") + `"}`
		call(client, "POST", "/api/public/shares/claim", token, "", status)
		return "/api/public/shares/" + issued.ID
	}
	folderLink := `{"folderId":"` + folder.ID + `","mode":"write"}`
	redeemed, unopened := issue(folderLink), issue(folderLink)
	guestPath := claim(guest, redeemed, 200)
	directLink := issue(`{"path":"Shared/photo.txt","mode":"read"}`)
	directPath := claim(otherGuest, directLink, 200)
	var upload struct{ Path string }
	saved := call(guest, "PUT", guestPath+"/file?path=contribution.jpg", "contributed bytes", "", 201)
	if err := json.Unmarshal(saved, &upload); err != nil || upload.Path == "" {
		t.Fatalf("invalid contribution: %s, %v", saved, err)
	}
	revision := vault.Revision()
	call(guest, "DELETE", folderPath, "", "", 401)
	call(member, "DELETE", folderPath, "", "", 404)
	call(owner, "DELETE", folderPath, "", "https://other.example", 403)
	call(owner, "DELETE", folderPath, "", "", 204)
	call(owner, "DELETE", folderPath, "", "", 404)
	call(member, "POST", folderPath+"/restore", "", "", 404)
	call(owner, "POST", folderPath+"/restore", "", "", 404)
	call(owner, "POST", "/api/shares", folderLink, "", 404)
	call(owner, "POST", folderPath+"/items", `{"paths":["private.txt"]}`, "", 404)
	call(owner, "PUT", folderPath+"/file?path=unavailable.txt", "body", "", 404)
	call(guest, "GET", guestPath, "", "", 404)
	call(guest, "PUT", guestPath+"/file?path=another.jpg", "body", "", 404)
	claim(guest, unopened, 404)
	if data := call(otherGuest, "GET", directPath+"/file", "", "", 200); string(data) != "shared photo" {
		t.Fatalf("the separate direct link lost access: %q", data)
	}
	var listed struct {
		Folders        []shares.Folder
		RemovedFolders []shares.Folder
	}
	data := call(owner, "GET", foldersPath, "", "", 200)
	if err := json.Unmarshal(data, &listed); err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]shares.Folder{listed.Folders, listed.RemovedFolders} {
		for _, saved := range list {
			if saved.ID == folder.ID {
				t.Fatal("deleted folder appeared in a folder list")
			}
		}
	}
	if links := call(owner, "GET", "/api/shares", "", "", 200); bytes.Contains(links, []byte(redeemed.ID)) || bytes.Contains(links, []byte(unopened.ID)) {
		t.Fatalf("revoked links appeared in the owner list: %s", links)
	}
	recreate, err := json.Marshal(map[string]any{"name": folder.Name, "paths": []string{"Shared/photo.txt", upload.Path}})
	if err != nil {
		t.Fatal(err)
	}
	var replacement shares.Folder
	data = call(owner, "POST", foldersPath, string(recreate), "", 201)
	if err := json.Unmarshal(data, &replacement); err != nil || replacement.ID == "" || replacement.ID == folder.ID {
		t.Fatalf("invalid replacement collection: %s, %v", data, err)
	}
	call(guest, "GET", guestPath, "", "", 404)
	claim(guest, unopened, 404)
	replacementPath := claim(guest, issue(`{"folderId":"`+replacement.ID+`","mode":"read"}`), 200)
	if data := call(guest, "GET", replacementPath+"/file?path=contribution.jpg", "", "", 200); string(data) != "contributed bytes" {
		t.Fatalf("the contribution was missing from the new collection: %q", data)
	}
	if data, err := vault.Root.ReadFile("files/" + upload.Path); err != nil || string(data) != "contributed bytes" || vault.Revision() != revision {
		t.Fatalf("deleting the shared folder changed the vault: %q, %v", data, err)
	}
}

func testSharedFolderRoutes(t *testing.T, vault *storage.Workspace, owner, member, guest, otherGuest *http.Client, call func(*http.Client, string, string, string, string, int) []byte) {
	t.Helper()
	for _, dir := range []string{"Trips", "Archive"} {
		if err := vault.Root.Mkdir("files/"+dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := vault.Root.WriteFile("files/"+dir+"/notes.txt", []byte(dir), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const foldersPath = "/api/shared-folders"
	var folder shares.Folder
	created := call(owner, "POST", foldersPath, `{"name":"Trip files","paths":["Shared","Trips/notes.txt","Archive/notes.txt","Trips/notes.txt"],"uploadDestination":"photos"}`, "", 201)
	if err := json.Unmarshal(created, &folder); err != nil || len(folder.Items) != 3 || folder.Items[2].Alias != "notes (2).txt" {
		t.Fatalf("invalid folder with stable aliases: %s, %v", created, err)
	}
	if bytes.Contains(created, []byte(`"uploadDestination"`)) {
		t.Fatalf("the former upload preference appeared in the new collection: %s", created)
	}
	ownerFolder := foldersPath + "/" + folder.ID
	call(member, "POST", ownerFolder+"/items", `{"paths":["private.txt"]}`, "", 404)
	call(member, "PUT", ownerFolder+"/file?path=private.txt", "foreign upload", "", 404)
	shareBody := `{"folderId":"` + folder.ID + `","mode":"read"}`
	call(member, "POST", "/api/shares", shareBody, "", 404)
	call(owner, "POST", foldersPath, `{"name":"Invalid","paths":["../private.txt"]}`, "", 400)
	issue := func(settings string, recipient *http.Client) string {
		t.Helper()
		var link struct{ ID, URL string }
		body := `{"folderId":"` + folder.ID + `",` + settings + `}`
		if err := json.Unmarshal(call(owner, "POST", "/api/shares", body, "", 201), &link); err != nil || !strings.HasPrefix(link.URL, "/share#") {
			t.Fatalf("invalid collection link: %+v, %v", link, err)
		}
		token := `{"token":"` + strings.TrimPrefix(link.URL, "/share#") + `"}`
		call(recipient, "POST", "/api/public/shares/claim", token, "", 200)
		return "/api/public/shares/" + link.ID
	}
	readLink := issue(`"mode":"read"`, guest)
	writeLink := issue(`"allowUpload":true,"maxUploadMB":1`, otherGuest)
	editLink := "/api/shares/" + strings.TrimPrefix(writeLink, "/api/public/shares/")
	call(member, "PATCH", editLink, `{"maxUploadMB":0}`, "", 404)
	call(owner, "PATCH", editLink, `{"maxUploadMB":-1}`, "", 400)
	limits := call(otherGuest, "GET", writeLink, "", "", 200)
	if !bytes.Contains(limits, []byte(`"maxUploadMB":1`)) || !bytes.Contains(limits, []byte(`"mode":"write"`)) {
		t.Fatalf("guest is missing the upload settings: %s", limits)
	}
	root := call(guest, "GET", readLink, "", "", 200)
	var expiry struct {
		ExpiresAt, LinkExpiresAt time.Time
		NeverExpires             bool
	}
	if err := json.Unmarshal(root, &expiry); err != nil || expiry.NeverExpires ||
		!expiry.ExpiresAt.After(time.Now()) || !expiry.LinkExpiresAt.After(expiry.ExpiresAt) {
		t.Fatalf("expected separate session and link expiration for the collection: %s, %v", root, err)
	}
	if !bytes.Contains(root, []byte(`"kind":"collection"`)) || !bytes.Contains(root, []byte("notes (2).txt")) ||
		bytes.Contains(root, []byte("Trips/")) || bytes.Contains(root, []byte("private.txt")) {
		t.Fatalf("unexpected public references: %s", root)
	}
	call(guest, "GET", readLink+"?path=Shared", "", "", 200)
	call(guest, "GET", readLink+"/file?path=private.txt", "", "", 404)
	call(guest, "GET", readLink+"/file?path=Shared%2F..%2Fprivate.txt", "", "", 400)
	download := call(guest, "GET", readLink+"/file?path="+url.QueryEscape("notes (2).txt"), "", "", 200)
	if string(download) != "Archive" {
		t.Fatalf("collision alias downloaded %q, want the Archive reference", download)
	}
	archivePaths := shareArchiveForm("Shared", "Shared/photo.txt", "notes (2).txt")
	assertSharedArchive(t, call(guest, "POST", readLink+"/archive", archivePaths, "", 200), map[string]string{
		"Shared/photo.txt": "shared photo",
		"Shared/new.txt":   "uploaded",
		"notes (2).txt":    "Archive",
	})
	call(guest, "POST", readLink+"/archive", shareArchiveForm("private.txt"), "", 404)
	call(guest, "POST", readLink+"/archive", shareArchiveForm("Shared/../private.txt"), "", 400)
	call(guest, "PUT", readLink+"/file?path=denied.txt", "denied", "", 403)
	call(otherGuest, "PUT", writeLink+"/file?path=notes.txt&replace=1", "overwrite", "", 400)
	call(otherGuest, "DELETE", writeLink+"/file?path=notes.txt", "", "", 401)
	call(owner, "POST", ownerFolder+"/items", `{"paths":["private.txt"]}`, "", 200)
	if updated := call(guest, "GET", readLink, "", "", 200); !bytes.Contains(updated, []byte(`"path":"private.txt"`)) {
		t.Fatalf("the active link did not see the newly added reference: %s", updated)
	}
	uploadedPath := "Contributed/day/new.txt"
	uploadDirectory := "Shared uploads/Trip files--" + folder.ID
	assertStored := func(response []byte, relative, contents string) {
		t.Helper()
		var result struct{ Path string }
		if err := json.Unmarshal(response, &result); err != nil {
			t.Fatal(err)
		}
		if want := uploadDirectory + "/" + relative; result.Path != want {
			t.Fatalf("upload path %q, want %q", result.Path, want)
		}
		if saved, err := vault.Root.ReadFile("files/" + result.Path); err != nil || string(saved) != contents {
			t.Fatalf("the saved file does not match the upload: %q, %v", saved, err)
		}
	}
	assertStored(call(otherGuest, "PUT", writeLink+"/file?path="+url.QueryEscape(uploadedPath), "new bytes", "", 201), uploadedPath, "new bytes")
	call(otherGuest, "PUT", writeLink+"/file?path="+url.QueryEscape(uploadedPath), "collision", "", 409)
	assertStored(call(owner, "PUT", ownerFolder+"/file?path=from-owner.txt", "owner bytes", "", 201), "from-owner.txt", "owner bytes")
	atLimit := strings.Repeat("x", shares.BytesPerMB)
	tooLarge := atLimit + "x"
	assertStored(call(otherGuest, "PUT", writeLink+"/file?path=at-limit.bin", atLimit, "", 201), "at-limit.bin", atLimit)
	rejected := call(otherGuest, "PUT", writeLink+"/file?path=guest-large.bin", tooLarge, "", 413)
	if !bytes.Contains(rejected, []byte("1 MB per file")) {
		t.Fatalf("the upload error did not explain the limit: %s", rejected)
	}
	call(otherGuest, "GET", writeLink+"/file?path=guest-large.bin", "", "", 404)
	if _, err := vault.Root.Stat("files/" + uploadDirectory + "/guest-large.bin"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an oversized contribution was published: %v", err)
	}
	assertStored(call(owner, "PUT", ownerFolder+"/file?path=owner-large.bin", tooLarge, "", 201), "owner-large.bin", tooLarge)
	call(owner, "PATCH", editLink, `{"allowUpload":false}`, "", 200)
	call(otherGuest, "PUT", writeLink+"/file?path=guest-large.bin", tooLarge, "", 403)
	call(owner, "PATCH", editLink, `{"allowUpload":true}`, "", 200)
	call(otherGuest, "PUT", writeLink+"/file?path=guest-large.bin", tooLarge, "", 413)
	call(owner, "PATCH", editLink, `{"maxUploadMB":0}`, "", 200)
	assertStored(call(otherGuest, "PUT", writeLink+"/file?path=guest-large.bin", tooLarge, "", 201), "guest-large.bin", tooLarge)
	call(guest, "GET", readLink+"?path="+url.QueryEscape("Contributed/day"), "", "", 200)
	if data := call(guest, "GET", readLink+"/file?path="+url.QueryEscape(uploadedPath), "", "", 200); string(data) != "new bytes" {
		t.Fatalf("nested download did not resolve to the uploaded file: %q", data)
	}
	if data := call(guest, "GET", readLink+"/file?path=from-owner.txt", "", "", 200); string(data) != "owner bytes" {
		t.Fatalf("owner upload did not appear on the read-only link: %q", data)
	}
	if original, err := vault.Root.ReadFile("files/Trips/notes.txt"); err != nil || string(original) != "Trips" {
		t.Fatalf("adding files altered the original reference: %q, %v", original, err)
	}

	assertStored(call(otherGuest, "PUT", writeLink+"/file?path=guest.JPG", "photo bytes", "", 201), "guest.JPG", "photo bytes")
	assertStored(call(owner, "PUT", ownerFolder+"/file?path=owner.mov", "video bytes", "", 201), "owner.mov", "video bytes")
	heic, err := os.ReadFile("internal/library/testdata/tiled-primary.heic")
	if err != nil {
		t.Fatal(err)
	}
	assertStored(call(otherGuest, "PUT", writeLink+"/file?path=Mixed%2Fphoto.heic&photos=1", string(heic), "", 201), "Mixed/photo.heic", string(heic))
	assertStored(call(otherGuest, "PUT", writeLink+"/file?path=Mixed%2Fnotes.txt", "mixed notes", "", 201), "Mixed/notes.txt", "mixed notes")
	type sharedMedia struct{ Name, MediaType string }
	for _, check := range []struct{ query, name, mediaType string }{
		{"", "owner.mov", "video/quicktime"},
		{"?path=Mixed", "photo.heic", "image/heic"},
	} {
		response := call(guest, "GET", readLink+check.query, "", "", 200)
		var listing struct{ Items []sharedMedia }
		if err := json.Unmarshal(response, &listing); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(listing.Items, sharedMedia{Name: check.name, MediaType: check.mediaType}) {
			t.Fatalf("expected %s to be listed with type %s: %s", check.name, check.mediaType, response)
		}
	}
	call(guest, "PUT", readLink+"/file?path=denied.jpg&photos=1", "denied", "", 403)
	if data := call(guest, "GET", readLink+"/file?path=Mixed%2Fphoto.heic", "", "", 200); !bytes.Equal(data, heic) {
		t.Fatal("the guest HEIC download differed from the original upload")
	}
	if data := call(guest, "GET", readLink+"/file?path=owner.mov", "", "", 200); string(data) != "video bytes" {
		t.Fatal("the guest video download differed from the original upload")
	}
	assertSharedArchive(t, call(guest, "POST", readLink+"/archive",
		shareArchiveForm("Mixed/photo.heic", "Mixed/notes.txt", "owner.mov"), "", 200), map[string]string{
		"Mixed/photo.heic": string(heic),
		"Mixed/notes.txt":  "mixed notes",
		"owner.mov":        "video bytes",
	})
	if _, err := vault.Root.Stat("files/Photos"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a collection upload created a Photos directory: %v", err)
	}
	inboxPath := foldersPath + "/inbox"
	call(otherGuest, "GET", inboxPath, "", "", 401)
	if entries := call(member, "GET", inboxPath, "", "", 200); string(bytes.TrimSpace(entries)) != `{"uploads":[]}` {
		t.Fatalf("another account saw guest contributions: %s", entries)
	}
	loadInbox := func() []shares.InboxItem {
		t.Helper()
		var response struct{ Uploads []shares.InboxItem }
		if err := json.Unmarshal(call(owner, "GET", inboxPath, "", "", 200), &response); err != nil {
			t.Fatal(err)
		}
		return response.Uploads
	}
	entries := loadInbox()
	if len(entries) != 6 {
		t.Fatalf("expected six successful guest uploads, got %+v", entries)
	}
	var nested shares.InboxItem
	for _, item := range entries {
		if item.FolderID != folder.ID || item.FolderName != folder.Name || item.Reviewed || item.UploadedAt.IsZero() {
			t.Fatalf("unexpected contribution: %+v", item)
		}
		if item.Path == uploadDirectory+"/Mixed/photo.heic" {
			nested = item
		}
	}
	if nested.ID == "" {
		t.Fatal("the inbox did not keep the individual file from a nested upload")
	}
	review := ownerFolder + "/inbox/" + nested.ID + "/review"
	call(otherGuest, "POST", review, "", "", 401)
	call(member, "POST", review, "", "", 404)
	for range 2 {
		receipt := call(owner, "POST", review, "", "", 200)
		if !bytes.Contains(receipt, []byte(`"newGuestUploads":5`)) {
			t.Fatalf("review status did not update the count exactly once: %s", receipt)
		}
	}
	for _, item := range loadInbox() {
		if item.Reviewed != (item.ID == nested.ID) {
			t.Fatalf("review status was not applied to the selected upload: %+v", item)
		}
	}
	removeNested, _ := json.Marshal(map[string]string{"path": uploadDirectory + "/Mixed"})
	call(owner, "DELETE", ownerFolder+"/items", string(removeNested), "", 204)
	call(owner, "POST", review, "", "", 404)
	if len(loadInbox()) != 4 {
		t.Fatal("unlinking a shared folder reference did not clear its inbox entries")
	}
	if contents, err := vault.Root.ReadFile("files/" + nested.Path); err != nil || !bytes.Equal(contents, heic) {
		t.Fatalf("unlinking the nested contribution changed the original: %v", err)
	}

	call(member, "DELETE", ownerFolder+"/items", `{"path":"Shared"}`, "", 404)
	call(guest, "DELETE", ownerFolder+"/items", `{"path":"Shared"}`, "", 401)
	call(owner, "DELETE", ownerFolder+"/items", `{"path":""}`, "", 400)
	for _, name := range []string{"Trips/notes.txt", "Shared", "Shared"} {
		body, _ := json.Marshal(map[string]string{"path": name})
		call(owner, "DELETE", ownerFolder+"/items", string(body), "", 204)
	}
	call(guest, "GET", readLink+"/file?path=notes.txt", "", "", 404)
	call(otherGuest, "GET", writeLink+"/file?path=Shared%2Fphoto.txt", "", "", 404)
	if got := call(guest, "GET", readLink+"/file?path="+url.QueryEscape("notes (2).txt"), "", "", 200); string(got) != "Archive" {
		t.Fatalf("sibling alias changed after removal: %q", got)
	}
	for name, want := range map[string]string{"Trips/notes.txt": "Trips", "Shared/photo.txt": "shared photo"} {
		if data, err := vault.Root.ReadFile("files/" + name); err != nil || string(data) != want {
			t.Fatalf("removing reference changed vault file %s: %q, %v", name, data, err)
		}
	}
}
