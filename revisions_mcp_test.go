package skriveri_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// revisionMCPSite is a revisionSite whose MCP route acts with a role (none
// when empty), and is read-only when readOnly is set.
func revisionMCPSite(t *testing.T, role string, readOnly bool, with ...laraveltest.Option) *site {
	t.Helper()
	env := map[string]string{"FAKE_MCP_ROLE": role}
	if readOnly {
		env["SKRIVERI_MCP_READONLY"] = "true"
	}

	return revisionSite(t, nil, append([]laraveltest.Option{mcpOn, laraveltest.Env(env)}, with...)...)
}

func TestTheRevisionsTools(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionMCPSite(t, "", false, driver...)

		out, isErr := mcpCall(t, s, "create_entry", map[string]any{"collection": "blog", "slug": "hello", "data": map[string]any{"title": "First"}, "message": "Drafted the post"})
		if isErr {
			t.Fatalf("create_entry = %v", out)
		}
		id := out["entry"].(map[string]any)["id"].(string)
		if out, isErr = mcpCall(t, s, "update_entry", map[string]any{"if_version": out["entry"].(map[string]any)["version"], "id": id, "data": map[string]any{"title": "Second"}, "message": "Sharper title"}); isErr {
			t.Fatalf("update_entry = %v", out)
		}

		out, isErr = mcpCall(t, s, "list_revisions", map[string]any{"collection": "blog", "entry": "hello"})
		if isErr || out["total"] != float64(2) || out["has_more"] != false {
			t.Fatalf("list_revisions = %v", out)
		}
		revs := out["revisions"].([]any)
		newest, first := revs[0].(map[string]any), revs[1].(map[string]any)
		if newest["message"] != "Sharper title" || first["message"] != "Drafted the post" || newest["actor"].(map[string]any)["name"] != "MCP" {
			t.Fatalf("revisions = %v", revs)
		}

		out, isErr = mcpCall(t, s, "get_revision", map[string]any{"id": first["id"]})
		changes := out["diff"].(map[string]any)["changes"].([]any)
		if isErr || len(changes) != 1 || changes[0].(map[string]any)["old"] != "First" || out["revision"].(map[string]any)["snapshot"].(map[string]any)["data"].(map[string]any)["title"] != "First" {
			t.Fatalf("get_revision = %v", out)
		}
		if out, isErr = mcpCall(t, s, "get_revision", map[string]any{"id": "01J00000000000000000000000"}); !isErr || out["code"] != "revision_not_found" {
			t.Errorf("an unknown revision = %v", out)
		}

		out, isErr = mcpCall(t, s, "restore_revision", map[string]any{"id": first["id"], "message": "Asked to undo"})
		if isErr || out["recorded"].(map[string]any)["action"] != "restored" || out["entry"].(map[string]any)["data"].(map[string]any)["title"] != "First" {
			t.Fatalf("restore_revision = %v", out)
		}

		// A deleted entry comes back, unless its slug is taken.
		if out, isErr = mcpCall(t, s, "delete_entry", map[string]any{"id": id, "message": "Duplicate"}); isErr {
			t.Fatalf("delete_entry = %v", out)
		}
		out, _ = mcpCall(t, s, "list_revisions", map[string]any{"collection": "blog", "entry": id})
		deletion := out["revisions"].([]any)[0].(map[string]any)
		if deletion["action"] != "deleted" || deletion["message"] != "Duplicate" {
			t.Fatalf("deletion = %v", deletion)
		}
		s.post(t, "hello", "Usurper", "")
		out, isErr = mcpCall(t, s, "restore_revision", map[string]any{"id": deletion["id"]})
		if !isErr || out["code"] != "slug_taken" || !strings.Contains(out["message"].(string), "Usurper") {
			t.Errorf("restoring over a taken slug = %v", out)
		}
		if out["collection"] != "blog" || out["slug"] != "hello" || out["entry"] != id || out["revision"] != deletion["id"] || out["held_by"] == nil || out["held_by"] == "" {
			t.Errorf("restore conflict details = %v", out)
		}

		// update_global's message.
		if out, isErr = mcpCall(t, s, "update_global", map[string]any{"if_version": globalToken(t, s, "site"), "handle": "site", "data": map[string]any{"site_name": "Agents"}, "message": "Renamed"}); isErr {
			t.Fatalf("update_global = %v", out)
		}
		out, _ = mcpCall(t, s, "list_revisions", map[string]any{"global": "site"})
		if out["revisions"].([]any)[0].(map[string]any)["message"] != "Renamed" {
			t.Errorf("global revisions = %v", out)
		}
		if out, isErr = mcpCall(t, s, "list_revisions", map[string]any{"global": "site", "collection": "blog"}); !isErr || out["code"] != "invalid_arguments" {
			t.Errorf("both subjects = %v", out)
		}
	})
}

func TestTheRevisionToolsRespectTheRoleAndReadOnly(t *testing.T) {
	t.Parallel()
	s := revisionMCPSite(t, "viewer", false)
	e := s.post(t, "hello", "First", content.StatusDraft)
	e.Data["title"] = "Second"
	s.save(t, e)
	first := s.revisions(t, content.EntrySubject("blog", e.ID))[1]

	if out, isErr := mcpCall(t, s, "list_revisions", map[string]any{"collection": "blog", "entry": e.ID}); isErr || out["total"] != float64(2) {
		t.Errorf("viewer's list_revisions = %v", out)
	}
	out, isErr := mcpCall(t, s, "restore_revision", map[string]any{"id": first.ID})
	if !isErr || out["code"] != "forbidden" || out["permission"] != "edit blog entries" {
		t.Errorf("viewer's restore_revision = %v", out)
	}

	// A writer may restore a draft, but not a published version.
	writer := revisionMCPSite(t, "writer", false)
	p := writer.post(t, "live", "Live", content.StatusPublished)
	published := writer.revisions(t, content.EntrySubject("blog", p.ID))[0]
	out, isErr = mcpCall(t, writer, "restore_revision", map[string]any{"id": published.ID})
	if !isErr || out["code"] != "forbidden" || out["permission"] != "publish blog entries" {
		t.Errorf("writer's restore of a published version = %v", out)
	}

	ro := revisionMCPSite(t, "", true)
	if out, isErr := mcpCall(t, ro, "restore_revision", map[string]any{"id": first.ID}); isErr || out != nil {
		t.Errorf("a read-only server has restore_revision: %v", out)
	}
	if out, isErr := mcpCall(t, ro, "list_revisions", map[string]any{"global": "site"}); isErr {
		t.Errorf("read-only list_revisions = %v", out)
	}
}
