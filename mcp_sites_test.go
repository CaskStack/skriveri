package skriveri_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestTheMCPToolsWorkInASite(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := sitesInstall(t, driver...)
		hello := s.post(t, "hello", "Hello", content.StatusPublished)
		s.post(t, "only-en", "Only English", content.StatusPublished)
		call := func(tool string, args map[string]any) map[string]any {
			t.Helper()
			got, isErr := mcpCall(t, s, tool, args)
			if isErr {
				t.Fatalf("%s %v: %v", tool, args, got)
			}
			return got
		}

		sites := call("list_sites", map[string]any{})["sites"].([]any)
		if len(sites) != 2 || sites[1].(map[string]any)["locale"] != "nb-NO" {
			t.Fatalf("list_sites: %v", sites)
		}

		// Translate, then edit the translation.
		loc := call("localize_entry", map[string]any{"id": hello.ID, "site": "no", "message": "Norsk"})["entry"].(map[string]any)
		if loc["site"] != "no" || loc["origin"] != hello.ID || loc["status"] != "draft" {
			t.Fatalf("localize_entry: %v", loc)
		}
		id := loc["id"].(string)
		upd := call("update_entry", map[string]any{"id": id, "status": "published", "data": map[string]any{"title": "Hei"}})["entry"].(map[string]any)
		if upd["site"] != "no" || upd["data"].(map[string]any)["title"] != "Hei" {
			t.Fatalf("update_entry: %v", upd)
		}
		got, isErr := mcpCall(t, s, "localize_entry", map[string]any{"id": hello.ID, "site": "no"})
		if !isErr || got["code"] != content.CodeLocalizationExists || got["entry"] != id {
			t.Fatalf("translating twice: %v", got)
		}
		got, isErr = mcpCall(t, s, "list_entries", map[string]any{"collection": "blog", "site": "fr"})
		if !isErr || got["code"] != content.CodeSiteNotFound || !strings.Contains(got["message"].(string), "list_sites") {
			t.Fatalf("an unknown site: %v", got)
		}

		// get_entry lists the versions; the site argument scopes slugs and lists.
		e := call("get_entry", map[string]any{"id": hello.ID})["entry"].(map[string]any)
		if locs := e["localizations"].([]any); len(locs) != 2 || locs[1].(map[string]any)["id"] != id || locs[1].(map[string]any)["url"] != "/no/blog/hello" {
			t.Fatalf("get_entry localizations: %v", e["localizations"])
		}
		if e := call("get_entry", map[string]any{"collection": "blog", "slug": "hello", "site": "no"})["entry"].(map[string]any); e["id"] != id {
			t.Fatalf("get_entry in no: %v", e)
		}
		if got := call("list_entries", map[string]any{"collection": "blog", "site": "no"}); got["total"] != float64(1) {
			t.Fatalf("list_entries in no: %v", got)
		}
		if got := call("list_entries", map[string]any{"collection": "blog"}); got["total"] != float64(2) {
			t.Fatalf("list_entries in en: %v", got)
		}

		// Globals.
		call("update_global", map[string]any{"handle": "site", "data": map[string]any{"site_name": "Acme"}})
		g := call("update_global", map[string]any{"handle": "site", "site": "no", "data": map[string]any{"tagline": "Hei"}})["global"].(map[string]any)
		if g["site"] != "no" || g["data"].(map[string]any)["site_name"] != "Acme" || len(g["inherited"].([]any)) != 1 {
			t.Fatalf("update_global in no: %v", g)
		}
		if g := call("get_global", map[string]any{"handle": "site"})["global"].(map[string]any); g["data"].(map[string]any)["tagline"] != nil {
			t.Fatalf("get_global in en: %v", g)
		}
	})
}

func TestTheMCPRoleAndReadOnlyModeWithSites(t *testing.T) {
	t.Parallel()
	s := sitesInstall(t, laraveltest.Env(map[string]string{"SKRIVERI_MCP_ROLE": "editor"}))
	hello := s.post(t, "hello", "Hello", content.StatusDraft)
	// A role without a site permission works in the default site only.
	got, isErr := mcpCall(t, s, "localize_entry", map[string]any{"id": hello.ID, "site": "no"})
	if !isErr || got["code"] != "forbidden" || got["permission"] != "access no site" || got["site"] != "no" {
		t.Fatalf("localize_entry as editor: %v", got)
	}
	got, isErr = mcpCall(t, s, "list_entries", map[string]any{"collection": "blog", "site": "no"})
	if !isErr || got["permission"] != "access no site" {
		t.Fatalf("list_entries in no as editor: %v", got)
	}
	if got, _ := mcpCall(t, s, "list_sites", map[string]any{}); len(got["sites"].([]any)) != 1 {
		t.Fatalf("list_sites as editor: %v", got)
	}

	tr := sitesInstall(t, laraveltest.Env(map[string]string{"SKRIVERI_MCP_ROLE": "translator"}))
	hello = tr.post(t, "hello", "Hello", content.StatusDraft)
	// access no site gives no, not the default site.
	got, isErr = mcpCall(t, tr, "localize_entry", map[string]any{"id": hello.ID, "site": "no"})
	if !isErr || got["permission"] != "access en site" {
		t.Fatalf("localize_entry as translator, whose original is in en: %v", got)
	}

	ro := sitesInstall(t, laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"}))
	res := rpc(ro.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`).AssertOK()
	if !strings.Contains(res.Body, `"name":"list_sites"`) || strings.Contains(res.Body, `"name":"localize_entry"`) {
		t.Fatalf("read-only served %s", res.Body)
	}
}
