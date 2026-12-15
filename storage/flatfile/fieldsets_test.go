package flatfile_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func TestFieldsetWatchAndCopy(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "blueprints", "page.yaml"), "imports: [seo]\n")
	s, err := flatfile.Open(dir, flatfile.WithoutEntries(), flatfile.WithDebounce(10*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	wantProblems(t, s, "page.yaml", "seo")
	ctx := t.Context()
	if _, err := s.Blueprints().Find(ctx, "page"); err == nil {
		t.Fatal("missing fieldset silently dropped")
	}
	path := filepath.Join(dir, "fieldsets", "seo.yaml")
	write(t, path, "fields: [{handle: description, type: text}]\n")
	eventually(t, "a new fieldset", func() bool {
		b, err := s.Blueprints().Find(ctx, "page")
		return err == nil && len(b.Fields) == 1 && b.Fields[0].Handle == "description"
	})
	write(t, path, "fields: [{handle: summary, type: text}]\n")
	eventually(t, "an edited fieldset", func() bool {
		b, err := s.Blueprints().Find(ctx, "page")
		return err == nil && len(b.Fields) == 1 && b.Fields[0].Handle == "summary"
	})
	target := t.TempDir()
	dst, err := flatfile.Open(target, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if _, err := storage.Copy(ctx, dst, s); err != nil {
		t.Fatal(err)
	}
	data := read(t, filepath.Join(target, "blueprints", "page.yaml"))
	if !strings.Contains(data, "imports:") || strings.Contains(data, "summary") {
		t.Errorf("flattened imports: %s", data)
	}
	b, err := dst.Blueprints().Find(ctx, "page")
	if err != nil || len(b.Fields) != 1 || b.Fields[0].Handle != "summary" {
		t.Fatalf("copied blueprint: %+v %v", b, err)
	}
}

func TestCopySkipsUnresolvedBlueprint(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "blueprints", "post.yaml"), "imports: [extra]\n")
	src := open(t, dir)
	target := t.TempDir()
	dst := open(t, target)
	ctx := t.Context()
	set := &content.Blueprint{Handle: "extra", Fields: []content.Field{{Handle: "summary", Type: "text"}}}
	if err := dst.Blueprints().(storage.BlueprintSources).SaveFieldset(ctx, set); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Copy(ctx, dst, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "blueprints", "post.yaml")); !os.IsNotExist(err) {
		t.Fatalf("unresolved source copied: %v", err)
	}
}
