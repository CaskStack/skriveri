package skriveri_test

import (
	"reflect"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// The console and MCP use the same editable tree, including draft pages.
func TestPageTreeCommandsAndTools(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, append(driver, mcpOn)...)
		created := decode[map[string]map[string]any](t, s.Command("skriveri:make:collection guides --tree --route=/guides/{slug} --json").AssertSuccessful())
		if created["collection"]["tree"] != true {
			t.Fatalf("missing tree marker: %v", created)
		}
		page := func(slug string) string {
			return s.save(t, &content.Entry{Collection: "guides", Slug: slug, Status: content.StatusDraft, Data: map[string]any{"title": slug}}).ID
		}
		a, b := page("alpha"), page("beta")
		items := `[{"entry":"` + a + `","children":[{"entry":"` + b + `"}]}]`
		saved := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:tree:save", "guides", "--items=" + items, "--json"}).AssertSuccessful())
		get := map[string]any{"collection": "guides"}
		out, failed := mcpCall(t, s, "get_page_tree", get)
		if failed || !reflect.DeepEqual(out["tree"], saved) {
			t.Fatalf("get_page_tree = %v, want %v", out, saved)
		}
		for _, bad := range []string{"null", "[] []", `[{"other":1}]`} {
			s.CommandArgs([]string{"skriveri:tree:save", "guides", "--items=" + bad, "--json"}).AssertFailed()
		}
		s.Command("skriveri:page:move guides " + b + " --json").AssertFailed()
		for _, args := range []map[string]any{
			{"collection": "guides", "entry": b},
			{"collection": "guides", "entry": a, "parent": b, "index": 0},
		} {
			if got, failed := mcpCall(t, s, "move_page", args); !failed {
				t.Fatalf("move_page accepted %v: %v", args, got)
			}
		}
		if _, failed := mcpCall(t, s, "save_page_tree", get); !failed {
			t.Fatal("saved without items")
		}
		read := func() map[string]any {
			return decode[map[string]any](t, s.Command("skriveri:tree guides --json").AssertSuccessful())
		}
		if got := read(); !reflect.DeepEqual(got, saved) {
			t.Fatalf("rejected changes altered tree: %v", got)
		}
		out, failed = mcpCall(t, s, "move_page", map[string]any{"collection": "guides", "entry": b, "index": 0})
		if failed || out["moved"] != b {
			t.Fatalf("move_page = %v", out)
		}
		flat := read()
		if !reflect.DeepEqual(flat["items"], []any{map[string]any{"entry": b}, map[string]any{"entry": a}}) {
			t.Fatalf("moved tree = %v", flat)
		}
		s.Command("skriveri:page:move guides " + b + " --parent=" + a + " --index=0 --json").AssertSuccessful()
		if got := read(); !reflect.DeepEqual(got, saved) {
			t.Fatalf("tree after CLI move = %v", got)
		}
		out, failed = mcpCall(t, s, "save_page_tree", flat)
		if failed || !reflect.DeepEqual(out["tree"], flat) || !reflect.DeepEqual(read(), flat) {
			t.Fatalf("save_page_tree = %v", out)
		}
	})
}
