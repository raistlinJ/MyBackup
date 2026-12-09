// Copyright © 2026 Jaime C. Acosta

package accounts

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAdminChangesRequireCurrentAuthority(t *testing.T) {
	const password = "temporary test password"
	state := t.TempDir()
	store, err := Open(state, filepath.Join(state, "vaults"), "admin", password)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	admin, ok := store.Authenticate("admin", password)
	if !ok {
		t.Fatal("bootstrap administrator could not sign in")
	}
	deputy, err := store.Create(admin, "deputy", password, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	demoted := false
	if _, err := store.Update(admin, deputy.Username, Change{Admin: &demoted}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(deputy, "extra", password, true, nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("admin creation through an old session got %v", err)
	}
	if err := store.Delete(deputy, admin.Username); !errors.Is(err, ErrForbidden) {
		t.Fatalf("admin deletion through an old session got %v", err)
	}
	if _, err := store.Update(admin, admin.Username, Change{Admin: &demoted}, true); err == nil {
		t.Fatal("the last administrator was demoted")
	}
}

func TestCreateProvisionsSeparateVault(t *testing.T) {
	store, admin, base := openTestStore(t)
	checkVaultDirectories(t, base, admin.ID)

	user, err := store.Create(admin, "member", "temporary test password", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkVaultDirectories(t, base, user.ID)
	file := filepath.Join(base, user.ID, "files", "saved.txt")
	if err := os.WriteFile(file, []byte("preserved backup"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(admin, user.Username); err != nil {
		t.Fatal(err)
	}
	replacement, err := store.Create(admin, user.Username, "another test password", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkVaultDirectories(t, base, replacement.ID)
	if replacement.ID == user.ID {
		t.Fatal("replacement reused the removed account's storage")
	}
	if contents, err := os.ReadFile(file); err != nil || string(contents) != "preserved backup" {
		t.Fatalf("original backup got %q, %v", contents, err)
	}
	entries, err := os.ReadDir(filepath.Join(base, replacement.ID, "files"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("replacement's storage got %v, %v", entries, err)
	}
}

func TestCreateRollsBackVaultIfAccountSaveFails(t *testing.T) {
	store, admin, base := openTestStore(t)
	database := store.databasePath()
	if err := os.Rename(database, database+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(database, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(admin, "member", "temporary test password", false, nil); err == nil {
		t.Fatal("create succeeded when its account record could not be saved")
	}
	if _, exists := store.Lookup("member"); exists {
		t.Fatal("failed account was registered")
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) != 1 || entries[0].Name() != admin.ID {
		t.Fatalf("failed account left storage behind: %v, %v", entries, err)
	}
}

func TestReopenDoesNotCreateMissingProvisionedVault(t *testing.T) {
	store, admin, _ := openTestStore(t)
	empty := t.TempDir()
	other, err := Open(store.directory, empty, "admin", "")
	if err == nil {
		other.Close()
		t.Fatal("server opened an empty vault base for an existing account")
	}
	if _, err := os.Stat(filepath.Join(empty, admin.ID)); !os.IsNotExist(err) {
		t.Fatalf("reopening created a replacement vault: %v", err)
	}
}

func openTestStore(t *testing.T) (*Store, User, string) {
	t.Helper()
	base := filepath.Join(t.TempDir(), "backups")
	store, err := Open(t.TempDir(), base, "admin", "temporary test password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	admin, _ := store.Lookup("admin")
	return store, admin, base
}

func checkVaultDirectories(t *testing.T, base, id string) {
	t.Helper()
	for _, path := range []string{"", "files", "trash"} {
		info, err := os.Lstat(filepath.Join(base, id, path))
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			t.Fatalf("vault directory %q was not provisioned privately: %v, %v", path, info, err)
		}
	}
}
