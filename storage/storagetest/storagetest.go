// Package storagetest holds the contract tests every Skriveri storage
// driver must pass. A driver's tests call [Run] with a function that opens
// a fresh, empty store:
//
//	func TestContract(t *testing.T) {
//		storagetest.Run(t, func(t *testing.T) storage.Store {
//			s, err := mydriver.Open(t.TempDir())
//			if err != nil {
//				t.Fatal(err)
//			}
//			t.Cleanup(func() { s.Close() })
//			return s
//		})
//	}
//
// A driver whose repositories need a context of their own, such as one that
// carries a Laravel application, calls [RunWith] instead.
//
// The suite creates the collections and blueprints it needs through the
// store's own repositories.
package storagetest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Run runs the contract suite. newStore must return a new, empty store
// each time it is called; the suite calls it once per subtest. The suite
// passes each subtest's t.Context() to the store's repositories; use
// [RunWith] for a driver that needs a context of its own.
func Run(t *testing.T, newStore func(t *testing.T) storage.Store) {
	t.Helper()
	RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
		return newStore(t), t.Context()
	})
}

// RunWith runs the contract suite for a driver whose repositories need a
// particular context, such as one that carries a Laravel application or a
// database connection. newStore must return a new, empty store each time it
// is called, with the context the suite passes to every repository call on
// that store; the suite calls it once per subtest. The context should end
// when the subtest does, as t.Context() does:
//
//	storagetest.RunWith(t, func(t *testing.T) (storage.Store, context.Context) {
//		client := laraveltest.New(t, options)
//		return newStore(t, client), client.Context()
//	})
func RunWith(t *testing.T, newStore func(t *testing.T) (storage.Store, context.Context)) {
	t.Helper()
	h := func(test func(t *testing.T, s *suite)) func(t *testing.T) {
		return func(t *testing.T) {
			store, ctx := newStore(t)
			s := &suite{store: store, ctx: ctx, types: content.NewFieldTypes()}
			s.setup(t)
			test(t, s)
		}
	}
	plain := func(test func(t *testing.T, store storage.Store, ctx context.Context)) func(t *testing.T) {
		return func(t *testing.T) {
			store, ctx := newStore(t)
			test(t, store, ctx)
		}
	}
	t.Run("Blueprints", plain(testBlueprints))
	t.Run("Fieldsets", plain(testFieldsets))
	t.Run("Navigations", plain(testNavigations))
	t.Run("PageTrees", plain(testPageTrees))
	t.Run("Collections", plain(testCollections))
	t.Run("ConfigDelete", h(testConfigDelete))
	t.Run("Create", h(testCreate))
	t.Run("WorkingCopies", h(testWorkingCopies))
	t.Run("CreateWithID", h(testCreateWithID))
	t.Run("CreateKeepsCreatedAt", h(testCreateKeepsCreatedAt))
	t.Run("Update", h(testUpdate))
	t.Run("UnchangedSave", h(testUnchangedSave))
	t.Run("ReturnsCopies", h(testReturnsCopies))
	t.Run("NotFound", h(testNotFound))
	t.Run("InvalidEntry", h(testInvalidEntry))
	t.Run("UnknownCollection", h(testUnknownCollection))
	t.Run("SlugUnique", h(testSlugUnique))
	t.Run("SlugRename", h(testSlugRename))
	t.Run("Delete", h(testDelete))
	t.Run("RoundTrip", h(testRoundTrip))
	t.Run("RoundTripEmptyValues", h(testRoundTripEmptyValues))
	t.Run("EntryDates", h(testEntryDates))
	t.Run("QueryOperators", h(testQueryOperators))
	t.Run("QueryStatus", h(testQueryStatus))
	t.Run("QueryOrder", h(testQueryOrder))
	t.Run("QueryPagination", h(testQueryPagination))
	t.Run("QueryCollectionScope", h(testQueryCollectionScope))
	t.Run("QueryInvalid", h(testQueryInvalid))
	t.Run("QueryMatrix", h(testQueryMatrix))
	t.Run("Search", h(testSearch))
	t.Run("FullText", h(testFullText))
	t.Run("SearchNested", h(testSearchNested))
	t.Run("SearchReindex", h(testSearchReindex))
	t.Run("SearchKeptSet", h(testSearchKeptSet))
	t.Run("SearchAfterAFieldChangesShape", h(testSearchAfterAFieldChangesShape))
	t.Run("CompoundFixture", h(testCompoundFixture))
	t.Run("CompoundRoundTrip", h(testCompoundRoundTrip))
	t.Run("CompoundUnchangedSave", h(testCompoundUnchangedSave))
	t.Run("CompoundReturnsCopies", h(testCompoundReturnsCopies))
	t.Run("CompoundHandEdited", h(testCompoundHandEdited))
	t.Run("CompoundAfterBlueprintChange", h(testCompoundAfterBlueprintChange))
	t.Run("CompoundKeptSets", h(testCompoundKeptSets))
	t.Run("CompoundKeptSetsAsStored", h(testCompoundKeptSetsAsStored))
	t.Run("CompoundLimits", h(testCompoundLimits))
	t.Run("CompoundGlobals", h(testCompoundGlobals))
	t.Run("CompoundTerms", h(testCompoundTerms))
	t.Run("CompoundQueryMatrix", h(testCompoundQueryMatrix))
	t.Run("ConcurrentCreates", h(testConcurrentCreates))
	t.Run("ConcurrentSameSlug", h(testConcurrentSameSlug))
	t.Run("ConcurrentUpdates", h(testConcurrentUpdates))
	t.Run("EntryVersions", h(testEntryVersions))
	t.Run("GlobalVersions", h(testGlobalVersions))
	t.Run("TermVersions", h(testTermVersions))
	t.Run("Taxonomies", plain(testTaxonomies))
	t.Run("Terms", h(testTerms))
	t.Run("CountItems", h(testCountItems))
	t.Run("GlobalSets", h(testGlobalSets))
	t.Run("GlobalsMissingValues", h(testGlobalsMissingValues))
	t.Run("GlobalsRoundTrip", h(testGlobalsRoundTrip))
	t.Run("GlobalsReplace", h(testGlobalsReplace))
	t.Run("GlobalsUnchangedSave", h(testGlobalsUnchangedSave))
	t.Run("GlobalsInvalid", h(testGlobalsInvalid))
	t.Run("GlobalsReturnsCopies", h(testGlobalsReturnsCopies))
	t.Run("GlobalsConcurrentSaves", h(testGlobalsConcurrentSaves))
	t.Run("SiteEntries", h(testSiteEntries))
	t.Run("SiteCountItems", h(testSiteCountItems))
	t.Run("SiteQueryMatrix", h(testSiteQueryMatrix))
	t.Run("SiteGlobals", h(testSiteGlobals))
	runForms(t, newStore)
}

type suite struct {
	store storage.Store
	// ctx is the context every repository call uses.
	ctx   context.Context
	types *content.FieldTypes
}

// BlogBlueprint returns the blueprint the suite uses for its "blog"
// collection: one field of every built-in type.
func BlogBlueprint() *content.Blueprint {
	return &content.Blueprint{
		Handle: "blog",
		Title:  "Blog post",
		Fields: []content.Field{
			{Handle: "title", Type: "text", Display: "Title", Required: true, Config: map[string]any{"max_length": 200}},
			{Handle: "summary", Type: "textarea"},
			{Handle: "content", Type: "markdown"},
			{Handle: "featured", Type: "toggle"},
			{Handle: "category", Type: "select", Config: map[string]any{"options": []any{"news", "tips"}}},
			{Handle: "tags", Type: "select", Config: map[string]any{"options": []any{"go", "laravel", "cms"}, "multiple": true}},
			{Handle: "published_on", Type: "date"},
			{Handle: "event_at", Type: "date", Config: map[string]any{"time": true}},
			{Handle: "views", Type: "integer"},
			{Handle: "handle", Type: "slug"},
			{Handle: "related", Type: "entries", Config: map[string]any{"collection": "blog"}},
			{Handle: "images", Type: "assets"},
		},
	}
}

// PageBlueprint returns the blueprint the suite uses for its "pages"
// collection.
func PageBlueprint() *content.Blueprint {
	return &content.Blueprint{
		Handle: "page",
		Title:  "Page",
		Fields: []content.Field{
			{Handle: "title", Type: "text", Required: true},
			{Handle: "content", Type: "markdown"},
		},
	}
}

func (s *suite) setup(t *testing.T) {
	t.Helper()
	ctx := s.ctx
	for _, b := range []*content.Blueprint{BlogBlueprint(), PageBlueprint()} {
		if err := s.store.Blueprints().Save(ctx, b); err != nil {
			t.Fatalf("saving blueprint %q: %v", b.Handle, err)
		}
	}
	for _, c := range []*content.Collection{
		{Handle: "blog", Title: "Blog", Dated: true, Route: "/blog/{slug}"},
		{Handle: "pages", Title: "Pages", Blueprint: "page"},
	} {
		if err := s.store.Collections().Save(ctx, c); err != nil {
			t.Fatalf("saving collection %q: %v", c.Handle, err)
		}
	}
}

func (s *suite) entries() storage.EntryRepository { return s.store.Entries() }

// valid normalises data with the collection's blueprint.
func (s *suite) valid(t *testing.T, collection string, data map[string]any) map[string]any {
	t.Helper()
	bp := BlogBlueprint()
	if collection == "pages" {
		bp = PageBlueprint()
	}
	out, err := bp.Validate(s.types, data)
	if err != nil {
		t.Fatalf("fixture data does not validate: %v", err)
	}
	return out
}

// save saves a new entry with validated data and returns it.
func (s *suite) save(t *testing.T, collection, slug string, status content.Status, data map[string]any) *content.Entry {
	t.Helper()
	e := &content.Entry{Collection: collection, Slug: slug, Status: status, Data: s.valid(t, collection, data)}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatalf("saving %s/%s: %v", collection, slug, err)
	}
	return e
}

func (s *suite) find(t *testing.T, id string) *content.Entry {
	t.Helper()
	e, err := s.entries().Find(s.ctx, id)
	if err != nil {
		t.Fatalf("Find(%s): %v", id, err)
	}
	return e
}

func wantNotFound(t *testing.T, err error, what string) {
	t.Helper()
	if !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("%s: got error %v, want one matching storage.ErrNotFound", what, err)
	}
	var nf *storage.NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("%s: error %v is not a *storage.NotFoundError", what, err)
	}
}

// diffData describes the differences between two data maps, comparing
// times with time.Time.Equal and everything else with reflect.DeepEqual,
// including the Go types of values.
func diffData(want, got map[string]any) string {
	var diffs []string
	keys := map[string]bool{}
	for k := range want {
		keys[k] = true
	}
	for k := range got {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		w, wok := want[k]
		g, gok := got[k]
		switch {
		case !wok:
			diffs = append(diffs, fmt.Sprintf("%s: unexpected %T %#v", k, g, g))
		case !gok:
			diffs = append(diffs, fmt.Sprintf("%s: missing, want %T %#v", k, w, w))
		default:
			wt, wIsTime := w.(time.Time)
			gt, gIsTime := g.(time.Time)
			if wIsTime && gIsTime {
				if !wt.Equal(gt) {
					diffs = append(diffs, fmt.Sprintf("%s: got %v, want %v", k, gt, wt))
				}
			} else if !reflect.DeepEqual(w, g) {
				diffs = append(diffs, fmt.Sprintf("%s: got %T %#v, want %T %#v", k, g, g, w, w))
			}
		}
	}
	return strings.Join(diffs, "\n")
}

// --- configuration ---

func testBlueprints(t *testing.T, store storage.Store, ctx context.Context) {
	repo := store.Blueprints()
	_, err := repo.Find(ctx, "blog")
	wantNotFound(t, err, "Find before save")

	if err := repo.Save(ctx, BlogBlueprint()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, PageBlueprint()); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Find(ctx, "blog")
	if err != nil {
		t.Fatal(err)
	}
	want := BlogBlueprint()
	if got.Handle != want.Handle || got.Title != want.Title || len(got.Fields) != len(want.Fields) {
		t.Fatalf("Find returned %+v, want %+v", got, want)
	}
	for i := range want.Fields {
		g, w := got.Fields[i], want.Fields[i]
		if g.Handle != w.Handle || g.Type != w.Type || g.Display != w.Display || g.Required != w.Required || len(g.Config) != len(w.Config) {
			t.Errorf("field %d: got %+v, want %+v", i, g, w)
		}
	}
	// The stored blueprint still validates and normalises the same way.
	if _, err := got.Validate(content.NewFieldTypes(), map[string]any{"title": "x", "views": 3, "tags": []any{"go"}}); err != nil {
		t.Errorf("stored blueprint no longer validates: %v", err)
	}

	got.Title = "Changed"
	got.Fields[0].Handle = "changed"
	again, _ := repo.Find(ctx, "blog")
	if again.Title != "Blog post" || again.Fields[0].Handle != "title" {
		t.Errorf("changing a returned blueprint changed the store")
	}

	all, err := repo.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Handle != "blog" || all[1].Handle != "page" {
		t.Errorf("All returned %d blueprints, want blog and page in order", len(all))
	}

	// Replace.
	upd := PageBlueprint()
	upd.Title = "Updated"
	if err := repo.Save(ctx, upd); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.Find(ctx, "page"); got == nil || got.Title != "Updated" {
		t.Errorf("Save did not replace the blueprint")
	}

	// Invalid blueprints are rejected with a *content.ConfigError.
	for name, b := range map[string]*content.Blueprint{
		"bad handle":     {Handle: "Bad Handle"},
		"unknown type":   {Handle: "x", Fields: []content.Field{{Handle: "a", Type: "nope"}}},
		"duplicate":      {Handle: "x", Fields: []content.Field{{Handle: "a", Type: "text"}, {Handle: "a", Type: "text"}}},
		"reserved":       {Handle: "x", Fields: []content.Field{{Handle: "slug", Type: "text"}}},
		"select options": {Handle: "x", Fields: []content.Field{{Handle: "a", Type: "select"}}},
	} {
		var cerr *content.ConfigError
		if err := repo.Save(ctx, b); !errors.As(err, &cerr) {
			t.Errorf("%s: Save returned %v, want a *content.ConfigError", name, err)
		}
	}
	if _, err := repo.Find(ctx, "x"); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("an invalid blueprint was stored")
	}

	if err := repo.Delete(ctx, "page"); err != nil {
		t.Fatal(err)
	}
	_, err = repo.Find(ctx, "page")
	wantNotFound(t, err, "Find after Delete")
	wantNotFound(t, repo.Delete(ctx, "page"), "Delete twice")
}

func testCollections(t *testing.T, store storage.Store, ctx context.Context) {
	repo := store.Collections()
	_, err := repo.Find(ctx, "blog")
	wantNotFound(t, err, "Find before save")

	blog := &content.Collection{
		Handle: "blog", Title: "Blog", Route: "/blog/{slug}", Dated: true,
		Sort: []content.Order{{Field: "date", Dir: content.Desc}, {Field: "title"}},
	}
	if err := repo.Save(ctx, blog); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, &content.Collection{Handle: "pages", Blueprint: "page"}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Find(ctx, "blog")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, blog) {
		t.Errorf("Find returned %+v, want %+v", got, blog)
	}
	if got.BlueprintHandle() != "blog" {
		t.Errorf("BlueprintHandle() = %q, want the collection handle", got.BlueprintHandle())
	}
	got.Sort[0].Field = "changed"
	if again, _ := repo.Find(ctx, "blog"); again.Sort[0].Field != "date" {
		t.Errorf("changing a returned collection changed the store")
	}
	pages, _ := repo.Find(ctx, "pages")
	if pages == nil || pages.BlueprintHandle() != "page" {
		t.Errorf("pages collection: got %+v, want blueprint page", pages)
	}

	all, err := repo.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Handle != "blog" || all[1].Handle != "pages" {
		t.Errorf("All returned %v, want blog and pages in order", all)
	}

	for name, c := range map[string]*content.Collection{
		"bad handle":    {Handle: "Blog"},
		"bad blueprint": {Handle: "x", Blueprint: "Not Valid"},
		"bad sort dir":  {Handle: "x", Sort: []content.Order{{Field: "date", Dir: "down"}}},
		"bad route":     {Handle: "x", Route: "blog/{slug}"},
	} {
		var cerr *content.ConfigError
		if err := repo.Save(ctx, c); !errors.As(err, &cerr) {
			t.Errorf("%s: Save returned %v, want a *content.ConfigError", name, err)
		}
	}

	if err := repo.Delete(ctx, "pages"); err != nil {
		t.Fatal(err)
	}
	_, err = repo.Find(ctx, "pages")
	wantNotFound(t, err, "Find after Delete")
	wantNotFound(t, repo.Delete(ctx, "pages"), "Delete twice")
}

func testConfigDelete(t *testing.T, s *suite) {
	ctx := s.ctx
	e := s.save(t, "pages", "about", "", map[string]any{"title": "About"})
	err := s.store.Collections().Delete(ctx, "pages")
	if !errors.Is(err, storage.ErrCollectionNotEmpty) {
		t.Errorf("deleting a collection with entries: got %v, want ErrCollectionNotEmpty", err)
	}
	err = s.store.Blueprints().Delete(ctx, "page")
	if !errors.Is(err, storage.ErrBlueprintInUse) {
		t.Errorf("deleting a blueprint in use: got %v, want ErrBlueprintInUse", err)
	}
	if err := s.entries().Delete(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.store.Collections().Delete(ctx, "pages"); err != nil {
		t.Errorf("deleting an empty collection: %v", err)
	}
	if err := s.store.Blueprints().Delete(ctx, "page"); err != nil {
		t.Errorf("deleting an unused blueprint: %v", err)
	}
}

// --- entries: CRUD ---

func testCreate(t *testing.T, s *suite) {
	before := time.Now().UTC().Truncate(time.Second)
	e := s.save(t, "blog", "hello-world", "", map[string]any{"title": "Hello"})
	after := time.Now().UTC().Add(time.Second)
	if !content.ValidID(e.ID) {
		t.Fatalf("Save assigned ID %q, want a ULID", e.ID)
	}
	if e.Status != content.StatusPublished {
		t.Errorf("empty status saved as %q, want published", e.Status)
	}
	if e.CreatedAt.Before(before) || e.CreatedAt.After(after) {
		t.Errorf("CreatedAt %v not between %v and %v", e.CreatedAt, before, after)
	}
	if !e.UpdatedAt.Equal(e.CreatedAt) {
		t.Errorf("on create, UpdatedAt %v != CreatedAt %v", e.UpdatedAt, e.CreatedAt)
	}
	if e.CreatedAt.Location() != time.UTC || e.CreatedAt.Nanosecond() != 0 {
		t.Errorf("CreatedAt %v is not UTC truncated to the second", e.CreatedAt)
	}

	got := s.find(t, e.ID)
	if got.ID != e.ID || got.Collection != "blog" || got.Slug != "hello-world" || got.Status != content.StatusPublished {
		t.Errorf("Find returned %+v", got)
	}
	if !got.CreatedAt.Equal(e.CreatedAt) || !got.UpdatedAt.Equal(e.UpdatedAt) {
		t.Errorf("Find timestamps %v/%v, want %v/%v", got.CreatedAt, got.UpdatedAt, e.CreatedAt, e.UpdatedAt)
	}
	if !got.Date.IsZero() {
		t.Errorf("Date = %v, want zero", got.Date)
	}
	if d := diffData(map[string]any{"title": "Hello"}, got.Data); d != "" {
		t.Errorf("data differs:\n%s", d)
	}
	bySlug, err := s.entries().FindBySlug(s.ctx, "blog", "hello-world")
	if err != nil || bySlug.ID != e.ID {
		t.Errorf("FindBySlug = %v, %v; want entry %s", bySlug, err, e.ID)
	}
	draft := s.save(t, "blog", "a-draft", content.StatusDraft, map[string]any{"title": "Draft"})
	if got := s.find(t, draft.ID); got.Status != content.StatusDraft {
		t.Errorf("status = %q, want draft", got.Status)
	}
	if draft.ID <= e.ID {
		t.Errorf("IDs not increasing in creation order: %s then %s", e.ID, draft.ID)
	}
}

func testCreateWithID(t *testing.T, s *suite) {
	id := content.NewID()
	e := &content.Entry{ID: id, Collection: "pages", Slug: "imported", Data: map[string]any{"title": "Imported"}}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatal(err)
	}
	if e.ID != id {
		t.Errorf("Save changed the ID from %s to %s", id, e.ID)
	}
	if got := s.find(t, id); got.Slug != "imported" {
		t.Errorf("got slug %q", got.Slug)
	}
}

func testCreateKeepsCreatedAt(t *testing.T, s *suite) {
	created := time.Date(2020, 3, 4, 5, 6, 7, 0, time.FixedZone("x", 3600))
	e := &content.Entry{Collection: "pages", Slug: "old", CreatedAt: created, Data: map[string]any{"title": "Old"}}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatal(err)
	}
	got := s.find(t, e.ID)
	if !got.CreatedAt.Equal(created) {
		t.Errorf("CreatedAt = %v, want the caller's %v", got.CreatedAt, created)
	}
	if got.UpdatedAt.Before(time.Now().Add(-time.Minute)) {
		t.Errorf("UpdatedAt = %v, want now", got.UpdatedAt)
	}
}

func testUpdate(t *testing.T, s *suite) {
	ctx := s.ctx
	e := s.save(t, "blog", "post", content.StatusDraft, map[string]any{"title": "One", "views": 1})
	created, updated := e.CreatedAt, e.UpdatedAt

	upd := s.find(t, e.ID)
	upd.Data["title"] = "Two"
	upd.Data["views"] = int64(2)
	upd.Status = content.StatusPublished
	upd.CreatedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) // Ignored on update.
	if err := s.entries().Save(ctx, upd); err != nil {
		t.Fatal(err)
	}
	if upd.ID != e.ID {
		t.Fatalf("update changed ID")
	}
	got := s.find(t, e.ID)
	if got.Data["title"] != "Two" || got.Data["views"] != int64(2) || got.Status != content.StatusPublished {
		t.Errorf("update not stored: %+v", got)
	}
	if !got.CreatedAt.Equal(created) {
		t.Errorf("update changed CreatedAt from %v to %v", created, got.CreatedAt)
	}
	if got.UpdatedAt.Before(updated) {
		t.Errorf("UpdatedAt went backwards: %v -> %v", updated, got.UpdatedAt)
	}
	if !upd.CreatedAt.Equal(created) || !upd.UpdatedAt.Equal(got.UpdatedAt) {
		t.Errorf("Save did not write the stored timestamps back to the entry")
	}

	// Removing a field removes it.
	delete(got.Data, "views")
	if err := s.entries().Save(ctx, got); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.find(t, e.ID).Data["views"]; ok {
		t.Errorf("removed field is still stored")
	}
	if n, _ := s.entries().Count(ctx, content.NewQuery("blog")); n != 1 {
		t.Errorf("Count = %d after updates, want 1", n)
	}
}

func testUnchangedSave(t *testing.T, s *suite) {
	e := s.save(t, "blog", "same", "", map[string]any{"title": "Same", "tags": []any{"go"}, "published_on": "2024-01-02"})
	first := s.find(t, e.ID)
	time.Sleep(1100 * time.Millisecond) // Let the clock pass a second boundary.
	again := s.find(t, e.ID)
	if err := s.entries().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	got := s.find(t, e.ID)
	if !got.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("saving an unchanged entry changed UpdatedAt from %v to %v", first.UpdatedAt, got.UpdatedAt)
	}
	if !again.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("Save wrote UpdatedAt %v back, want the unchanged %v", again.UpdatedAt, first.UpdatedAt)
	}
	got.Data["title"] = "Changed"
	if err := s.entries().Save(s.ctx, got); err != nil {
		t.Fatal(err)
	}
	if !s.find(t, e.ID).UpdatedAt.After(first.UpdatedAt) {
		t.Errorf("saving a changed entry a second later did not advance UpdatedAt")
	}
}

func testReturnsCopies(t *testing.T, s *suite) {
	ctx := s.ctx
	e := s.save(t, "blog", "copy", "", map[string]any{"title": "Original", "tags": []any{"go", "cms"}})
	// The saved entry is not aliased.
	e.Data["title"] = "Mutated after save"
	got := s.find(t, e.ID)
	if got.Data["title"] != "Original" {
		t.Errorf("changing the saved entry's data changed the store")
	}
	got.Data["title"] = "Mutated"
	got.Data["tags"].([]string)[0] = "laravel"
	got.Slug = "mutated"
	again := s.find(t, e.ID)
	if again.Data["title"] != "Original" || again.Data["tags"].([]string)[0] != "go" || again.Slug != "copy" {
		t.Errorf("changing a returned entry changed the store: %+v", again)
	}
	list, err := s.entries().Query(ctx, content.NewQuery("blog"))
	if err != nil || len(list) != 1 {
		t.Fatalf("Query = %v, %v", list, err)
	}
	list[0].Data["title"] = "Mutated"
	if s.find(t, e.ID).Data["title"] != "Original" {
		t.Errorf("changing a queried entry changed the store")
	}
}

func testNotFound(t *testing.T, s *suite) {
	ctx := s.ctx
	_, err := s.entries().Find(ctx, content.NewID())
	wantNotFound(t, err, "Find unknown ID")
	_, err = s.entries().Find(ctx, "")
	wantNotFound(t, err, "Find empty ID")
	_, err = s.entries().FindBySlug(ctx, "blog", "nope")
	wantNotFound(t, err, "FindBySlug unknown slug")
	_, err = s.entries().FindBySlug(ctx, "nope", "nope")
	wantNotFound(t, err, "FindBySlug unknown collection")
	wantNotFound(t, s.entries().Delete(ctx, content.NewID()), "Delete unknown ID")
}

func testInvalidEntry(t *testing.T, s *suite) {
	for name, e := range map[string]*content.Entry{
		"bad slug":         {Collection: "blog", Slug: "Not A Slug"},
		"empty slug":       {Collection: "blog", Slug: ""},
		"bad status":       {Collection: "blog", Slug: "x", Status: "archived"},
		"bad id":           {ID: "not-a-ulid", Collection: "blog", Slug: "x"},
		"lowercase id":     {ID: strings.ToLower(content.NewID()), Collection: "blog", Slug: "x"},
		"reserved key":     {Collection: "blog", Slug: "x", Data: map[string]any{"status": "draft"}},
		"bad key":          {Collection: "blog", Slug: "x", Data: map[string]any{"Bad Key": 1}},
		"bad collection":   {Collection: "Blog!", Slug: "x"},
		"empty collection": {Collection: "", Slug: "x"},
	} {
		err := s.entries().Save(s.ctx, e)
		var verr *content.ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) == 0 {
			t.Errorf("%s: Save returned %v, want a *content.ValidationError", name, err)
		}
	}
	if n, _ := s.entries().Count(s.ctx, content.NewQuery("blog")); n != 0 {
		t.Errorf("invalid entries were stored")
	}
}

func testUnknownCollection(t *testing.T, s *suite) {
	err := s.entries().Save(s.ctx, &content.Entry{Collection: "nope", Slug: "x"})
	wantNotFound(t, err, "Save to unknown collection")
	var nf *storage.NotFoundError
	if errors.As(err, &nf) && (nf.Kind != "collection" || nf.Key != "nope") {
		t.Errorf("NotFoundError = %+v, want kind collection, key nope", nf)
	}
}

func testSlugUnique(t *testing.T, s *suite) {
	ctx := s.ctx
	first := s.save(t, "blog", "taken", "", map[string]any{"title": "First"})
	dup := &content.Entry{Collection: "blog", Slug: "taken", Data: map[string]any{"title": "Second"}}
	err := s.entries().Save(ctx, dup)
	if !errors.Is(err, storage.ErrSlugTaken) {
		t.Fatalf("duplicate slug: got %v, want ErrSlugTaken", err)
	}
	var st *storage.SlugTakenError
	if !errors.As(err, &st) || st.Collection != "blog" || st.Slug != "taken" || st.ID != first.ID {
		t.Errorf("SlugTakenError = %+v, want collection blog, slug taken, ID %s", st, first.ID)
	}
	// Renaming another entry onto the slug fails too.
	other := s.save(t, "blog", "other", "", map[string]any{"title": "Other"})
	other.Slug = "taken"
	if err := s.entries().Save(ctx, other); !errors.Is(err, storage.ErrSlugTaken) {
		t.Errorf("renaming onto a taken slug: got %v, want ErrSlugTaken", err)
	}
	if got := s.find(t, other.ID); got.Slug != "other" {
		t.Errorf("failed rename changed the slug to %q", got.Slug)
	}
	// The same slug in another collection is fine.
	s.save(t, "pages", "taken", "", map[string]any{"title": "Page"})
	if n, _ := s.entries().Count(ctx, content.NewQuery("blog")); n != 2 {
		t.Errorf("blog has %d entries, want 2", n)
	}
	got, err := s.entries().FindBySlug(ctx, "blog", "taken")
	if err != nil || got.ID != first.ID || got.Data["title"] != "First" {
		t.Errorf("the original entry changed: %+v, %v", got, err)
	}
}

func testSlugRename(t *testing.T, s *suite) {
	ctx := s.ctx
	e := s.save(t, "blog", "old-slug", "", map[string]any{"title": "Rename me", "content": "Body text"})
	e.Slug = "new-slug"
	if err := s.entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	_, err := s.entries().FindBySlug(ctx, "blog", "old-slug")
	wantNotFound(t, err, "FindBySlug old slug")
	got, err := s.entries().FindBySlug(ctx, "blog", "new-slug")
	if err != nil || got.ID != e.ID {
		t.Fatalf("FindBySlug new slug = %v, %v", got, err)
	}
	if d := diffData(map[string]any{"title": "Rename me", "content": "Body text"}, got.Data); d != "" {
		t.Errorf("data changed by rename:\n%s", d)
	}
	if n, _ := s.entries().Count(ctx, content.NewQuery("blog")); n != 1 {
		t.Errorf("Count = %d after rename, want 1", n)
	}
	// The old slug is free again.
	s.save(t, "blog", "old-slug", "", map[string]any{"title": "Reuse"})
}

func testDelete(t *testing.T, s *suite) {
	ctx := s.ctx
	a := s.save(t, "blog", "a", "", map[string]any{"title": "A"})
	b := s.save(t, "blog", "b", "", map[string]any{"title": "B"})
	if err := s.entries().Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.entries().Find(ctx, a.ID)
	wantNotFound(t, err, "Find after Delete")
	_, err = s.entries().FindBySlug(ctx, "blog", "a")
	wantNotFound(t, err, "FindBySlug after Delete")
	wantNotFound(t, s.entries().Delete(ctx, a.ID), "Delete twice")
	list, _ := s.entries().Query(ctx, content.NewQuery("blog"))
	if len(list) != 1 || list[0].ID != b.ID {
		t.Errorf("Query after Delete returned %d entries, want only b", len(list))
	}
	s.save(t, "blog", "a", "", map[string]any{"title": "A again"})
}

// --- round trips ---

func testRoundTrip(t *testing.T, s *suite) {
	related := []any{content.NewID(), content.NewID()}
	input := map[string]any{
		"title":        "Round trip: \"quotes\", colons, and unicode ✓",
		"summary":      "Line one\nLine two\n\nLine four",
		"content":      "# Heading\n\nSome *Markdown*.\n\n- a\n- b\n\n```go\nfmt.Println(\"---\")\n```",
		"featured":     true,
		"category":     "news",
		"tags":         []any{"laravel", "go"},
		"published_on": "2024-05-01",
		"event_at":     "2024-05-01T14:30:00+02:00",
		"views":        12345,
		"handle":       "round-trip",
		"related":      related,
		"images":       []any{"images/cover.jpg", "images/2024/inline.png"},
	}
	want := s.valid(t, "blog", input)
	// The normalised types every driver must preserve.
	for k, typ := range map[string]string{
		"title": "string", "summary": "string", "content": "string", "featured": "bool",
		"category": "string", "tags": "[]string", "published_on": "time.Time", "event_at": "time.Time",
		"views": "int64", "handle": "string", "related": "[]string", "images": "[]string",
	} {
		if got := fmt.Sprintf("%T", want[k]); got != typ {
			t.Fatalf("Validate normalised %s to %s, want %s", k, got, typ)
		}
	}
	if want["event_at"].(time.Time) != time.Date(2024, 5, 1, 12, 30, 0, 0, time.UTC) {
		t.Fatalf("event_at normalised to %v", want["event_at"])
	}
	e := &content.Entry{Collection: "blog", Slug: "round-trip", Data: want}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatal(err)
	}
	got := s.find(t, e.ID)
	if d := diffData(want, got.Data); d != "" {
		t.Errorf("data did not round-trip:\n%s", d)
	}
	// Strings that look like other types stay strings; extra fields outside
	// the blueprint survive.
	tricky := map[string]any{
		"title":   "true",
		"summary": "2024-05-01",
		"handle":  "123",
	}
	e2 := &content.Entry{Collection: "blog", Slug: "tricky", Data: s.valid(t, "blog", tricky)}
	e2.Data["extra"] = "not in the blueprint"
	e2.Data["extra_number"] = int64(7)
	e2.Data["extra_flag"] = false
	e2.Data["extra_list"] = []string{"x", "y"}
	if err := s.entries().Save(s.ctx, e2); err != nil {
		t.Fatal(err)
	}
	if d := diffData(e2.Data, s.find(t, e2.ID).Data); d != "" {
		t.Errorf("data did not round-trip:\n%s", d)
	}
}

func testRoundTripEmptyValues(t *testing.T, s *suite) {
	want := s.valid(t, "blog", map[string]any{
		"title":   "Empty values",
		"summary": "",
		"tags":    []any{},
		"images":  []any{},
		"views":   0,
	})
	e := &content.Entry{Collection: "blog", Slug: "empty", Data: want}
	if err := s.entries().Save(s.ctx, e); err != nil {
		t.Fatal(err)
	}
	if d := diffData(want, s.find(t, e.ID).Data); d != "" {
		t.Errorf("empty values did not round-trip:\n%s", d)
	}
	// Nil data is stored as no data.
	n := &content.Entry{Collection: "pages", Slug: "nil-data"}
	if err := s.entries().Save(s.ctx, n); err != nil {
		t.Fatal(err)
	}
	if got := s.find(t, n.ID); len(got.Data) != 0 {
		t.Errorf("nil data came back as %v", got.Data)
	}
}

func testEntryDates(t *testing.T, s *suite) {
	for _, tc := range []struct {
		slug string
		in   time.Time
		want time.Time
	}{
		{"date-only", time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)},
		{"date-time", time.Date(2024, 2, 29, 13, 45, 10, 0, time.UTC), time.Date(2024, 2, 29, 13, 45, 10, 0, time.UTC)},
		{"other-zone", time.Date(2024, 3, 1, 1, 0, 0, 0, time.FixedZone("CET", 3600)), time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)},
		{"sub-second", time.Date(2024, 3, 1, 1, 0, 0, 999, time.UTC), time.Date(2024, 3, 1, 1, 0, 0, 0, time.UTC)},
	} {
		e := &content.Entry{Collection: "blog", Slug: tc.slug, Date: tc.in, Data: map[string]any{"title": tc.slug}}
		if err := s.entries().Save(s.ctx, e); err != nil {
			t.Fatal(err)
		}
		got := s.find(t, e.ID)
		if !got.Date.Equal(tc.want) || got.Date.Location() != time.UTC {
			t.Errorf("%s: Date = %v, want %v in UTC", tc.slug, got.Date, tc.want)
		}
		if !e.Date.Equal(tc.want) {
			t.Errorf("%s: Save wrote Date %v back, want %v", tc.slug, e.Date, tc.want)
		}
	}
}

// --- queries ---

// fixture creates five blog entries and one page and returns the blog
// entries by slug. Creation order (and so ID order) is alpha, beta, gamma,
// delta, epsilon.
//
//	slug     status     date        title            views featured category tags
//	alpha    published  2024-01-10  "Alpha post"     10    true     news     go, cms
//	beta     published  2024-02-20  "Beta release"   25    false    tips     laravel
//	gamma    draft      2024-03-05  "Gamma notes"    5     -        news     (empty)
//	delta    published  -           "Delta"          25    true     -        go
//	epsilon  draft      2024-02-20  "epsilon lower"  -     false    tips     -
func (s *suite) fixture(t *testing.T) map[string]*content.Entry {
	t.Helper()
	day := func(m time.Month, d int) time.Time { return time.Date(2024, m, d, 0, 0, 0, 0, time.UTC) }
	rows := []struct {
		slug   string
		status content.Status
		date   time.Time
		data   map[string]any
	}{
		{"alpha", content.StatusPublished, day(1, 10), map[string]any{"title": "Alpha post", "views": 10, "featured": true, "category": "news", "tags": []any{"go", "cms"}}},
		{"beta", content.StatusPublished, day(2, 20), map[string]any{"title": "Beta release", "views": 25, "featured": false, "category": "tips", "tags": []any{"laravel"}}},
		{"gamma", content.StatusDraft, day(3, 5), map[string]any{"title": "Gamma notes", "views": 5, "category": "news", "tags": []any{}}},
		{"delta", content.StatusPublished, time.Time{}, map[string]any{"title": "Delta", "views": 25, "featured": true, "tags": []any{"go"}}},
		{"epsilon", content.StatusDraft, day(2, 20), map[string]any{"title": "epsilon lower", "featured": false, "category": "tips"}},
	}
	out := map[string]*content.Entry{}
	for _, r := range rows {
		e := &content.Entry{Collection: "blog", Slug: r.slug, Status: r.status, Date: r.date, Data: s.valid(t, "blog", r.data)}
		if err := s.entries().Save(s.ctx, e); err != nil {
			t.Fatal(err)
		}
		out[r.slug] = e
	}
	s.save(t, "pages", "alpha", "", map[string]any{"title": "Alpha post"})
	return out
}

func slugs(entries []*content.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Slug
	}
	return out
}

func (s *suite) query(t *testing.T, q content.EntryQuery) []string {
	t.Helper()
	list, err := s.entries().Query(s.ctx, q)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	for _, e := range list {
		if e.Collection != q.Collection {
			t.Errorf("Query on %q returned an entry from %q", q.Collection, e.Collection)
		}
	}
	return slugs(list)
}

func testQueryOperators(t *testing.T, s *suite) {
	fx := s.fixture(t)
	feb20 := time.Date(2024, 2, 20, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		field string
		op    content.Op
		value any
		want  string
	}{
		// eq over every kind.
		{"eq string", "title", content.Eq, "Delta", "delta"},
		{"eq string is exact", "title", content.Eq, "delta", ""},
		{"eq int", "views", content.Eq, 25, "beta delta"},
		{"eq int64", "views", content.Eq, int64(25), "beta delta"},
		{"eq float", "views", content.Eq, 25.0, "beta delta"},
		{"eq bool", "featured", content.Eq, true, "alpha delta"},
		{"eq false", "featured", content.Eq, false, "beta epsilon"},
		{"eq list", "tags", content.Eq, []string{"go", "cms"}, "alpha"},
		{"eq list order matters", "tags", content.Eq, []string{"cms", "go"}, ""},
		{"eq empty list", "tags", content.Eq, []string{}, "gamma"},
		{"eq type mismatch", "views", content.Eq, "25", ""},
		{"eq missing field", "nonexistent", content.Eq, "x", ""},
		// ne: missing fields and mismatched types match.
		{"ne string", "category", content.Ne, "news", "beta delta epsilon"},
		{"ne bool", "featured", content.Ne, true, "beta gamma epsilon"},
		{"ne type mismatch", "views", content.Ne, "25", "alpha beta gamma delta epsilon"},
		{"ne missing field", "nonexistent", content.Ne, "x", "alpha beta gamma delta epsilon"},
		// in.
		{"in strings", "category", content.In, []string{"news", "tips"}, "alpha beta gamma epsilon"},
		{"in any", "slug", content.In, []any{"alpha", "delta", "nope"}, "alpha delta"},
		{"in numbers", "views", content.In, []any{5, int64(10)}, "alpha gamma"},
		{"in list field overlaps", "tags", content.In, []string{"laravel", "cms"}, "alpha beta"},
		{"in empty", "category", content.In, []string{}, ""},
		// Ordered comparisons on numbers.
		{"lt int", "views", content.Lt, 25, "alpha gamma"},
		{"lte int", "views", content.Lte, 25, "alpha beta gamma delta"},
		{"gt int", "views", content.Gt, 10, "beta delta"},
		{"gte int", "views", content.Gte, 10, "alpha beta delta"},
		{"gt float", "views", content.Gt, 24.5, "beta delta"},
		{"lt float", "views", content.Lt, 5.5, "gamma"},
		// Ordered comparisons on strings: byte-wise, so upper case sorts first.
		{"lt string", "title", content.Lt, "B", "alpha"},
		{"gt string", "title", content.Gt, "D", "delta gamma epsilon"},
		{"gte string", "title", content.Gte, "Delta", "delta gamma epsilon"},
		{"lte string", "title", content.Lte, "Beta release", "alpha beta"},
		// Ordered comparisons on dates, with string and time values.
		{"lt date string", "date", content.Lt, "2024-02-20", "alpha"},
		{"lte date string", "date", content.Lte, "2024-02-20", "alpha beta epsilon"},
		{"gt date time", "date", content.Gt, feb20, "gamma"},
		{"gte date time", "date", content.Gte, feb20, "beta gamma epsilon"},
		{"gte date rfc3339", "date", content.Gte, "2024-02-20T00:00:01Z", "gamma"},
		{"eq date", "date", content.Eq, "2024-02-20", "beta epsilon"},
		{"ne date", "date", content.Ne, feb20, "alpha gamma delta"},
		// Lists are not ordered.
		{"gt list", "tags", content.Gt, "a", ""},
		// Mismatched kinds are not ordered.
		{"lt number vs string", "views", content.Lt, "30", ""},
		// contains.
		{"contains substring", "title", content.Contains, "Alpha", "alpha"},
		{"contains is case-sensitive", "title", content.Contains, "alpha", ""},
		{"contains suffix", "title", content.Contains, "lower", "epsilon"},
		{"contains list item", "tags", content.Contains, "go", "alpha delta"},
		{"contains not a list item", "tags", content.Contains, "rust", ""},
		{"contains on number", "views", content.Contains, 2, ""},
		// Attributes.
		{"id eq", "id", content.Eq, fx["alpha"].ID, "alpha"},
		{"id in", "id", content.In, []string{fx["beta"].ID, fx["gamma"].ID}, "beta gamma"},
		{"slug gt", "slug", content.Gt, "delta", "epsilon gamma"},
		{"status eq", "status", content.Eq, "draft", "gamma epsilon"},
		{"status ne", "status", content.Ne, "draft", "alpha beta delta"},
		{"created_at lte", "created_at", content.Lte, time.Now().Add(time.Hour), "alpha beta gamma delta epsilon"},
		{"updated_at gt", "updated_at", content.Gt, time.Now().Add(time.Hour), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := content.NewQuery("blog").Where(tc.field, tc.op, tc.value)
			got := s.query(t, q)
			sort.Strings(got)
			want := strings.Fields(tc.want)
			sort.Strings(want)
			if strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("%s %s %v: got [%s], want [%s]", tc.field, tc.op, tc.value, strings.Join(got, " "), strings.Join(want, " "))
			}
			n, err := s.entries().Count(s.ctx, q)
			if err != nil || n != len(want) {
				t.Errorf("Count = %d, %v; want %d", n, err, len(want))
			}
		})
	}

	t.Run("conditions combine with and", func(t *testing.T) {
		q := content.NewQuery("blog").Where("views", content.Gte, 10).Where("featured", content.Eq, true)
		got := s.query(t, q.OrderBy("slug", content.Asc))
		if strings.Join(got, " ") != "alpha delta" {
			t.Errorf("got %v, want alpha delta", got)
		}
	})
}

func testQueryStatus(t *testing.T, s *suite) {
	s.fixture(t)
	for _, tc := range []struct {
		status content.Status
		want   string
	}{
		{"", "alpha beta gamma delta epsilon"},
		{content.StatusPublished, "alpha beta delta"},
		{content.StatusDraft, "gamma epsilon"},
	} {
		q := content.NewQuery("blog").WithStatus(tc.status)
		if got := strings.Join(s.query(t, q), " "); got != tc.want {
			t.Errorf("status %q: got %s, want %s", tc.status, got, tc.want)
		}
	}
	q := content.NewQuery("blog").WithStatus(content.StatusPublished).Where("views", content.Eq, 25)
	if got := strings.Join(s.query(t, q), " "); got != "beta delta" {
		t.Errorf("status with condition: got %s", got)
	}
	if n, _ := s.entries().Count(s.ctx, content.NewQuery("blog").WithStatus(content.StatusDraft)); n != 2 {
		t.Errorf("Count drafts = %d, want 2", n)
	}
}

func testQueryOrder(t *testing.T, s *suite) {
	s.fixture(t)
	for _, tc := range []struct {
		name   string
		orders []content.Order
		want   string
	}{
		{"default is creation order", nil, "alpha beta gamma delta epsilon"},
		{"id", []content.Order{{Field: "id", Dir: content.Desc}}, "epsilon delta gamma beta alpha"},
		{"slug asc", []content.Order{{Field: "slug"}}, "alpha beta delta epsilon gamma"},
		{"slug desc", []content.Order{{Field: "slug", Dir: content.Desc}}, "gamma epsilon delta beta alpha"},
		{"title is byte-wise", []content.Order{{Field: "title", Dir: content.Asc}}, "alpha beta delta gamma epsilon"},
		{"date asc, missing last, ties by id", []content.Order{{Field: "date", Dir: content.Asc}}, "alpha beta epsilon gamma delta"},
		{"date desc, missing still last", []content.Order{{Field: "date", Dir: content.Desc}}, "gamma beta epsilon alpha delta"},
		{"views desc then title", []content.Order{{Field: "views", Dir: content.Desc}, {Field: "title"}}, "beta delta alpha gamma epsilon"},
		{"views desc then title desc", []content.Order{{Field: "views", Dir: content.Desc}, {Field: "title", Dir: content.Desc}}, "delta beta alpha gamma epsilon"},
		{"status then date desc", []content.Order{{Field: "status"}, {Field: "date", Dir: content.Desc}}, "gamma epsilon beta alpha delta"},
		{"bool asc", []content.Order{{Field: "featured"}}, "beta epsilon alpha delta gamma"},
		{"category then views", []content.Order{{Field: "category"}, {Field: "views"}}, "gamma alpha beta epsilon delta"},
		{"missing field only", []content.Order{{Field: "nonexistent"}}, "alpha beta gamma delta epsilon"},
	} {
		q := content.NewQuery("blog")
		q.Orders = tc.orders
		if got := strings.Join(s.query(t, q), " "); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
	// Collection.Query applies the collection's default order.
	c := &content.Collection{Handle: "blog", Sort: []content.Order{{Field: "date", Dir: content.Desc}}}
	if got := strings.Join(s.query(t, c.Query()), " "); got != "gamma beta epsilon alpha delta" {
		t.Errorf("Collection.Query: got %s", got)
	}
}

func testQueryPagination(t *testing.T, s *suite) {
	s.fixture(t)
	base := content.NewQuery("blog").OrderBy("slug", content.Asc) // alpha beta delta epsilon gamma
	for _, tc := range []struct {
		limit, offset int
		want          string
	}{
		{0, 0, "alpha beta delta epsilon gamma"},
		{2, 0, "alpha beta"},
		{2, 1, "beta delta"},
		{2, 4, "gamma"},
		{0, 3, "epsilon gamma"},
		{10, 0, "alpha beta delta epsilon gamma"},
		{1, 5, ""},
		{3, 100, ""},
	} {
		q := base.WithLimit(tc.limit).WithOffset(tc.offset)
		if got := strings.Join(s.query(t, q), " "); got != tc.want {
			t.Errorf("limit %d offset %d: got %q, want %q", tc.limit, tc.offset, got, tc.want)
		}
		n, err := s.entries().Count(s.ctx, q)
		if err != nil || n != 5 {
			t.Errorf("Count with limit %d offset %d = %d, %v; want 5 (Count ignores limit and offset)", tc.limit, tc.offset, n, err)
		}
	}
	// Pages cover every entry exactly once.
	var all []string
	for off := 0; off < 5; off += 2 {
		all = append(all, s.query(t, base.WithLimit(2).WithOffset(off))...)
	}
	if strings.Join(all, " ") != "alpha beta delta epsilon gamma" {
		t.Errorf("pages joined: %v", all)
	}
	filtered := content.NewQuery("blog").Where("views", content.Gte, 10).WithLimit(1)
	if n, _ := s.entries().Count(s.ctx, filtered); n != 3 {
		t.Errorf("Count with condition and limit = %d, want 3", n)
	}
}

func testQueryCollectionScope(t *testing.T, s *suite) {
	s.fixture(t)
	got := s.query(t, content.NewQuery("pages"))
	if strings.Join(got, " ") != "alpha" {
		t.Errorf("pages: got %v, want [alpha]", got)
	}
	if n, _ := s.entries().Count(s.ctx, content.NewQuery("pages")); n != 1 {
		t.Errorf("Count pages = %d, want 1", n)
	}
	got = s.query(t, content.NewQuery("blog").Where("title", content.Eq, "Alpha post"))
	if strings.Join(got, " ") != "alpha" {
		t.Errorf("blog title query: got %v", got)
	}
}

func testQueryInvalid(t *testing.T, s *suite) {
	ctx := s.ctx
	s.fixture(t)
	for name, q := range map[string]content.EntryQuery{
		"no collection":   content.NewQuery(""),
		"bad op":          content.NewQuery("blog").Where("title", "like", "x"),
		"bad field":       content.NewQuery("blog").Where("Not A Field", content.Eq, "x"),
		"nil value":       content.NewQuery("blog").Where("title", content.Eq, nil),
		"in non-list":     content.NewQuery("blog").Where("title", content.In, "x"),
		"lt bool":         content.NewQuery("blog").Where("featured", content.Lt, true),
		"bad dir":         content.NewQuery("blog").OrderBy("title", "sideways"),
		"bad order field": content.NewQuery("blog").OrderBy("", content.Asc),
		"bad status":      content.NewQuery("blog").WithStatus("archived"),
		"negative limit":  content.NewQuery("blog").WithLimit(-1),
		"negative offset": content.NewQuery("blog").WithOffset(-1),
	} {
		var qerr *content.QueryError
		if _, err := s.entries().Query(ctx, q); !errors.As(err, &qerr) {
			t.Errorf("%s: Query returned %v, want a *content.QueryError", name, err)
		}
		if _, err := s.entries().Count(ctx, q); !errors.As(err, &qerr) {
			t.Errorf("%s: Count returned %v, want a *content.QueryError", name, err)
		}
	}
	_, err := s.entries().Query(ctx, content.NewQuery("nope"))
	wantNotFound(t, err, "Query unknown collection")
	_, err = s.entries().Count(ctx, content.NewQuery("nope"))
	wantNotFound(t, err, "Count unknown collection")
}

// --- concurrency ---

func testConcurrentCreates(t *testing.T, s *suite) {
	ctx := s.ctx
	const workers, each = 8, 10
	var wg sync.WaitGroup
	errs := make(chan error, workers*each*4)
	for w := range workers {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := range each {
				e := &content.Entry{Collection: "pages", Slug: fmt.Sprintf("w%d-e%d", w, i), Data: map[string]any{"title": fmt.Sprintf("Worker %d entry %d", w, i)}}
				if err := s.entries().Save(ctx, e); err != nil {
					errs <- err
					continue
				}
				got, err := s.entries().Find(ctx, e.ID)
				if err != nil {
					errs <- err
					continue
				}
				if got.Slug != e.Slug {
					errs <- fmt.Errorf("Find(%s) returned slug %q, want %q", e.ID, got.Slug, e.Slug)
				}
			}
		}()
		go func() {
			defer wg.Done()
			for range each {
				if _, err := s.entries().Query(ctx, content.NewQuery("pages").OrderBy("title", content.Asc).WithLimit(5)); err != nil {
					errs <- err
				}
				if _, err := s.entries().Count(ctx, content.NewQuery("pages")); err != nil {
					errs <- err
				}
				if _, err := s.store.Collections().All(ctx); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	n, err := s.entries().Count(ctx, content.NewQuery("pages"))
	if err != nil || n != workers*each {
		t.Errorf("Count = %d, %v; want %d", n, err, workers*each)
	}
	list, _ := s.entries().Query(ctx, content.NewQuery("pages"))
	seen := map[string]bool{}
	for _, e := range list {
		if seen[e.ID] {
			t.Errorf("duplicate ID %s", e.ID)
		}
		seen[e.ID] = true
	}
}

func testConcurrentSameSlug(t *testing.T, s *suite) {
	ctx := s.ctx
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	var ok, taken int
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := &content.Entry{Collection: "pages", Slug: "contested", Data: map[string]any{"title": fmt.Sprint(w)}}
			err := s.entries().Save(ctx, e)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, storage.ErrSlugTaken):
				taken++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || taken != workers-1 {
		t.Errorf("%d saves succeeded and %d got ErrSlugTaken; want 1 and %d", ok, taken, workers-1)
	}
	if n, _ := s.entries().Count(ctx, content.NewQuery("pages")); n != 1 {
		t.Errorf("Count = %d, want 1", n)
	}
}

func testConcurrentUpdates(t *testing.T, s *suite) {
	ctx := s.ctx
	e := s.save(t, "pages", "shared", "", map[string]any{"title": "Start"})
	const workers, each = 6, 10
	var wg sync.WaitGroup
	titles := map[string]bool{"Start": true}
	for w := range workers {
		for i := range each {
			titles[fmt.Sprintf("w%d-%d", w, i)] = true
		}
	}
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				got, err := s.entries().Find(ctx, e.ID)
				if err != nil {
					t.Error(err)
					return
				}
				if !titles[got.Data["title"].(string)] {
					t.Errorf("read a title no one wrote: %q", got.Data["title"])
				}
				got.Data["title"] = fmt.Sprintf("w%d-%d", w, i)
				if err := s.entries().Save(ctx, got); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	final := s.find(t, e.ID)
	if !titles[final.Data["title"].(string)] || final.Slug != "shared" {
		t.Errorf("final entry %+v", final)
	}
	if n, _ := s.entries().Count(ctx, content.NewQuery("pages")); n != 1 {
		t.Errorf("Count = %d, want 1", n)
	}
}
