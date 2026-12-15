package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

func entryToken(t *testing.T, s *site, id string) string {
	t.Helper()
	e, err := s.cms.Entry(s.ctx(), id)
	if err != nil {
		t.Fatal(err)
	}
	return skriveri.EntryVersion(e)
}

func globalToken(t *testing.T, s *site, handle string) string {
	t.Helper()
	g, err := s.cms.Global(s.ctx(), handle)
	if err != nil {
		t.Fatal(err)
	}
	return skriveri.GlobalVersion(g)
}

// Capture a version in one client, edit in another, then reject stale
// updates and patches without retrying against a different snapshot.
func TestVersionedClients(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		doc, _, _ := structuredDoc(t, s)
		e := decode[map[string]any](t, s.Command("skriveri:entry "+doc.ID+" --json").AssertSuccessful())
		old := e["version"].(string)
		op := `{"op":"set","path":"title","value":"New title"}`
		patch := []string{"skriveri:entry:patch", doc.ID, "--json", "--op", op}
		for _, flags := range [][]string{nil, {"--force", "--if-version", old}} {
			s.CommandArgs(append(patch, flags...)).AssertExitCode(2)
		}
		saved := decode[map[string]any](t, s.CommandArgs(append(patch, "--if-version", old)).AssertSuccessful())
		if old == "" || saved["version"] == old || saved["version"] != entryToken(t, s, doc.ID) {
			t.Fatalf("entry version after patch: %v", saved)
		}
		check := func(name string, args map[string]any, version string) {
			t.Helper()
			if out, failed := mcpCall(t, s, name, args); !failed || out["code"] != "invalid_arguments" || out["argument"] != "if_version" {
				t.Fatalf("%s missing version: %v", name, out)
			}
			args["if_version"] = version
			if out, failed := mcpCall(t, s, name, args); !failed || out["code"] != "version_conflict" || out["expected_version"] != version {
				t.Fatalf("%s stale version: %v", name, out)
			}
		}
		check("update_entry", map[string]any{"id": doc.ID, "data": map[string]any{"title": "Old edit"}}, old)
		check("patch_entry", map[string]any{"id": doc.ID, "operations": []any{map[string]any{"op": "set", "path": "title", "value": "Late edit"}}}, old)
		if entryToken(t, s, doc.ID) != saved["version"] {
			t.Fatal("late entry edit persisted")
		}

		out, failed := mcpCall(t, s, "get_global", map[string]any{"handle": "settings"})
		if failed {
			t.Fatal(out)
		}
		v := out["global"].(map[string]any)["version"].(string)
		data := map[string]any{"social": map[string]any{"handle": "@first"}}
		out, failed = mcpCall(t, s, "update_global", map[string]any{"handle": "settings", "data": data, "if_version": v})
		if failed {
			t.Fatal(out)
		}
		next := out["global"].(map[string]any)["version"].(string)
		if v == "" || next == v || next != globalToken(t, s, "settings") {
			t.Fatal(out)
		}
		check("update_global", map[string]any{"handle": "settings", "data": data}, v)
		check("patch_global", map[string]any{"handle": "settings", "operations": []any{map[string]any{"op": "remove", "path": "social"}}}, v)
		for _, args := range [][]string{
			{"skriveri:global:set", "settings", "social", `{"handle":"@old"}`},
			{"skriveri:global:patch", "settings", "--op", `{"op":"set","path":"social.handle","value":"@late"}`},
		} {
			s.CommandArgs(args).AssertExitCode(2)
			result := decode[map[string]map[string]any](t, s.CommandArgs(append(args, "--if-version", v, "--json")).AssertExitCode(1))
			if result["error"]["code"] != "version_conflict" {
				t.Fatalf("version conflict: %v", result)
			}
		}
		if next != globalToken(t, s, "settings") {
			t.Fatal("stale global edit persisted")
		}
	})
}
