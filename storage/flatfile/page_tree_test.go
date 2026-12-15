package flatfile_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func TestPageTreeFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "trees", "fr")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"pages":   "items:\n  - entry: " + content.NewID() + "\n",
		"invalid": "items:\n  - entry: bad\n",
		"unknown": "site: en\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := flatfile.Open(root, flatfile.WithoutWatching(), flatfile.WithoutEntries())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.Problems(); len(got) != 2 {
		t.Fatalf("problems = %+v", got)
	}
	for _, name := range []string{"invalid", "unknown"} {
		var invalid *content.ConfigError
		if _, err := s.PageTrees().Find(t.Context(), name, "fr"); !errors.As(err, &invalid) {
			t.Fatalf("malformed %q: %v", name, err)
		}
	}
	trees, err := s.PageTrees().All(t.Context())
	if err != nil || len(trees) != 1 || trees[0].Site != "fr" || trees[0].Collection != "pages" || len(trees[0].Items) != 1 {
		t.Fatalf("trees = %+v, %v", trees, err)
	}
	tree := trees[0]
	tree.Site = ""
	if err := s.PageTrees().Save(t.Context(), tree); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "trees", "pages.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestPageTreeMutationsStayUnderContentRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	s, err := flatfile.Open(root, flatfile.WithoutWatching(), flatfile.WithoutEntries())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tree := &content.PageTree{Collection: "pages", Site: "fr"}
	if err := s.PageTrees().Save(t.Context(), tree); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "trees", "fr")
	if err := os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(outside, "pages.yaml")
	if err := os.WriteFile(path, []byte("unchanged"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := s.PageTrees().Save(t.Context(), tree); err == nil {
		t.Fatal("save followed redirected directory")
	}
	if err := s.PageTrees().Delete(t.Context(), "pages", "fr"); err == nil {
		t.Fatal("delete followed redirected directory")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "unchanged" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
}
