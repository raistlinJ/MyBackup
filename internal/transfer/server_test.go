// Copyright © 2026 Jaime C. Acosta

package transfer

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"io"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"mybackup/internal/storage"
)

func TestSFTPWorkspace(t *testing.T) {
	data := t.TempDir()
	base, err := os.OpenRoot(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { base.Close() })
	workspace, err := storage.CreateVault(base, "account")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workspace.Root.Close() })
	if err := workspace.Root.WriteFile("trash/private.txt", []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := workspace.Root.Symlink("../trash", "files/escape"); err != nil {
		t.Fatal(err)
	}

	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	var enabled atomic.Bool
	enabled.Store(true)
	server, err := New(data, func(username, password string) bool {
		return username == "backup" && password == "test-password"
	}, func(username string, key ssh.PublicKey) bool {
		return username == "backup" && bytes.Equal(key.Marshal(), signer.PublicKey().Marshal())
	}, func(username string) (*storage.Workspace, error) {
		if username != "backup" || !enabled.Load() {
			return nil, os.ErrNotExist
		}
		return workspace, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })

	dial := func(method ssh.AuthMethod) (*ssh.Client, error) {
		return ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{
			User:    "backup",
			Auth:    []ssh.AuthMethod{method},
			Timeout: 2 * time.Second,
			HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
				if ssh.FingerprintSHA256(key) != server.Fingerprint() {
					return os.ErrPermission
				}
				return nil
			},
		})
	}
	if unexpected, err := dial(ssh.Password("wrong-password")); err == nil {
		unexpected.Close()
		t.Fatal("accepted incorrect password")
	}
	connection, err := dial(ssh.Password("test-password"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	session, err := connection.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Shell(); err == nil {
		t.Fatal("accepted a shell request")
	}
	session.Close()

	client, err := sftp.NewClient(connection)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	checkRevision := func(want uint64, operation string) {
		t.Helper()
		if got := workspace.Revision(); got != want {
			t.Fatalf("revision after %s = %d, want %d", operation, got, want)
		}
	}
	if err := client.Mkdir("/photos"); err != nil {
		t.Fatal(err)
	}
	checkRevision(1, "mkdir")
	file, err := client.Create("/photos/upload")
	if err != nil {
		t.Fatal(err)
	}
	workspace.Mu.Lock()
	openWriters := workspace.Writers
	workspace.Mu.Unlock()
	if openWriters != 1 {
		t.Fatalf("open writers = %d, want 1", openWriters)
	}
	if _, err := file.Write([]byte("test upload")); err != nil {
		t.Fatal(err)
	}
	checkRevision(1, "writing to an open handle")
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	checkRevision(2, "closing an upload")
	if ok, _, err := connection.SendRequest(checksumRequest, true, nil); err != nil || !ok {
		t.Fatalf("checksum capability: %v, %v", ok, err)
	}
	check := func(path string) (bool, []byte) {
		t.Helper()
		ok, data, err := connection.SendRequest(checksumRequest, true, ssh.Marshal(struct{ Path string }{path}))
		if err != nil {
			t.Fatal(err)
		}
		return ok, data
	}
	expected := sha256.Sum256([]byte("test upload"))
	if ok, digest := check("/photos/upload"); !ok || !bytes.Equal(digest, expected[:]) {
		t.Fatalf("unexpected checksum: %x", digest)
	}
	for _, denied := range []string{"/photos", "/escape/private.txt", "/../trash/private.txt", "/missing"} {
		if ok, _ := check(denied); ok {
			t.Fatalf("checksum should be unavailable for %s", denied)
		}
	}
	if err := client.PosixRename("/photos/upload", "/photos/café.jpg"); err != nil {
		t.Fatal(err)
	}
	checkRevision(3, "POSIX rename")
	modified := time.Unix(1700000000, 0)
	if err := client.Chtimes("/photos/café.jpg", modified, modified); err != nil {
		t.Fatal(err)
	}
	checkRevision(4, "changing file timestamps")
	entries, err := client.ReadDir("/photos")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "café.jpg" || !entries[0].ModTime().Equal(modified) {
		t.Fatalf("unexpected directory listing: %v", entries)
	}
	for _, forbidden := range []string{"/../trash/private.txt", "/escape/private.txt"} {
		if escaped, err := client.Open(forbidden); err == nil {
			escaped.Close()
			t.Fatalf("opened a file outside the SFTP workspace: %s", forbidden)
		}
	}
	if err := client.Symlink("/photos/café.jpg", "/link"); err == nil {
		t.Fatal("created a symbolic link")
	}

	publicKeyConnection, err := dial(ssh.PublicKeys(signer))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { publicKeyConnection.Close() })
	publicKeyClient, err := sftp.NewClient(publicKeyConnection)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { publicKeyClient.Close() })
	download, err := publicKeyClient.Open("/photos/café.jpg")
	if err != nil {
		t.Fatal(err)
	}
	contents, err := io.ReadAll(download)
	download.Close()
	if err != nil || string(contents) != "test upload" {
		t.Fatalf("download = %q, %v", contents, err)
	}
	checkRevision(4, "listing and downloading")

	if err := client.Rename("/photos/café.jpg", "/photos/renamed.jpg"); err != nil {
		t.Fatal(err)
	}
	checkRevision(5, "standard rename")
	if err := client.Remove("/photos/renamed.jpg"); err != nil {
		t.Fatal(err)
	}
	checkRevision(6, "removing a file")
	if err := client.RemoveDirectory("/photos"); err != nil {
		t.Fatal(err)
	}
	checkRevision(7, "removing a directory")

	interrupted, err := client.Create("/interrupted")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := interrupted.Write([]byte("partial upload")); err != nil {
		t.Fatal(err)
	}
	enabled.Store(false)
	server.Disconnect("backup")
	if _, err := client.ReadDir("/"); err == nil {
		t.Fatal("revoked SFTP connection remained active")
	}
	if _, err := publicKeyClient.ReadDir("/"); err == nil {
		t.Fatal("revoked public key connection remained active")
	}
	if unexpected, err := dial(ssh.Password("test-password")); err == nil {
		unexpected.Close()
		t.Fatal("revoked account could reconnect")
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	workspace.Mu.Lock()
	openWriters = workspace.Writers
	workspace.Mu.Unlock()
	if openWriters != 0 {
		t.Fatalf("open writers after disconnect = %d, want 0", openWriters)
	}
	checkRevision(8, "disconnecting an upload with bytes on disk")

	persisted, err := loadHostKey(data)
	if err != nil {
		t.Fatal(err)
	}
	if ssh.FingerprintSHA256(persisted.PublicKey()) != server.Fingerprint() {
		t.Fatal("host key fingerprint changed")
	}
}
