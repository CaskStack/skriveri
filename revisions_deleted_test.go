package skriveri_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// Listing a collection's deleted entries is for agents and the console as
// well as the panel.
func TestDeletedEntriesOnTheConsoleAndOverMCP(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := revisionMCPSite(t, "", false, driver...)
		gone := s.post(t, "gone", "Gone", content.StatusDraft)
		kept := s.post(t, "kept", "Kept", content.StatusDraft)
		_ = kept
		if err := s.cms.DeleteEntry(s.ctx(), gone.ID); err != nil {
			t.Fatal(err)
		}

		list := decode[map[string]any](t, s.Command("skriveri:entries:deleted blog --json").AssertSuccessful())
		entries := list["entries"].([]any)
		if list["collection"] != "blog" || len(entries) != 1 {
			t.Fatalf("console = %v", list)
		}
		rev := entries[0].(map[string]any)
		if rev["action"] != "deleted" || rev["subject"].(map[string]any)["entry"] != gone.ID || rev["title"] != "Gone" {
			t.Fatalf("console revision = %v", rev)
		}
		s.Command("skriveri:entries:deleted blog").AssertSuccessful().AssertOutputContains(gone.ID)
		s.Command("skriveri:entries:deleted nowhere --json").AssertFailed().AssertOutputContains("collection_not_found")
		s.Command("skriveri:entries:deleted").AssertExitCode(2)

		out, isErr := mcpCall(t, s, "list_deleted_entries", map[string]any{"collection": "blog"})
		if isErr || out["collection"] != "blog" || len(out["entries"].([]any)) != 1 {
			t.Fatalf("list_deleted_entries = %v", out)
		}
		if got := out["entries"].([]any)[0].(map[string]any); got["id"] != rev["id"] {
			t.Errorf("MCP revision %v differs from the console's %v", got["id"], rev["id"])
		}
		if out, isErr = mcpCall(t, s, "list_deleted_entries", map[string]any{"collection": "nowhere"}); !isErr || out["code"] != "collection_not_found" {
			t.Errorf("an unknown collection = %v", out)
		}

		// Restoring takes it off the list.
		if out, isErr = mcpCall(t, s, "restore_revision", map[string]any{"id": rev["id"]}); isErr {
			t.Fatalf("restore_revision = %v", out)
		}
		out, _ = mcpCall(t, s, "list_deleted_entries", map[string]any{"collection": "blog"})
		if len(out["entries"].([]any)) != 0 {
			t.Errorf("after the restore = %v", out)
		}
	})
}

func TestListDeletedEntriesIsAReadTool(t *testing.T) {
	t.Parallel()
	s := revisionMCPSite(t, "", true)
	if out, isErr := mcpCall(t, s, "list_deleted_entries", map[string]any{"collection": "blog"}); isErr || out["entries"] == nil {
		t.Errorf("read-only list_deleted_entries = %v", out)
	}
}
