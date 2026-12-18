package skriveri_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

func TestSaveEntryNormalisesData(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)

		saved := s.save(t, &content.Entry{
			Collection: "blog",
			Slug:       "hello",
			Status:     content.StatusDraft,
			Date:       time.Date(2024, 5, 1, 14, 30, 0, 0, time.FixedZone("CEST", 2*3600)),
			Data: map[string]any{
				"title":        "Hello",
				"views":        float64(42),
				"published_on": "2024-05-01",
				"tags":         []any{"go", "cms"},
			},
		})
		if !content.ValidID(saved.ID) {
			t.Fatalf("ID = %q, want a ULID", saved.ID)
		}
		if v, ok := saved.Data["views"].(int64); !ok || v != 42 {
			t.Errorf("views = %#v, want int64 42", saved.Data["views"])
		}
		if d, ok := saved.Data["published_on"].(time.Time); !ok || !d.Equal(time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("published_on = %#v, want 2024-05-01", saved.Data["published_on"])
		}
		if want := time.Date(2024, 5, 1, 12, 30, 0, 0, time.UTC); !saved.Date.Equal(want) {
			t.Errorf("date = %v, want %v", saved.Date, want)
		}

		found, err := s.cms.EntryBySlug(s.ctx(), "blog", "hello")
		if err != nil || found.ID != saved.ID {
			t.Fatalf("EntryBySlug = %v, %v", found, err)
		}
	})
}

func TestSaveEntryReportsEveryProblem(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)

		_, err := s.cms.SaveEntry(s.ctx(), &content.Entry{
			Collection: "blog",
			Slug:       "Not A Slug",
			Status:     "live",
			Data:       map[string]any{"views": "many", "nope": 1},
		})
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("got %v, want a *content.ValidationError", err)
		}
		if verr.Collection != "blog" || verr.Blueprint != "blog" || verr.Entry != "Not A Slug" {
			t.Errorf("error names collection %q, blueprint %q, entry %q", verr.Collection, verr.Blueprint, verr.Entry)
		}
		for field, rule := range map[string]string{"slug": "slug", "status": "status", "title": "required", "views": "type", "nope": "unknown"} {
			fe := verr.For(field)
			if fe == nil || fe.Rule != rule {
				t.Errorf("%s: got %+v, want rule %q", field, fe, rule)
			}
		}
		if !strings.HasPrefix(err.Error(), "skriveri:") {
			t.Errorf("error %q lacks the skriveri: prefix", err)
		}
	})
}

// The control panel sends null for an empty date or integer, "" for empty
// text, and [] for an empty list. All mean "no value".
func TestEmptyValuesMeanNoValue(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	saved := s.save(t, &content.Entry{Collection: "blog", Slug: "empty", Data: map[string]any{
		"title":        "Empty",
		"summary":      "",
		"content":      "",
		"published_on": nil,
		"views":        nil,
		"category":     "",
		"tags":         []any{},
		"related":      []any{},
		"images":       []string{},
		"featured":     false,
	}})
	want := map[string]any{"title": "Empty", "featured": false}
	if len(saved.Data) != len(want) || saved.Data["title"] != "Empty" || saved.Data["featured"] != false {
		t.Errorf("data = %#v, want %#v", saved.Data, want)
	}

	for _, empty := range []any{nil, "", []any{}} {
		_, err := s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Slug: "x", Data: map[string]any{"title": empty}})
		var verr *content.ValidationError
		if !errors.As(err, &verr) || verr.For("title") == nil || verr.For("title").Rule != "required" {
			t.Errorf("title %#v: got %v, want a required error", empty, err)
		}
	}
}

func TestSaveEntryReportsATakenSlug(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	first := s.post(t, "hello", "Hello", "")

	_, err := s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Slug: "hello", Data: map[string]any{"title": "Again"}})
	var taken *storage.SlugTakenError
	if !errors.Is(err, storage.ErrSlugTaken) || !errors.As(err, &taken) || taken.ID != first.ID {
		t.Fatalf("got %v, want the slug taken by %s", err, first.ID)
	}
}

func TestSaveEntryKeepsAnEntryInItsCollection(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	post := s.post(t, "hello", "Hello", "")

	moved := post.Clone()
	moved.Collection = "pages"
	_, err := s.cms.SaveEntry(s.ctx(), moved)
	var verr *content.ValidationError
	if !errors.As(err, &verr) || verr.For("collection") == nil {
		t.Fatalf("got %v, want a validation error on collection", err)
	}
}

func TestTheServiceReportsWhatIsMissing(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	ctx := s.ctx()

	if _, err := s.cms.Entry(ctx, "01HZY3N7Q8V9W0X1Y2Z3A4B5C6"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("Entry: got %v, want not found", err)
	}
	if _, err := s.cms.Collection(ctx, "news"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("Collection: got %v, want not found", err)
	}
	if _, err := s.cms.SaveEntry(ctx, &content.Entry{Collection: "news", Slug: "x"}); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("SaveEntry: got %v, want not found", err)
	}
	if err := s.cms.DeleteEntry(ctx, "01HZY3N7Q8V9W0X1Y2Z3A4B5C6"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("DeleteEntry: got %v, want not found", err)
	}
}

func TestSearchMatchesTitleOrSlugIgnoringCase(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	s.post(t, "go-tips", "Ten Tips", "")
	s.post(t, "hello", "Hello GOPHERS", "")
	s.post(t, "other", "Other", "")

	q := content.NewQuery("blog").OrderBy("slug", content.Asc)
	found, total, err := s.cms.SearchEntries(s.ctx(), q, "  Go ")
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(found) != 2 || found[0].Slug != "go-tips" || found[1].Slug != "hello" {
		t.Fatalf("got %d %v", total, found)
	}
	page, total, _ := s.cms.SearchEntries(s.ctx(), q.WithLimit(1).WithOffset(1), "go")
	if total != 2 || len(page) != 1 || page[0].Slug != "hello" {
		t.Fatalf("second page: got %d %v", total, page)
	}
}

func TestSchemaDescribesTheBlueprint(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	schema, err := s.cms.Schema(s.ctx(), "pages")
	if err != nil {
		t.Fatal(err)
	}
	props, _ := schema["properties"].(map[string]any)
	if _, ok := props["title"]; !ok || schema["$schema"] != content.JSONSchemaDialect {
		t.Fatalf("schema = %v", schema)
	}
	if _, err := s.cms.Schema(s.ctx(), "news"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("got %v, want not found", err)
	}
}

func TestProblemsListUnreadableFilesAndMissingBlueprints(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	writeFile(t, s.dir, "collections/blog/broken.md", "---\ntitle: [unclosed\n---\n")
	writeFile(t, s.dir, "collections/notes.yaml", "title: Notes\n")
	reloadStore(t, s)

	problems := s.cms.Problems(s.ctx())
	var text []string
	for _, p := range problems {
		text = append(text, p.Path+": "+p.Message)
	}
	all := strings.Join(text, "\n")
	if !strings.Contains(all, "broken.md") || !strings.Contains(all, `blueprint "notes", which does not exist`) {
		t.Fatalf("problems:\n%s", all)
	}
}

// Problems say whether a file was skipped or is in use, and name it by its
// path below the application's directory.
func TestProblemsHaveAKindAndARelativePath(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "content")
	writeConfig(t, dir)
	writeFile(t, dir, "collections/blog/broken.md", "---\ntitle: [unclosed\n---\n")
	writeFile(t, dir, "collections/blog/odd.md", "---\ntitle: Odd\nviews: lots\n---\n")
	writeFile(t, dir, "collections/notes.yaml", "title: Notes\n")
	client, cms := newCMS(t, "content", nil, local, laraveltest.Env(map[string]string{"APP_BASE_PATH": base}))

	got := map[string]string{}
	for _, p := range cms.Problems(client.Context()) {
		got[p.Path] = p.Kind
	}
	want := map[string]string{
		filepath.Join("content", "collections", "blog", "broken.md"): skriveri.ProblemUnreadable,
		filepath.Join("content", "collections", "blog", "odd.md"):    skriveri.ProblemInvalid,
		filepath.Join("content", "blueprints", "notes.yaml"):         skriveri.ProblemInvalid,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problems = %v, want %v", got, want)
	}
	// The entry with an invalid value is still on the site's side.
	if _, err := cms.PublishedBySlug(client.Context(), "blog", "odd"); err != nil {
		t.Errorf("the invalid entry is not public: %v", err)
	}
	// The dashboard shows the same.
	problems := client.Get("/cp").AssertOK().Prop[[]map[string]string]("problems")
	if len(problems) != 3 {
		t.Fatalf("dashboard problems = %v", problems)
	}
	for _, p := range problems {
		if p["kind"] != want[p["path"]] {
			t.Errorf("dashboard problem %v, want kind %q", p, want[p["path"]])
		}
	}
}

// A new entry of a dated collection is dated now when it has no date; an
// update never gives an entry a date.
func TestANewDatedEntryIsDatedNow(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		now := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
		s.TravelTo(now)

		e := s.post(t, "hello", "Hello", "")
		if !e.Date.Equal(now) {
			t.Errorf("date = %v, want %v", e.Date, now)
		}
		// An undated collection stays undated.
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		if !page.Date.IsZero() {
			t.Errorf("a page was dated %v", page.Date)
		}
		// An update that removes the date keeps it removed.
		e.Date = time.Time{}
		updated := s.save(t, e)
		if !updated.Date.IsZero() {
			t.Errorf("an update dated the entry %v", updated.Date)
		}
		// A date given is kept.
		given := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
		other := s.save(t, &content.Entry{Collection: "blog", Slug: "other", Date: given, Data: map[string]any{"title": "Other"}})
		if !other.Date.Equal(given) {
			t.Errorf("date = %v, want %v", other.Date, given)
		}
	})
}

// A published entry of an undated collection with a future date would be
// hidden from the site without a word, so saving it is refused.
func TestAFutureDateInAnUndatedCollectionIsRefused(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		s.TravelTo(time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC))
		future := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)

		_, err := s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "pages", Slug: "later", Status: content.StatusPublished, Date: future, Data: map[string]any{"title": "Later"}})
		var verr *content.ValidationError
		if !errors.As(err, &verr) || verr.For("date") == nil {
			t.Fatalf("got %v, want a date problem", err)
		}
		// A draft is not hidden for its date, and a dated collection schedules.
		d := s.save(t, &content.Entry{Collection: "pages", Slug: "draft", Status: content.StatusDraft, Date: future, Data: map[string]any{"title": "Draft"}})
		s.save(t, &content.Entry{Collection: "blog", Slug: "later", Status: content.StatusPublished, Date: future, Data: map[string]any{"title": "Later"}})

		// Publishing that draft, with its date unchanged, is refused too.
		_, err = s.cms.SaveEntry(s.ctx(), &content.Entry{ID: d.ID, Collection: "pages", Slug: "draft", Status: content.StatusPublished, Date: future, Data: map[string]any{"title": "Draft"}})
		if !errors.As(err, &verr) || verr.For("date") == nil {
			t.Fatalf("publishing a future-dated draft: got %v, want a date problem", err)
		}
	})
}

// colorType is a field type an application adds.
type colorType struct{}

func (colorType) Name() string                        { return "color" }
func (colorType) Describe(content.Field) string       { return `a hex color such as "#ff8800"` }
func (colorType) Schema(content.Field) map[string]any { return map[string]any{"type": "string"} }
func (colorType) Normalize(f content.Field, v any) (any, error) {
	s, ok := v.(string)
	if !ok || len(s) != 7 || s[0] != '#' {
		return nil, content.Invalid("color", "must be a hex color such as \"#ff8800\"")
	}
	return strings.ToLower(s), nil
}

func TestApplicationsMayAddFieldTypes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFile(t, dir, "blueprints/swatches.yaml", "fields:\n  - handle: color\n    type: color\n")
	writeFile(t, dir, "collections/swatches.yaml", "title: Swatches\n")
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
		cfg.FieldTypes = []content.FieldType{colorType{}}
	})

	if _, ok := cms.FieldTypes().Get("color"); !ok {
		t.Fatal("the color type is not registered")
	}
	saved, err := cms.SaveEntry(client.Context(), &content.Entry{Collection: "swatches", Slug: "orange", Data: map[string]any{"color": "#FF8800"}})
	if err != nil || saved.Data["color"] != "#ff8800" {
		t.Fatalf("got %v, %v", saved, err)
	}
	if _, err := cms.SaveEntry(client.Context(), &content.Entry{Collection: "swatches", Slug: "bad", Data: map[string]any{"color": "orange"}}); err == nil {
		t.Fatal("an invalid color saved")
	}
}

func TestRegisterFailsFastOnBadSettings(t *testing.T) {
	t.Parallel()
	file := t.TempDir() + "/file"
	if err := writeAt(file); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		configure func(cfg *skriveri.Config)
		want      string
	}{
		"content path is a file": {func(cfg *skriveri.Config) { cfg.ContentPath = file }, "is a file"},
		"empty content path":     {func(cfg *skriveri.Config) { cfg.ContentPath = " " }, "SKRIVERI_CONTENT_PATH"},
		"nil field type":         {func(cfg *skriveri.Config) { cfg.FieldTypes = []content.FieldType{nil} }, "is nil"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := laravel.New(laravel.Options{
				Config:   laraveltest.Config(),
				Env:      config.NewEnv(nil),
				Packages: []laravel.Package{skriveri.New(tc.configure)},
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error containing %q", err, tc.want)
			}
		})
	}
}

func writeAt(path string) error {
	return content.WriteFileAtomic(path, []byte("not a directory"))
}

// A relative content path is resolved against the application's base path.
func TestARelativeContentPathIsBelowTheBasePath(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	cms := skriveri.New(func(cfg *skriveri.Config) { cfg.ContentPath = "site/content" })
	app, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"APP_BASE_PATH": base}),
		Packages: []laravel.Package{cms},
		Configure: func(cfg *config.Config, _ *config.Env) {
			cfg.App.BasePath = base
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if got, want := cms.Config().ContentPath, base+"/site/content"; got != want {
		t.Fatalf("ContentPath = %q, want %q", got, want)
	}
}

// Laravel may call Register more than once on the same value; each call
// sets the package up the same way.
func TestRegisterIsRepeatable(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	cms := skriveri.New(func(cfg *skriveri.Config) {
		cfg.FieldTypes = []content.FieldType{colorType{}}
	})
	t.Cleanup(func() { cms.Close() })
	env := laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false", "APP_ENV": "local"})

	var clients []*laraveltest.Client
	for range 3 {
		clients = append(clients, laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cms}}, env))
	}
	if got := cms.Config().ContentPath; got != dir {
		t.Fatalf("ContentPath = %q, want %q", got, dir)
	}
	for _, client := range clients {
		client.Get("/cp").AssertOK().AssertProp("nav.collections.0.handle", "blog")
		client.Command("skriveri:collections").AssertSuccessful().AssertOutputContains("blog")
	}
}

func TestTheStoreOpensOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t)

	stores := make([]storage.Store, 50)
	var wg sync.WaitGroup
	for i := range stores {
		wg.Go(func() {
			st, err := s.cms.Store()
			if err != nil {
				t.Error(err)
			}
			stores[i] = st
		})
	}
	wg.Wait()
	for _, st := range stores {
		if st != stores[0] {
			t.Fatal("Store returned different stores")
		}
	}
}

// closeCounter is a store an application supplies.
type closeCounter struct {
	storage.Store
	mu     sync.Mutex
	closed int
}

func (c *closeCounter) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed++
	return nil
}

func TestASuppliedStoreIsUsedAndNotClosed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	ff, err := flatfile.Open(dir, flatfile.WithoutWatching())
	if err != nil {
		t.Fatal(err)
	}
	supplied := &closeCounter{Store: ff}
	client, cms := newCMS(t, "/nonexistent/never/opened", func(cfg *skriveri.Config) { cfg.Store = supplied }, local)

	if st, _ := cms.Store(); st != supplied {
		t.Fatal("the CMS does not use the supplied store")
	}
	client.Get("/cp").AssertOK().AssertProp("collections.0.handle", "blog")
	if err := cms.Close(); err != nil {
		t.Fatal(err)
	}
	if supplied.closed != 0 {
		t.Fatal("the CMS closed a store it was given")
	}
}

func TestAStoreThatCannotOpenSaysWhy(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	if err := writeAt(parent + "/blocker"); err != nil {
		t.Fatal(err)
	}
	// The content path's parent is a file, so the directory can't be made.
	_, cms := newCMS(t, parent+"/blocker/content", nil)

	_, err := cms.Collections(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cannot open the content store") || !strings.Contains(err.Error(), "SKRIVERI_CONTENT_PATH") {
		t.Fatalf("got %v", err)
	}
	if p := cms.Problems(context.Background()); len(p) != 1 {
		t.Fatalf("problems = %v, want the open error", p)
	}
}

// With watching on, the store sees files written by others until it is
// closed, and closing stops the watcher.
func TestAWatchingStoreClosesCleanly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	client, cms := newCMS(t, dir, nil, laraveltest.Env(map[string]string{"SKRIVERI_WATCH": "true"}))
	ctx := client.Context()
	if _, err := cms.Collections(ctx); err != nil {
		t.Fatal(err)
	}

	writeFile(t, dir, "collections/blog/outside.md", "---\ntitle: Outside\n---\n")
	waitFor(t, func() bool {
		_, err := cms.EntryBySlug(ctx, "blog", "outside")
		return err == nil
	})

	// Closing happens on shutdown through the package's tick.
	if err := client.Tick("skriveri:close-store"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "collections/blog/after.md", "---\ntitle: After\n---\n")
	time.Sleep(400 * time.Millisecond)
	if _, err := cms.EntryBySlug(ctx, "blog", "after"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("after closing, the store still sees new files: %v", err)
	}
	if err := cms.Close(); err != nil {
		t.Fatalf("closing twice: %v", err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAValueWithANulCharacterIsRefusedOnEveryDriver(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		_, err := s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Slug: "nul", Data: map[string]any{"title": "Hello", "summary": "a\x00b"}})
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("err = %v, want a validation error", err)
		}
		if fe := verr.For("summary"); fe == nil || fe.Rule != "nul_character" {
			t.Fatalf("errors = %v", verr.Errors)
		}
	})
}
