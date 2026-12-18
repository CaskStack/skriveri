package skriveri_test

import (
	"reflect"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestWorkingCopyCommandsAndTools(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, append(driver, mcpOn)...)
		id := s.post(t, "hello", "Hello", content.StatusPublished).ID
		cli := func(suffix string, args ...string) map[string]any {
			t.Helper()
			return decode[map[string]any](t, s.CommandArgs(append([]string{"skriveri:working-copy" + suffix, id, "--json"}, args...)).AssertSuccessful())
		}
		tool := func(action string, args map[string]any) map[string]any {
			t.Helper()
			args["id"] = id
			out, failed := mcpCall(t, s, action+"_working_copy", args)
			if failed {
				t.Fatalf("%s: %v", action, out)
			}
			return out
		}
		read := func() map[string]any { return tool("get", map[string]any{}) }
		start := read()
		if !reflect.DeepEqual(start, cli("")) || start["exists"] != false || start["version"] == "" {
			t.Fatal(start)
		}
		draft := cli(":save", "--version="+start["version"].(string), `--data={"title":"Proposed","views":7}`, "--slug=proposal", "--date=2020-04-01")
		if !reflect.DeepEqual(draft, read()) || draft["exists"] != true || draft["stale"] != false || draft["version"] == start["version"] {
			t.Fatalf("draft: %v, read back %v", draft, read())
		}
		scheduled := tool("save", map[string]any{"version": draft["version"], "publish_at": "2099-04-01T05:00:00-07:00", "data": map[string]any{"views": nil}})
		if !reflect.DeepEqual(scheduled, cli("")) || scheduled["publish_at"] != "2099-04-01T12:00:00Z" {
			t.Fatal(scheduled)
		}
		if live, err := s.cms.Entry(s.ctx(), id); err != nil || live.Slug != "hello" || live.Data["title"] != "Hello" {
			t.Fatalf("live changed: %v %v", live, err)
		}
		for _, action := range []string{"publish", "discard", "save"} {
			if got, failed := mcpCall(t, s, action+"_working_copy", map[string]any{"id": id, "version": draft["version"]}); !failed || got["code"] != "working_copy_conflict" {
				t.Fatal(action, got)
			} else if got["id"] != id || got["version"] != draft["version"] {
				t.Fatal(action, "details", got)
			}
		}
		s.Command("skriveri:working-copy:publish " + id + " --json --version=" + draft["version"].(string)).AssertFailed().AssertOutputContains("working_copy_conflict")
		s.Command("skriveri:working-copy:save " + id + " --json --slug=other --version=" + scheduled["version"].(string)).AssertFailed().AssertOutputContains("invalid_arguments")
		cancelled := cli(":save", "--publish-at=none", "--version="+scheduled["version"].(string))
		if cancelled["publish_at"] != nil {
			t.Fatal(cancelled)
		}
		if out := tool("publish", map[string]any{"version": cancelled["version"], "message": "Ready for publication"}); out["published"] != id {
			t.Fatal(out)
		}
		live, err := s.cms.Entry(s.ctx(), id)
		if err != nil || live.Data["title"] != "Proposed" || live.Data["views"] != nil || live.Slug != "proposal" || live.Date.Year() != 2020 {
			t.Fatalf("published: %v %v", live, err)
		}
		for _, discard := range []bool{true, false} {
			state := read()
			if state["exists"] != false {
				t.Fatal(state)
			}
			saved := tool("save", map[string]any{"version": state["version"], "slug": "next"})
			version := "--version=" + saved["version"].(string)
			if discard {
				if got := cli(":discard", version); got["discarded"] != id {
					t.Fatal(got)
				}
			} else if got := cli(":publish", version); got["published"] != id {
				t.Fatal(got)
			}
		}
		final := read()
		saved := tool("save", map[string]any{"version": final["version"], "slug": "unused"})
		if got := tool("discard", map[string]any{"version": saved["version"]}); got["discarded"] != id || !reflect.DeepEqual(final, read()) {
			t.Fatal(got)
		}
	})
}

func TestWorkingCopyBadArguments(t *testing.T) {
	t.Parallel()
	s := newSite(t, mcpOn)
	id := s.post(t, "hello", "Hello", content.StatusPublished).ID
	start := decode[map[string]any](t, s.Command("skriveri:working-copy "+id+" --json").AssertSuccessful())
	for _, arg := range []string{"--data=[]", "--data=null", "--data={} {}", "--publish-at=tomorrow", "--date=yesterday", "--version="} {
		s.CommandArgs([]string{"skriveri:working-copy:save", id, "--json", "--version=" + start["version"].(string), arg}).AssertExitCode(2).AssertOutputContains("invalid_arguments")
	}
	for _, args := range []map[string]any{
		{"id": id, "slug": "missing-version"},
		{"id": id, "version": start["version"], "data": []string{"wrong type"}},
		{"id": id, "version": start["version"], "publish_at": "tomorrow"},
		{"id": id, "version": start["version"], "status": "published"},
	} {
		if out, failed := mcpCall(t, s, "save_working_copy", args); !failed || out["code"] != "invalid_arguments" {
			t.Fatal(args, out)
		}
	}
	if w, err := s.cms.WorkingCopy(s.ctx(), id); w != nil || err != nil {
		t.Fatal(w, err)
	}
}

func TestWorkingCopyToolPermissions(t *testing.T) {
	t.Parallel()
	s := newSiteWith(t, []skriveri.Extension{testRoles}, mcpOn, laraveltest.Env(map[string]string{"FAKE_MCP_ROLE": "editor"}))
	id := s.post(t, "news", "News", content.StatusPublished).ID
	start, failed := mcpCall(t, s, "get_working_copy", map[string]any{"id": id})
	if failed {
		t.Fatal(start)
	}
	saved, failed := mcpCall(t, s, "save_working_copy", map[string]any{"id": id, "version": start["version"], "slug": "proposal"})
	if failed {
		t.Fatal(saved)
	}
	for name, args := range map[string]map[string]any{
		"publish_working_copy": {"id": id, "version": saved["version"]},
		"save_working_copy":    {"id": id, "version": saved["version"], "publish_at": "2099-04-01T12:00:00Z"},
	} {
		if out, failed := mcpCall(t, s, name, args); !failed || out["code"] != "forbidden" || out["permission"] != "publish blog entries" {
			t.Fatalf("%s: %v", name, out)
		}
	}
}
