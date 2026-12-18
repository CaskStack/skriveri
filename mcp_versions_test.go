package skriveri_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// staleVersion calls a write tool with a version read before someone else
// changed the content: it must fail with version_conflict, naming both
// versions, and change nothing.
func staleVersion(t *testing.T, s *site, tool string, args map[string]any) {
	t.Helper()
	out, isErr := mcpCall(t, s, tool, args)
	if !isErr || out["code"] != "version_conflict" || out["expected_version"] != args["if_version"] || out["current_version"] == nil {
		t.Fatalf("%s with a stale if_version = %v", tool, out)
	}
	if msg, _ := out["message"].(string); !strings.Contains(msg, "Reload") {
		t.Errorf("%s's conflict does not say what to do: %q", tool, msg)
	}
}

// fresh calls a write tool that must succeed.
func fresh(t *testing.T, s *site, tool string, args map[string]any) map[string]any {
	t.Helper()
	out, isErr := mcpCall(t, s, tool, args)
	if isErr {
		t.Fatalf("%s with the current if_version = %v", tool, out)
	}
	return out
}

func TestEntryAndRevisionWriteToolsTakeAVersion(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionMCPSite(t, "", false, driver...)
		out := fresh(t, s, "create_entry", map[string]any{"collection": "blog", "slug": "hello", "data": map[string]any{"title": "First"}})
		entry := out["entry"].(map[string]any)
		id, first := entry["id"].(string), entry["version"].(string)
		out = fresh(t, s, "update_entry", map[string]any{"if_version": first, "id": id, "data": map[string]any{"title": "Second"}})
		second := out["entry"].(map[string]any)["version"].(string)
		revs := fresh(t, s, "list_revisions", map[string]any{"collection": "blog", "entry": id})["revisions"].([]any)
		oldest := revs[len(revs)-1].(map[string]any)["id"]

		staleVersion(t, s, "restore_revision", map[string]any{"id": oldest, "if_version": first})
		staleVersion(t, s, "delete_entry", map[string]any{"id": id, "if_version": first})
		if got := fresh(t, s, "get_entry", map[string]any{"id": id})["entry"].(map[string]any); got["version"] != second {
			t.Fatalf("a refused write changed the entry: %v", got)
		}
		out = fresh(t, s, "restore_revision", map[string]any{"id": oldest, "if_version": second})
		restored := out["entry"].(map[string]any)["version"].(string)
		fresh(t, s, "delete_entry", map[string]any{"id": id, "if_version": restored})
	})
}

func TestTermWriteToolsTakeAVersion(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := mcpTaxonomySite(t, "", driver...)
		s.tagged(t, "blog", "first", "", time.Time{}, "golang", "cms")
		version := func(slug string) string {
			t.Helper()
			for _, term := range fresh(t, s, "list_terms", map[string]any{"taxonomy": "tags"})["terms"].([]any) {
				if term := term.(map[string]any); term["slug"] == slug {
					v, _ := term["version"].(string)
					if v == "" {
						t.Fatalf("list_terms gives %q no version: %v", slug, term)
					}
					return v
				}
			}
			t.Fatalf("list_terms has no %q", slug)
			return ""
		}

		// A term without stored data has a version too.
		unstored := version("golang")
		out := fresh(t, s, "save_term", map[string]any{"taxonomy": "tags", "slug": "golang", "title": "Go", "if_version": unstored})
		saved := out["term"].(map[string]any)["version"]
		if saved != version("golang") {
			t.Fatalf("save_term's version %v is not list_terms' %v", saved, version("golang"))
		}
		staleVersion(t, s, "save_term", map[string]any{"taxonomy": "tags", "slug": "golang", "title": "Golang", "if_version": unstored})
		staleVersion(t, s, "rename_term", map[string]any{"taxonomy": "tags", "from": "golang", "to": "go", "if_version": unstored})
		staleVersion(t, s, "delete_term", map[string]any{"taxonomy": "tags", "slug": "golang", "if_version": unstored})
		if term, err := s.cms.Term(s.ctx(), "tags", "golang"); err != nil || term.Title != "Go" {
			t.Fatalf("a refused write changed the term: %+v, %v", term, err)
		}
		fresh(t, s, "rename_term", map[string]any{"taxonomy": "tags", "from": "golang", "to": "go", "if_version": version("golang")})
		out = fresh(t, s, "delete_term", map[string]any{"taxonomy": "tags", "slug": "go", "if_version": version("go")})
		if out["entries"] != float64(1) {
			t.Fatalf("delete_term = %v", out)
		}
	})
}

func TestNavigationAndPageTreeWriteToolsTakeAVersion(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, append(driver, mcpOn)...)
		s.CommandArgs([]string{"skriveri:navigation:save", "main", "--title=Main", `--items=[{"label":"Home","url":"/"}]`}).AssertSuccessful()
		out := fresh(t, s, "get_navigation", map[string]any{"handle": "main"})
		old, _ := out["version"].(string)
		if old == "" {
			t.Fatalf("get_navigation has no version: %v", out)
		}
		s.Command(`skriveri:navigation:save main --title=Theirs --items=[]`).AssertSuccessful()
		staleVersion(t, s, "save_navigation", map[string]any{"handle": "main", "title": "Mine", "items": []any{}, "if_version": old})
		out = fresh(t, s, "get_navigation", map[string]any{"handle": "main"})
		if out["navigation"].(map[string]any)["title"] != "Theirs" {
			t.Fatalf("a refused save changed the menu: %v", out)
		}
		out = fresh(t, s, "save_navigation", map[string]any{"handle": "main", "title": "Mine", "items": []any{}, "if_version": out["version"]})
		if got := fresh(t, s, "get_navigation", map[string]any{"handle": "main"}); got["version"] != out["version"] {
			t.Fatalf("save_navigation's version %v is not get_navigation's %v", out["version"], got["version"])
		}

		s.Command("skriveri:make:collection guides --tree --route=/guides/{slug} --json").AssertSuccessful()
		page := func(slug string) string {
			return s.save(t, &content.Entry{Collection: "guides", Slug: slug, Status: content.StatusDraft, Data: map[string]any{"title": slug}}).ID
		}
		a, b := page("alpha"), page("beta")
		tree := fresh(t, s, "get_page_tree", map[string]any{"collection": "guides"})
		old, _ = tree["version"].(string)
		if old == "" {
			t.Fatalf("get_page_tree has no version: %v", tree)
		}
		s.CommandArgs([]string{"skriveri:tree:save", "guides", "--items=" + `[{"entry":"` + a + `","children":[{"entry":"` + b + `"}]}]`}).AssertSuccessful()
		nested := fresh(t, s, "get_page_tree", map[string]any{"collection": "guides"})
		flat := []any{map[string]any{"entry": b}, map[string]any{"entry": a}}
		staleVersion(t, s, "save_page_tree", map[string]any{"collection": "guides", "items": flat, "if_version": old})
		staleVersion(t, s, "move_page", map[string]any{"collection": "guides", "entry": b, "index": 0, "if_version": old})
		if got := fresh(t, s, "get_page_tree", map[string]any{"collection": "guides"}); !reflect.DeepEqual(got, nested) {
			t.Fatalf("a refused write changed the tree: %v, want %v", got, nested)
		}
		out = fresh(t, s, "move_page", map[string]any{"collection": "guides", "entry": b, "index": 0, "if_version": nested["version"]})
		if got := fresh(t, s, "get_page_tree", map[string]any{"collection": "guides"}); got["version"] != out["version"] {
			t.Fatalf("move_page's version %v is not get_page_tree's %v", out["version"], got["version"])
		}
		fresh(t, s, "save_page_tree", map[string]any{"collection": "guides", "items": []any{}, "if_version": out["version"]})
	})
}

func TestFormAndAssetWriteToolsTakeAVersion(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		fs := mcpFormSite(t, driver, "", formOptions{with: []laraveltest.Option{laraveltest.FakeDisk("public")}})
		s := fs.site
		got := fresh(t, s, "get_form", map[string]any{"form": "contact"})
		old, _ := got["version"].(string)
		if old == "" {
			t.Fatalf("get_form has no version: %v", got)
		}
		def := got["definition"].(map[string]any)
		theirs, err := s.cms.Form(s.ctx(), "contact")
		if err != nil {
			t.Fatal(err)
		}
		theirs.Title = "Theirs"
		if err := s.cms.SaveForm(s.ctx(), theirs, false); err != nil {
			t.Fatal(err)
		}
		def["title"] = "Mine"
		staleVersion(t, s, "save_form", map[string]any{"handle": "contact", "definition": def, "if_version": old})
		if f, _ := s.cms.Form(s.ctx(), "contact"); f.Title != "Theirs" {
			t.Fatalf("a refused save changed the form: %q", f.Title)
		}
		current := fresh(t, s, "get_form", map[string]any{"form": "contact"})["version"]
		out := fresh(t, s, "save_form", map[string]any{"handle": "contact", "definition": def, "if_version": current})
		if got := fresh(t, s, "get_form", map[string]any{"form": "contact"}); got["version"] != out["version"] {
			t.Fatalf("save_form's version %v is not get_form's %v", out["version"], got["version"])
		}

		a, err := s.cms.StoreAsset(s.ctx(), "", "notes.txt", strings.NewReader("example"))
		if err != nil {
			t.Fatal(err)
		}
		asset := func() map[string]any {
			t.Helper()
			for _, a := range fresh(t, s, "list_assets", map[string]any{})["assets"].([]any) {
				return a.(map[string]any)
			}
			t.Fatal("list_assets is empty")
			return nil
		}
		old, _ = asset()["version"].(string)
		if old == "" {
			t.Fatalf("list_assets gives no version: %v", asset())
		}
		if _, err := s.cms.SetAssetMetadata(s.ctx(), a.Path, "Theirs", ""); err != nil {
			t.Fatal(err)
		}
		staleVersion(t, s, "set_asset_metadata", map[string]any{"path": a.Path, "alt": "Mine", "caption": "", "if_version": old})
		if got := asset(); got["alt"] != "Theirs" {
			t.Fatalf("a refused write changed the metadata: %v", got)
		}
		out = fresh(t, s, "set_asset_metadata", map[string]any{"path": a.Path, "alt": "Mine", "caption": "", "if_version": asset()["version"]})
		if out["asset"].(map[string]any)["version"] != asset()["version"] {
			t.Fatalf("set_asset_metadata's version %v is not list_assets' %v", out["asset"], asset())
		}
	})
}

// parkSave marks the context of the save that racingFormRepo parks: only
// that save's Find waits, never the delete's.
type parkSave struct{}

// racingFormDelete parks the save marked with parkSave between its version
// check and its write, starts a delete from another goroutine there, and
// records whether that delete reached the store's Delete while the save
// was parked.
type racingFormDelete struct {
	storage.Store
	start func()
	// reached is closed when the delete reaches the store's Delete.
	reached chan struct{}
	// raced says the delete reached the store while the save was parked.
	raced atomic.Bool
}

func (s *racingFormDelete) Forms() storage.FormRepository {
	return racingFormRepo{FormRepository: s.Store.Forms(), s: s}
}

type racingFormRepo struct {
	storage.FormRepository
	s *racingFormDelete
}

func (r racingFormRepo) Find(ctx context.Context, handle string) (*content.Form, error) {
	f, err := r.FormRepository.Find(ctx, handle)
	if ctx.Value(parkSave{}) == nil {
		return f, err
	}
	r.s.start()
	// A delete that does not wait for the save gets to the store well
	// within this; one that waits never does while the save is parked.
	select {
	case <-r.s.reached:
		r.s.raced.Store(true)
	case <-time.After(time.Second):
	}
	return f, err
}

func (r racingFormRepo) Delete(ctx context.Context, handle string) error {
	close(r.s.reached)
	return r.FormRepository.Delete(ctx, handle)
}

// A delete that starts while a versioned save holds the form waits for the
// save, so the save never writes a deleted form back.
func TestFormSaveDoesNotUndoAConcurrentDelete(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := mcpFormSite(t, driver, "", formOptions{}).site
		ctx := s.ctx()
		form, err := s.cms.Form(ctx, "contact")
		if err != nil {
			t.Fatal(err)
		}
		version := storage.FormVersion(form)
		done := make(chan error, 1)
		race := &racingFormDelete{reached: make(chan struct{}), start: func() {
			go func() { done <- s.cms.DeleteForm(ctx, "contact", true) }()
		}}
		if err := skriveri.WrapStore(s.cms, func(st storage.Store) storage.Store {
			race.Store = st
			return race
		}); err != nil {
			t.Fatal(err)
		}
		form.Title = "Mine"
		saveCtx := context.WithValue(storage.WithExpectedVersion(ctx, version), parkSave{}, true)
		if err := s.cms.SaveForm(saveCtx, form, false); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if race.raced.Load() {
			t.Error("the delete reached the store while the save held the form")
		}
		if _, err := s.cms.Form(ctx, "contact"); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("the save wrote back a deleted form: %v", err)
		}
	})
}
