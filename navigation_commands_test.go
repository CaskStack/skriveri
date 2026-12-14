package skriveri_test

import (
	"reflect"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// Read each write through the other surface, including nested item data.
func TestNavigationCommandsAndTools(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, append(driver, mcpOn)...)
		entry := s.post(t, "article", "Article", content.StatusPublished)
		items := `[{"url":"/","label":"Home","data":{"rank":3},"children":[{"entry":"` + entry.ID + `"}]}]`
		saved := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:navigation:save", "main", "--title=Main", "--items=" + items, "--json"}).AssertSuccessful())
		handle := map[string]any{"handle": "main"}
		out, failed := mcpCall(t, s, "get_navigation", handle)
		if failed || !reflect.DeepEqual(out["navigation"], saved) {
			t.Fatalf("get_navigation = %#v, want %#v", out, saved)
		}
		out, failed = mcpCall(t, s, "list_navigations", nil)
		if failed || !reflect.DeepEqual(out["navigations"], []any{saved}) {
			t.Fatalf("list_navigations = %v", out)
		}
		s.Command("skriveri:navigation:delete main --json").AssertFailed()
		for _, raw := range []string{"null", "[] []", `[{"unknown":1}]`} {
			s.CommandArgs([]string{"skriveri:navigation:save", "main", "--title=Main", "--items=" + raw, "--json"}).AssertFailed()
		}
		for _, bad := range []map[string]any{
			{"handle": "main", "title": "Main"},
			{"handle": "main", "title": "Main", "items": nil},
			{"handle": "main", "title": "Main", "items": []any{map[string]any{"url": "/"}}},
		} {
			if out, failed := mcpCall(t, s, "save_navigation", bad); !failed {
				t.Fatalf("save_navigation accepted %v: %v", bad, out)
			}
		}
		if got := decode[map[string]any](t, s.Command("skriveri:navigation main --json").AssertSuccessful()); !reflect.DeepEqual(got, saved) {
			t.Fatalf("failed writes changed menu: %v", got)
		}
		args := map[string]any{"handle": "main", "title": "Updated", "items": []any{}}
		out, failed = mcpCall(t, s, "save_navigation", args)
		if failed || !reflect.DeepEqual(out["navigation"], args) {
			t.Fatalf("save_navigation = %v", out)
		}
		menus := decode[[]map[string]any](t, s.Command("skriveri:navigations --json").AssertSuccessful())
		if len(menus) != 1 || !reflect.DeepEqual(menus[0], args) {
			t.Fatalf("skriveri:navigations = %v", menus)
		}
		if out, failed := mcpCall(t, s, "delete_navigation", handle); failed || out["deleted"] != "main" {
			t.Fatalf("delete_navigation = %v", out)
		}
		if out, failed := mcpCall(t, s, "get_navigation", handle); !failed || out["code"] != "navigation_not_found" {
			t.Fatalf("get_navigation after deletion = %v", out)
		}
		s.Command("skriveri:navigation:save main --title=Main --items=[]").AssertSuccessful()
		s.Command("skriveri:navigation:delete main --yes --json").AssertSuccessful()
		s.Command("skriveri:navigation main --json").AssertFailed().AssertOutputContains("navigation_not_found")
	})
}
