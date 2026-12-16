package skriveri_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"go.laravel.com/laraveltest"
)

func TestProductionDefaultsWithTokenConfigured(t *testing.T) {
	t.Parallel()
	s := newSite(t, laraveltest.Env(map[string]string{
		"APP_ENV": "production", "APP_DEBUG": "false", "APP_URL": "https://example.com",
		"SKRIVERI_MCP_TOKEN": mcpToken,
	}))
	cfg := s.cms.Config()
	if cfg.MCP || cfg.UnsafeMarkdownHTML || cfg.StaticCacheTTL != 0 || cfg.FormsUploadsDisk != "local" {
		t.Fatal("unexpected production route, rendering, cache or upload defaults")
	}
	rpc(s.Client, mcpToken, initialize).AssertNotFound()
	s.Get("/cp").AssertForbidden()
}

func TestReadOnlyMCPRejectsDirectWrite(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, append(driver, mcpOn, laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"}))...)
		entry := s.post(t, "hello", "Hello", "")
		// A client may call a known tool name without discovering it first.
		msg := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delete_entry","arguments":{"id":%q}}}`, entry.ID)
		res := rpc(s.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, msg).AssertOK()
		var reply struct{ Error *struct{ Code int } }
		if err := json.Unmarshal([]byte(res.Body), &reply); err != nil || reply.Error == nil || reply.Error.Code != -32602 {
			t.Fatalf("expected unavailable tool, got %s", res.Body)
		}
		if _, err := s.cms.Entry(s.ctx(), entry.ID); err != nil {
			t.Fatalf("entry missing after rejected write: %v", err)
		}
	})
}
