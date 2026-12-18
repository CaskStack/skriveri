package durable_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caskstack/skriveri/internal/durable"
)

func TestSyncDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := durable.SyncDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := durable.SyncDir(filepath.Join(dir, "missing")); err == nil && os.PathSeparator == '/' {
		t.Fatal("syncing a missing directory succeeded")
	}
}
