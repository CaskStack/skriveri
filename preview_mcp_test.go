package skriveri_test

import (
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

// previewMCPSite is a preview site whose MCP route is on, acting with role.
func previewMCPSite(t *testing.T, role string, driver ...laraveltest.Option) *site {
	t.Helper()
	env := map[string]string{}
	if role != "" {
		env["FAKE_MCP_ROLE"] = role
	}

	return previewSite(t, nil, append([]laraveltest.Option{mcpOn, laraveltest.Env(env)}, driver...)...)
}

func TestThePreviewEntryTool(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewMCPSite(t, "writer", driver...)
		first, _, _, _ := newsContent(t, s)
		cp := s.cp()

		// The change is shown to a person signed in to the panel, and saved to nobody.
		out, isErr := mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "id": first.ID,
			"data": map[string]any{"title": "First, revised", "summary": "New summary", "topics": []any{"go"}, "content": "First body."},
		})
		if isErr {
			t.Fatalf("preview_entry = %v", out)
		}
		token, url := out["token"].(string), out["url"].(string)
		if len(token) != 43 || !strings.HasPrefix(url, "/news/first?"+skriveri.PreviewParameter+"="+token) || out["problems"] != nil {
			t.Fatalf("preview_entry = %v", out)
		}
		if _, ok := out["expires_at"].(string); !ok {
			t.Fatalf("expires_at = %v", out["expires_at"])
		}
		assertPreviewed(t, "the panel user's view", cp.Get(url).AssertOK().AssertSeeHTML(`<h1>First, revised</h1>`))
		assertNotPreviewed(t, "a visitor's view", s.Get(url).AssertOK().AssertSeeHTML(`<h1>First</h1>`).AssertDontSee("First, revised"))
		if stored, err := s.cms.Entry(s.ctx(), first.ID); err != nil || stored.Data["title"] != "First" {
			t.Fatalf("the stored entry = %v, %v", stored, err)
		}

		// An update keeps the token and the link, and shows the new values.
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "id": first.ID, "token": token,
			"data": map[string]any{"title": "First, again", "summary": "Again", "content": "Again."},
		})
		if isErr || out["token"] != token || out["url"] != url {
			t.Fatalf("an update = %v", out)
		}
		assertPreviewed(t, "the updated view", cp.Get(url).AssertOK().AssertSeeHTML(`<h1>First, again</h1>`))

		// A value its field refuses is left out and listed, at its path.
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "id": first.ID,
			"data": map[string]any{"title": "First", "summary": "Sum", "blocks": []any{
				map[string]any{"type": "quote", "words": "Kept", "rank": "high"},
			}},
		})
		problems, _ := out["problems"].(map[string]any)
		errs, _ := problems["errors"].([]any)
		if isErr || problems == nil || len(errs) != 1 || errs[0].(map[string]any)["field"] != "blocks.0.rank" ||
			!reflect.DeepEqual(errs[0].(map[string]any)["path"], []any{"blocks", "0", "rank"}) || problems["collection"] != "news" {
			t.Fatalf("a refused value = %v", out)
		}

		// An attribute the entry could not have refuses the preview, as a save does.
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "id": first.ID, "date": "tomorrow-ish", "data": map[string]any{"title": "First"},
		})
		if !isErr || out["code"] != "validation_failed" {
			t.Fatalf("a bad date = %v", out)
		}

		// A new entry is a draft unless it is published, and its URL is its slug's.
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "data": map[string]any{"title": "Brand new", "summary": "Fresh"},
		})
		if isErr || !strings.HasPrefix(out["url"].(string), "/news/brand-new?") {
			t.Fatalf("a new entry = %v", out)
		}
		assertPreviewed(t, "a new entry", cp.Get(out["url"].(string)).AssertOK().AssertSeeHTML(`<p class="status">draft</p>`))
	})
}

func TestTheEndPreviewTool(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewMCPSite(t, "writer", driver...)
		first, _, _, _ := newsContent(t, s)
		out, isErr := mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "id": first.ID, "data": map[string]any{"title": "First, ending", "summary": "Sum"},
		})
		if isErr {
			t.Fatalf("preview_entry = %v", out)
		}
		token, url := out["token"].(string), out["url"].(string)

		out, isErr = mcpCall(t, s, "end_preview", map[string]any{"token": token})
		if isErr {
			t.Fatalf("end_preview = %v", out)
		}
		s.cp().Get(url).AssertOK().AssertDontSee("First, ending")

		// The token names nothing once it has ended.
		out, isErr = mcpCall(t, s, "end_preview", map[string]any{"token": token})
		if !isErr || out["code"] != "preview_not_found" {
			t.Fatalf("ending twice = %v", out)
		}
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{"collection": "news", "id": first.ID, "token": token, "data": map[string]any{"title": "x"}})
		if !isErr || out["code"] != "preview_not_found" {
			t.Fatalf("updating an ended preview = %v", out)
		}
	})
}

func TestThePreviewToolErrorsSayWhatToFix(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		// The pages collection has no route, so its entries have no page to show.
		s := previewMCPSite(t, "super", driver...)
		out, isErr := mcpCall(t, s, "preview_entry", map[string]any{"collection": "pages", "data": map[string]any{"title": "Nowhere"}})
		if !isErr || out["code"] != "preview_no_route" || !strings.Contains(out["message"].(string), "route:") {
			t.Fatalf("a collection without a route = %v", out)
		}

		// The archive's route needs a date, which this entry lacks.
		s = previewMCPSite(t, "writer", driver...)
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{"collection": "archive", "data": map[string]any{"title": "Undated"}})
		if !isErr || out["code"] != "preview_no_url" {
			t.Fatalf("a route that gives no URL = %v", out)
		}

		// A role that may not create news entries is refused.
		s = previewMCPSite(t, "reader", driver...)
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{"collection": "news", "data": map[string]any{"title": "No"}})
		if !isErr || out["code"] != "forbidden" {
			t.Fatalf("a reader's preview = %v", out)
		}
	})
}

func TestAReadOnlyServerHasNoPreviewTools(t *testing.T) {
	t.Parallel()
	ro := previewMCPSite(t, "writer", laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"}))
	body := rpc(ro.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`).AssertOK().Body
	if strings.Contains(body, "preview_entry") || strings.Contains(body, "end_preview") {
		t.Errorf("a read-only server lists the preview tools")
	}

	rw := previewMCPSite(t, "writer")
	body = rpc(rw.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`).AssertOK().Body
	if !strings.Contains(body, "preview_entry") || !strings.Contains(body, "end_preview") {
		t.Errorf("the preview tools are missing: %s", body)
	}
	init := rpc(rw.Client, mcpToken, initialize).AssertOK().Body
	if !strings.Contains(init, "preview_entry") {
		t.Errorf("the instructions do not mention preview_entry")
	}
}
