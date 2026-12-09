// Copyright © 2026 Jaime C. Acosta

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvFilePrecedenceAndQuoting(t *testing.T) {
	t.Setenv("MYBACKUP_TEST_ENV_HOST", "from-process")
	t.Setenv("MYBACKUP_TEST_ENV_BLANK", "")
	filename := filepath.Join(t.TempDir(), ".env")
	const contents = `# Example configuration
MYBACKUP_TEST_ENV_HOST=from-file
MYBACKUP_TEST_ENV_ADDRESS=${MYBACKUP_TEST_ENV_HOST}:8080
MYBACKUP_TEST_ENV_BLANK=from-file
MYBACKUP_TEST_ENV_PASSWORD='literal $VARIABLE # with spaces'
`
	if err := os.WriteFile(filename, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	settings, err := readEnvFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"MYBACKUP_TEST_ENV_HOST":     "from-process",
		"MYBACKUP_TEST_ENV_ADDRESS":  "from-process:8080",
		"MYBACKUP_TEST_ENV_BLANK":    "",
		"MYBACKUP_TEST_ENV_PASSWORD": "literal $VARIABLE # with spaces",
	} {
		if got := settings.get(key); got != want {
			t.Errorf("%s mismatch", key)
		}
	}
	if _, ok := os.LookupEnv("MYBACKUP_TEST_ENV_PASSWORD"); ok {
		t.Error("file values should stay out of the process environment")
	}
}

func TestEnvFileMissingOrInvalid(t *testing.T) {
	filename := filepath.Join(t.TempDir(), ".env")
	if settings, err := readEnvFile(filename); settings != nil || err != nil {
		t.Fatalf("missing .env should be optional, got %v", err)
	}
	const secret = "invalid-password-fixture"
	if err := os.WriteFile(filename, []byte("MYBACKUP_ADMIN_PASSWORD='"+secret), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readEnvFile(filename); err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("an invalid .env should fail without printing its contents")
	}
}
