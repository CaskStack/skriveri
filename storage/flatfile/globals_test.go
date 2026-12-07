package flatfile_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// Globals of the reopening store reload the index before every read.
func (r *reopening) Globals() storage.GlobalRepository { return reloadingGlobals{r.Store} }

type reloadingGlobals struct{ s *flatfile.Store }

func (r reloadingGlobals) Find(ctx context.Context, handle string) (*content.GlobalValues, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Globals().Find(ctx, handle)
}

func (r reloadingGlobals) FindInSite(ctx context.Context, handle, site string) (*content.GlobalValues, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Globals().FindInSite(ctx, handle, site)
}

func (r reloadingGlobals) All(ctx context.Context) ([]*content.GlobalValues, error) {
	if err := r.s.Reload(); err != nil {
		return nil, err
	}
	return r.s.Globals().All(ctx)
}

func (r reloadingGlobals) Save(ctx context.Context, g *content.GlobalValues) error {
	return r.s.Globals().Save(ctx, g)
}

// openGlobals opens a store in dir with the site global set defined.
func openGlobals(t *testing.T, dir string, opts ...flatfile.Option) *flatfile.Store {
	t.Helper()
	s, err := flatfile.Open(dir, append([]flatfile.Option{flatfile.WithoutWatching()}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := t.Context()
	if err := s.Blueprints().Save(ctx, storagetest.SiteBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "site", Title: "Site settings"}); err != nil {
		t.Fatal(err)
	}
	return s
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGlobalValuesFile(t *testing.T) {
	dir := t.TempDir()
	clock := time.Date(2026, 12, 8, 10, 30, 0, 0, time.UTC)
	s := openGlobals(t, dir, flatfile.WithClock(func() time.Time { return clock }))
	ctx := t.Context()
	data, err := storagetest.SiteBlueprint().Validate(content.NewFieldTypes(), map[string]any{
		"logo":        []any{"images/logo.png"},
		"footer":      "Made with **Skriveri**.\n\nSee [the docs](https://example.com).",
		"site_name":   "Skriveri",
		"launched_on": "2024-05-01",
		"maintenance": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	data["zebra"] = "unknown keys come last, sorted"
	data["alpha"] = int64(1)
	g := &content.GlobalValues{Handle: "site", Data: data}
	if err := s.Globals().Save(ctx, g); err != nil {
		t.Fatal(err)
	}
	if !g.UpdatedAt.Equal(clock) {
		t.Errorf("UpdatedAt = %v, want the clock's %v", g.UpdatedAt, clock)
	}
	path := filepath.Join(dir, "globals", "site", "values.yaml")
	want := `site_name: Skriveri
footer: |-
  Made with **Skriveri**.

  See [the docs](https://example.com).
maintenance: false
launched_on: 2024-05-01
logo:
  - images/logo.png
alpha: 1
zebra: unknown keys come last, sorted
`
	if got := readFile(t, path); got != want {
		t.Errorf("values file:\n%s\nwant:\n%s", got, want)
	}
	if def := readFile(t, filepath.Join(dir, "globals", "site.yaml")); def != "title: Site settings\n" {
		t.Errorf("definition file = %q", def)
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.ModTime().Equal(clock) {
		t.Errorf("the file's modification time is %v, want UpdatedAt %v", fi.ModTime(), clock)
	}

	// A fresh store reads the same values back, with UpdatedAt from the
	// file's modification time.
	again, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	got, err := again.Globals().Find(ctx, "site")
	if err != nil {
		t.Fatal(err)
	}
	if !got.UpdatedAt.Equal(clock) || got.Data["site_name"] != "Skriveri" || got.Data["zebra"] == nil {
		t.Errorf("reopened values = %+v", got)
	}
	if _, ok := got.Data["launched_on"].(time.Time); !ok {
		t.Errorf("launched_on = %T, want a time.Time normalised by the date field", got.Data["launched_on"])
	}
}

func TestGlobalValuesHandWritten(t *testing.T) {
	dir := t.TempDir()
	s := openGlobals(t, dir)
	ctx := t.Context()
	path := filepath.Join(dir, "globals", "site", "values.yaml")
	// Keys out of order, with a comment: an unchanged save leaves it.
	hand := "# Edited by hand\ntagline: Hello\nsite_name: Hand-written\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(hand), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	g, err := s.Globals().Find(ctx, "site")
	if err != nil {
		t.Fatal(err)
	}
	if g.Data["site_name"] != "Hand-written" || g.UpdatedAt.IsZero() {
		t.Fatalf("Find = %+v", g)
	}
	if err := s.Globals().Save(ctx, g); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != hand {
		t.Errorf("an unchanged save rewrote the hand-written file:\n%s", got)
	}
	g.Data["tagline"] = "Changed"
	if err := s.Globals().Save(ctx, g); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "site_name: Hand-written\ntagline: Changed\n" {
		t.Errorf("a changed save wrote:\n%s", got)
	}
}

func TestGlobalFileProblems(t *testing.T) {
	dir := t.TempDir()
	s := openGlobals(t, dir)
	write := func(rel, text string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("globals/site/values.yaml", "site_name: [unclosed\n")
	write("globals/orphan/values.yaml", "a: b\n")
	write("globals/broken.yaml", "nope: true\n")
	write("globals/list/values.yaml", "- a\n")
	write("globals/list.yaml", "title: List\n")
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	problems := map[string]string{}
	for _, p := range s.Problems() {
		rel, _ := filepath.Rel(dir, p.Path)
		problems[filepath.ToSlash(rel)] = string(p.Kind) + ": " + p.Err.Error()
	}
	for path, want := range map[string]string{
		"globals/site/values.yaml":   "unreadable: skriveri: the values are not valid YAML",
		"globals/orphan/values.yaml": `unreadable: skriveri: values were found but global set "orphan" is not defined`,
		"globals/broken.yaml":        `unreadable: skriveri: global set "broken"`,
		"globals/list/values.yaml":   "unreadable: skriveri: the values must be a YAML mapping",
	} {
		if !strings.HasPrefix(problems[path], want) {
			t.Errorf("problem with %s = %q, want it to start with %q", path, problems[path], want)
		}
	}
	// The unreadable values read as none, and the set is still defined.
	g, err := s.Globals().Find(t.Context(), "site")
	if err != nil || len(g.Data) != 0 {
		t.Errorf("Find(site) = %+v, %v", g, err)
	}
}

func TestGlobalsWithoutEntries(t *testing.T) {
	dir := t.TempDir()
	full := openGlobals(t, dir)
	ctx := t.Context()
	if err := full.Globals().Save(ctx, &content.GlobalValues{Handle: "site", Data: map[string]any{"site_name": "Files"}}); err != nil {
		t.Fatal(err)
	}
	config, err := flatfile.Open(dir, flatfile.WithoutEntries(), flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	if sets, _ := config.GlobalSets().All(ctx); len(sets) != 1 {
		t.Errorf("a configuration-only store has global sets %v, want site", sets)
	}
	g, err := config.Globals().Find(ctx, "site")
	if err != nil || len(g.Data) != 0 {
		t.Errorf("a configuration-only store read values %+v, %v; want none", g, err)
	}
	if err := config.Globals().Save(ctx, &content.GlobalValues{Handle: "site", Data: map[string]any{"site_name": "x"}}); err == nil {
		t.Errorf("a configuration-only store saved global values")
	}
}

func TestGlobalsWatching(t *testing.T) {
	dir := t.TempDir()
	s, err := flatfile.Open(dir, flatfile.WithDebounce(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	if err := s.GlobalSets().Save(ctx, &content.GlobalSet{Handle: "site"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "globals", "site", "values.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("site_name: From Git\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		g, err := s.Globals().Find(ctx, "site")
		if err == nil && g.Data["site_name"] == "From Git" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the store did not pick up a values file written by someone else: %+v, %v", g, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
