package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("value with spaces \r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_SECRET", "")
	t.Setenv("TEST_SECRET_FILE", path)
	got, err := Secret("TEST_SECRET")
	if err != nil || got != "value with spaces " {
		t.Fatalf("file secret not preserved: %q, %v", got, err)
	}
	t.Setenv("TEST_SECRET", "direct-value")
	if _, err := Secret("TEST_SECRET"); err == nil || strings.Contains(err.Error(), "direct-value") {
		t.Fatalf("conflicting configuration not rejected safely: %v", err)
	}
	t.Setenv("TEST_SECRET", "")
	t.Setenv("TEST_SECRET_FILE", filepath.Join(t.TempDir(), "missing-sensitive-path"))
	if _, err := Secret("TEST_SECRET"); err == nil || strings.Contains(err.Error(), "missing-sensitive-path") {
		t.Fatalf("missing file not rejected safely: %v", err)
	}
	if err := os.WriteFile(path, []byte("first\nsecond"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_SECRET_FILE", path)
	if _, err := Secret("TEST_SECRET"); err == nil {
		t.Fatal("multiline file accepted")
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", maxSecretSize+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Secret("TEST_SECRET"); err == nil {
		t.Fatal("oversized file accepted")
	}
	t.Setenv("TEST_SECRET_FILE", "")
	t.Setenv("TEST_SECRET", "direct-value")
	if got, err := Secret("TEST_SECRET"); err != nil || got != "direct-value" {
		t.Fatalf("direct secret not supported: %v", err)
	}
}
