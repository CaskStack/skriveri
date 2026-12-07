package storagetest

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The contract for global sets: definitions through GlobalSets, values
// through Globals.

// SiteBlueprint returns the blueprint the suite uses for its "site" global
// set: one field of every built-in type.
func SiteBlueprint() *content.Blueprint {
	return &content.Blueprint{
		Handle: "site",
		Title:  "Site settings",
		Fields: []content.Field{
			{Handle: "site_name", Type: "text", Display: "Site name", Required: true, Config: map[string]any{"max_length": 80}},
			{Handle: "tagline", Type: "textarea"},
			{Handle: "footer", Type: "markdown"},
			{Handle: "maintenance", Type: "toggle"},
			{Handle: "theme", Type: "select", Config: map[string]any{"options": []any{"light", "dark"}}},
			{Handle: "socials", Type: "select", Config: map[string]any{"options": []any{"github", "mastodon", "bluesky"}, "multiple": true}},
			{Handle: "launched_on", Type: "date"},
			{Handle: "opens_at", Type: "date", Config: map[string]any{"time": true}},
			{Handle: "posts_per_page", Type: "integer"},
			{Handle: "home_slug", Type: "slug"},
			{Handle: "featured", Type: "entries", Config: map[string]any{"collection": "blog"}},
			{Handle: "logo", Type: "assets"},
		},
	}
}

// setupGlobals defines the "site" set, with its blueprint, and a "footer"
// set that uses the page blueprint.
func (s *suite) setupGlobals(t *testing.T) {
	t.Helper()
	if err := s.store.Blueprints().Save(s.ctx, SiteBlueprint()); err != nil {
		t.Fatalf("saving blueprint site: %v", err)
	}
	for _, g := range []*content.GlobalSet{
		{Handle: "site", Title: "Site settings"},
		{Handle: "footer", Title: "Footer", Blueprint: "page"},
	} {
		if err := s.store.GlobalSets().Save(s.ctx, g); err != nil {
			t.Fatalf("saving global set %q: %v", g.Handle, err)
		}
	}
}

// siteValues normalises data with the site blueprint.
func (s *suite) siteValues(t *testing.T, data map[string]any) map[string]any {
	t.Helper()
	out, err := SiteBlueprint().Validate(s.types, data)
	if err != nil {
		t.Fatalf("fixture values do not validate: %v", err)
	}
	return out
}

func (s *suite) findGlobals(t *testing.T, handle string) *content.GlobalValues {
	t.Helper()
	g, err := s.store.Globals().Find(s.ctx, handle)
	if err != nil {
		t.Fatalf("Globals().Find(%s): %v", handle, err)
	}
	return g
}

func (s *suite) saveGlobals(t *testing.T, handle string, data map[string]any) *content.GlobalValues {
	t.Helper()
	g := &content.GlobalValues{Handle: handle, Data: data}
	if err := s.store.Globals().Save(s.ctx, g); err != nil {
		t.Fatalf("Globals().Save(%s): %v", handle, err)
	}
	return g
}

func testGlobalSets(t *testing.T, s *suite) {
	repo := s.store.GlobalSets()
	_, err := repo.Find(s.ctx, "site")
	wantNotFound(t, err, "Find before save")
	var nf *storage.NotFoundError
	if errors.As(err, &nf) && nf.Kind != content.KindGlobalSet {
		t.Errorf("NotFoundError.Kind = %q, want %q", nf.Kind, content.KindGlobalSet)
	}
	s.setupGlobals(t)
	g, err := repo.Find(s.ctx, "footer")
	if err != nil {
		t.Fatal(err)
	}
	if g.Handle != "footer" || g.Title != "Footer" || g.Blueprint != "page" || g.BlueprintHandle() != "page" {
		t.Errorf("Find = %+v", g)
	}
	all, err := repo.All(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Handle != "footer" || all[1].Handle != "site" {
		t.Errorf("All = %+v, want footer then site", all)
	}
	// Replacing a definition.
	if err := repo.Save(s.ctx, &content.GlobalSet{Handle: "site", Title: "Settings"}); err != nil {
		t.Fatal(err)
	}
	if g, _ := repo.Find(s.ctx, "site"); g == nil || g.Title != "Settings" || g.BlueprintHandle() != "site" {
		t.Errorf("after replacing, Find = %+v", g)
	}
	// Copies.
	g.Title = "Mutated"
	if again, _ := repo.Find(s.ctx, "footer"); again.Title != "Footer" {
		t.Errorf("changing a returned set changed the store")
	}
	var cerr *content.ConfigError
	if err := repo.Save(s.ctx, &content.GlobalSet{Handle: "Not Valid"}); !errors.As(err, &cerr) {
		t.Errorf("saving an invalid handle: got %v, want a *content.ConfigError", err)
	}
}

func testGlobalsMissingValues(t *testing.T, s *suite) {
	s.setupGlobals(t)
	g := s.findGlobals(t, "site")
	if g.Handle != "site" || g.Data == nil || len(g.Data) != 0 || !g.UpdatedAt.IsZero() {
		t.Errorf("a set without values reads as %+v, want empty data and a zero UpdatedAt", g)
	}
	_, err := s.store.Globals().Find(s.ctx, "nope")
	wantNotFound(t, err, "Find of a set that is not defined")
	all, err := s.store.Globals().All(s.ctx)
	if err != nil || len(all) != 0 {
		t.Errorf("All = %v, %v; want none", all, err)
	}
	// Saving empty values for a set without any stores nothing.
	empty := s.saveGlobals(t, "site", map[string]any{})
	if !empty.UpdatedAt.IsZero() {
		t.Errorf("saving empty values over none set UpdatedAt %v", empty.UpdatedAt)
	}
	if all, _ := s.store.Globals().All(s.ctx); len(all) != 0 {
		t.Errorf("All after saving empty values = %v; want none", all)
	}
}

func testGlobalsRoundTrip(t *testing.T, s *suite) {
	s.setupGlobals(t)
	id := content.NewID()
	data := s.siteValues(t, map[string]any{
		"site_name":      "Skriveri",
		"tagline":        "Content in Git\nand in a database",
		"footer":         "Made with **Skriveri**.\n\n- [GitHub](https://github.com)\n- Line with trailing text\n",
		"maintenance":    false,
		"theme":          "dark",
		"socials":        []any{"github", "bluesky"},
		"launched_on":    "2024-05-01",
		"opens_at":       "2024-05-01T09:30:00+02:00",
		"posts_per_page": int64(9007199254740993),
		"home_slug":      "welcome",
		"featured":       []any{id},
		"logo":           []any{"images/logo.png"},
	})
	// A key the blueprint does not define is kept as stored.
	data["legacy_note"] = "kept"
	before := time.Now().UTC().Truncate(time.Second)
	saved := s.saveGlobals(t, "site", data)
	if saved.UpdatedAt.IsZero() || saved.UpdatedAt.Location() != time.UTC || saved.UpdatedAt.Nanosecond() != 0 {
		t.Errorf("Save set UpdatedAt %v, want a time in UTC truncated to the second", saved.UpdatedAt)
	}
	if saved.UpdatedAt.Before(before.Add(-time.Hour)) {
		t.Errorf("UpdatedAt %v is not about now", saved.UpdatedAt)
	}
	got := s.findGlobals(t, "site")
	if d := diffData(data, got.Data); d != "" {
		t.Errorf("values after a round trip differ:\n%s", d)
	}
	if !got.UpdatedAt.Equal(saved.UpdatedAt) {
		t.Errorf("Find UpdatedAt = %v, want %v", got.UpdatedAt, saved.UpdatedAt)
	}
	// Each set keeps its own values.
	s.saveGlobals(t, "footer", map[string]any{"title": "Footer", "content": "Body"})
	if d := diffData(data, s.findGlobals(t, "site").Data); d != "" {
		t.Errorf("saving another set changed site:\n%s", d)
	}
	all, err := s.store.Globals().All(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Handle != "footer" || all[1].Handle != "site" {
		t.Fatalf("All = %+v, want footer then site", all)
	}
	if d := diffData(data, all[1].Data); d != "" {
		t.Errorf("All's site values differ:\n%s", d)
	}
}

func testGlobalsReplace(t *testing.T, s *suite) {
	s.setupGlobals(t)
	s.saveGlobals(t, "site", s.siteValues(t, map[string]any{"site_name": "One", "tagline": "Two"}))
	s.saveGlobals(t, "site", s.siteValues(t, map[string]any{"site_name": "Three"}))
	got := s.findGlobals(t, "site")
	if d := diffData(map[string]any{"site_name": "Three"}, got.Data); d != "" {
		t.Errorf("Save replaces the values; got:\n%s", d)
	}
	// Removing every value leaves the set empty.
	s.saveGlobals(t, "site", map[string]any{})
	if got := s.findGlobals(t, "site"); len(got.Data) != 0 {
		t.Errorf("after saving empty values, Find = %+v", got)
	}
}

func testGlobalsUnchangedSave(t *testing.T, s *suite) {
	s.setupGlobals(t)
	first := s.saveGlobals(t, "site", s.siteValues(t, map[string]any{"site_name": "Same", "socials": []any{"github"}, "launched_on": "2024-01-02"}))
	time.Sleep(1100 * time.Millisecond) // Let the clock pass a second boundary.
	again := s.findGlobals(t, "site")
	if err := s.store.Globals().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	if !again.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("Save wrote UpdatedAt %v back, want the unchanged %v", again.UpdatedAt, first.UpdatedAt)
	}
	if got := s.findGlobals(t, "site"); !got.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("saving unchanged values changed UpdatedAt from %v to %v", first.UpdatedAt, got.UpdatedAt)
	}
	again.Data["site_name"] = "Changed"
	if err := s.store.Globals().Save(s.ctx, again); err != nil {
		t.Fatal(err)
	}
	if !s.findGlobals(t, "site").UpdatedAt.After(first.UpdatedAt) {
		t.Errorf("saving changed values a second later did not advance UpdatedAt")
	}
}

func testGlobalsInvalid(t *testing.T, s *suite) {
	s.setupGlobals(t)
	err := s.store.Globals().Save(s.ctx, &content.GlobalValues{Handle: "nope", Data: map[string]any{"a": "b"}})
	wantNotFound(t, err, "saving the values of a set that is not defined")
	var verr *content.ValidationError
	err = s.store.Globals().Save(s.ctx, &content.GlobalValues{Handle: "site", Data: map[string]any{"Bad Key": "x", "slug": "y"}})
	if !errors.As(err, &verr) || len(verr.Errors) != 2 || verr.Global != "site" {
		t.Errorf("saving invalid keys: got %v, want a *content.ValidationError naming the set with 2 problems", err)
	}
	if got := s.findGlobals(t, "site"); len(got.Data) != 0 {
		t.Errorf("a refused save stored %+v", got.Data)
	}
}

func testGlobalsReturnsCopies(t *testing.T, s *suite) {
	s.setupGlobals(t)
	saved := s.saveGlobals(t, "site", s.siteValues(t, map[string]any{"site_name": "Original", "socials": []any{"github", "mastodon"}}))
	saved.Data["site_name"] = "Mutated after save"
	got := s.findGlobals(t, "site")
	if got.Data["site_name"] != "Original" {
		t.Errorf("changing the saved values changed the store")
	}
	got.Data["site_name"] = "Mutated"
	got.Data["socials"].([]string)[0] = "bluesky"
	again := s.findGlobals(t, "site")
	if again.Data["site_name"] != "Original" || again.Data["socials"].([]string)[0] != "github" {
		t.Errorf("changing returned values changed the store: %+v", again.Data)
	}
}

func testGlobalsConcurrentSaves(t *testing.T, s *suite) {
	s.setupGlobals(t)
	const workers, each = 6, 8
	written := map[string]bool{}
	for w := range workers {
		for i := range each {
			written[fmt.Sprintf("w%d-%d", w, i)] = true
		}
	}
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				g := &content.GlobalValues{Handle: "site", Data: map[string]any{"site_name": fmt.Sprintf("w%d-%d", w, i), "posts_per_page": int64(i)}}
				if err := s.store.Globals().Save(s.ctx, g); err != nil {
					t.Error(err)
					return
				}
				got, err := s.store.Globals().Find(s.ctx, "site")
				if err != nil {
					t.Error(err)
					return
				}
				if name, _ := got.Data["site_name"].(string); !written[name] {
					t.Errorf("read a site name no one wrote: %q", got.Data["site_name"])
				}
			}
		}()
	}
	wg.Wait()
	final := s.findGlobals(t, "site")
	if name, _ := final.Data["site_name"].(string); !written[name] || len(final.Data) != 2 {
		t.Errorf("final values %+v", final.Data)
	}
	if all, _ := s.store.Globals().All(s.ctx); len(all) != 1 {
		t.Errorf("All = %d sets, want 1", len(all))
	}
}
