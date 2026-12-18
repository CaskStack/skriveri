package skriveri_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestModulePathsArePortable checks every file in the module against the
// rules Go applies when it packages a module version: a path element that
// Windows reserves (con, prn, aux, nul, com1-9, lpt1-9, with any
// extension) makes the version impossible to download.
func TestModulePathsArePortable(t *testing.T) {
	reserved := map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}
	for i := '1'; i <= '9'; i++ {
		reserved["com"+string(i)] = true
		reserved["lpt"+string(i)] = true
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && path != "." && (strings.HasPrefix(name, ".") || name == "node_modules") {
			return filepath.SkipDir
		}
		base, _, _ := strings.Cut(strings.ToLower(name), ".")
		if reserved[base] {
			t.Errorf("%s: %q is reserved on Windows, so Go cannot package a module that holds it: rename it", path, name)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
