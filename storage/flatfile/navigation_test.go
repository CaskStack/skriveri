package flatfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func TestNavigationFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "navigation", "fr")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"main":    "title: Menu\nitems:\n  - label: Accueil\n    url: /fr\n",
		"unsafe":  "items:\n  - label: Go\n    url: javascript:bad\n",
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
	menus, err := s.Navigations().All(t.Context())
	if err != nil || len(menus) != 1 || menus[0].Site != "fr" || menus[0].Handle != "main" || len(menus[0].Items) != 1 || menus[0].Items[0].URL != "/fr" {
		t.Fatalf("menus = %+v, %v", menus, err)
	}
	if err := s.Navigations().Save(t.Context(), &content.Navigation{Handle: "main", Title: "Home"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "navigation", "main.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestNavigationRejectsInvalidPathComponents(t *testing.T) {
	root := t.TempDir()
	s, err := flatfile.Open(root, flatfile.WithoutWatching(), flatfile.WithoutEntries())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, n := range []content.Navigation{
		{Handle: "../main"}, {Handle: "fr/main"}, {Handle: "main", Site: ".."}, {Handle: "main", Site: "fr/sub"},
	} {
		if err := s.Navigations().Save(t.Context(), &n); err == nil {
			t.Fatalf("accepted invalid menu path %+v", n)
		}
	}
	for _, path := range []string{"main.yaml", "navigation"} {
		if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
			t.Fatalf("unexpected %s after rejected save: %v", path, err)
		}
	}
}

func TestNavigationMutationsStayUnderContentRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	s, err := flatfile.Open(root, flatfile.WithoutWatching(), flatfile.WithoutEntries())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	menus := s.Navigations()
	n := &content.Navigation{Handle: "main", Site: "fr", Title: "Main"}
	if err := menus.Save(t.Context(), n); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "navigation", "fr")
	if err := os.Rename(dir, dir+"-old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(outside, "main.yaml")
	if err := os.WriteFile(path, []byte("unchanged"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := menus.Save(t.Context(), n); err == nil {
		t.Fatal("save followed redirected directory")
	}
	if err := menus.Delete(t.Context(), n.Handle, n.Site); err == nil {
		t.Fatal("delete followed redirected directory")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "unchanged" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
}
