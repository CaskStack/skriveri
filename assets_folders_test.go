package skriveri_test

import (
	"context"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// Asset folders and an asset's references are for the console and agents
// as well as the panel.
func TestAssetFoldersOnTheConsoleAndOverMCP(t *testing.T) {
	t.Parallel()
	s := assetSite(t, mcpOn)

	nested := decode[map[string]any](t, s.Command("skriveri:asset:folder:create --json --in=images 2024").AssertSuccessful())
	if f := nested["folder"].(map[string]any); f["path"] != "images/2024" || f["name"] != "2024" {
		t.Fatalf("nested = %v", nested)
	}
	made := decode[map[string]any](t, s.Command("skriveri:asset:folder:create --json Photos").AssertSuccessful())
	if f := made["folder"].(map[string]any); f["path"] != "photos" || f["name"] != "photos" {
		t.Fatalf("created = %v", made)
	}
	s.Command("skriveri:asset:folder:create Photos").AssertSuccessful().AssertErrorOutputContains("photos-2")
	s.Command("skriveri:asset:folder:create").AssertExitCode(2)

	out, isErr := mcpCall(t, s, "create_asset_folder", map[string]any{"dir": "photos", "name": "Summer 24"})
	if isErr || out["folder"].(map[string]any)["path"] != "photos/summer-24" {
		t.Fatalf("create_asset_folder = %v", out)
	}
	if out, isErr = mcpCall(t, s, "create_asset_folder", map[string]any{"name": "../up"}); !isErr || out["code"] != content.AssetPathInvalid {
		t.Errorf("an invalid name = %v", out)
	}
	if out, isErr = mcpCall(t, s, "create_asset_folder", map[string]any{"dir": "photos"}); !isErr || out["code"] != "invalid_arguments" {
		t.Errorf("no name = %v", out)
	}

	// A folder with something in it is not deleted.
	if _, err := s.cms.StoreAsset(s.ctx(), "photos/summer-24", "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}
	if out, isErr = mcpCall(t, s, "delete_asset_folder", map[string]any{"path": "photos"}); !isErr || out["code"] != content.FolderNotEmpty {
		t.Errorf("a full folder = %v", out)
	}
	if e := decode[map[string]map[string]any](t, s.Command("skriveri:asset:folder:delete --json photos").AssertExitCode(1))["error"]; e["code"] != content.FolderNotEmpty {
		t.Errorf("a full folder on the console: %v", e)
	}
	if out, isErr = mcpCall(t, s, "delete_asset_folder", map[string]any{"path": "photos-2"}); isErr || out["deleted"] != "photos-2" {
		t.Fatalf("delete_asset_folder = %v", out)
	}
	deleted := decode[map[string]any](t, s.Command("skriveri:asset:folder:delete --json photos/summer-24").AssertExitCode(1))
	if deleted["error"].(map[string]any)["code"] != content.FolderNotEmpty {
		t.Errorf("deleted = %v", deleted)
	}
	if err := s.cms.DeleteAsset(s.ctx(), "photos/summer-24/a.txt"); err != nil {
		t.Fatal(err)
	}
	deleted = decode[map[string]any](t, s.Command("skriveri:asset:folder:delete --json photos/summer-24").AssertSuccessful())
	if deleted["deleted"] != "photos/summer-24" {
		t.Errorf("deleted = %v", deleted)
	}
	if out, isErr = mcpCall(t, s, "delete_asset_folder", map[string]any{"path": "nope"}); !isErr || out["code"] != content.AssetNotFound {
		t.Errorf("a missing folder = %v", out)
	}
}

func TestAssetReferencesOnTheConsoleAndOverMCP(t *testing.T) {
	t.Parallel()
	s := assetSite(t, mcpOn)
	a, err := s.cms.StoreAsset(s.ctx(), "", "notes.txt", strings.NewReader("example"))
	if err != nil {
		t.Fatal(err)
	}
	post := s.save(t, &content.Entry{Collection: "blog", Slug: "menu", Data: map[string]any{"title": "Menu", "images": []any{a.Path}}})

	list := decode[map[string]any](t, s.Command("skriveri:asset:references --json "+a.Path).AssertSuccessful())
	refs := list["references"].([]any)
	if list["path"] != a.Path || len(refs) != 1 || refs[0].(map[string]any)["id"] != post.ID || refs[0].(map[string]any)["field"] != "images" {
		t.Fatalf("console = %v", list)
	}
	s.Command("skriveri:asset:references " + a.Path).AssertSuccessful().AssertOutputContains("blog/menu")
	s.Command("skriveri:asset:references").AssertExitCode(2)

	out, isErr := mcpCall(t, s, "list_asset_references", map[string]any{"path": a.Path})
	if isErr || out["path"] != a.Path || len(out["references"].([]any)) != 1 {
		t.Fatalf("list_asset_references = %v", out)
	}
	if out, isErr = mcpCall(t, s, "list_asset_references", map[string]any{"path": "../x"}); !isErr || out["code"] != content.AssetPathInvalid {
		t.Errorf("an invalid path = %v", out)
	}
	// The file is still there: the tool only reads.
	if _, err := s.cms.Asset(s.ctx(), a.Path); err != nil {
		t.Errorf("asset after references: %v", err)
	}
}

func TestAssetFolderToolsAreWriteTools(t *testing.T) {
	t.Parallel()
	s := assetSite(t, mcpOn, laraveltest.Env(map[string]string{"SKRIVERI_MCP_READONLY": "true"}))
	if out, isErr := mcpCall(t, s, "create_asset_folder", map[string]any{"name": "x"}); isErr || out != nil {
		t.Errorf("a read-only server has create_asset_folder: %v", out)
	}
	if out, isErr := mcpCall(t, s, "list_asset_references", map[string]any{"path": "x.txt"}); isErr || out["references"] == nil {
		t.Errorf("read-only list_asset_references = %v", out)
	}
}

// denyAssetViews is an extension that allows everything but viewing
// assets, which fails the reference lookup of delete_asset.
type denyAssetViews struct{}

func (denyAssetViews) ExtensionName() string { return "deny-asset-views" }

func (denyAssetViews) Authorize(_ context.Context, a skriveri.Ability) error {
	if a.Kind == skriveri.AbilityAssets && a.Action == "view" {
		return &skriveri.ForbiddenError{Permission: a.String(), Action: a.Action}
	}

	return nil
}

// delete_asset looks up what names the file before it deletes, so a
// failed lookup is an error for a file that is still there.
func TestDeleteAssetMCPDoesNotFailAfterDeleting(t *testing.T) {
	t.Parallel()
	s := assetSiteWith(t, []skriveri.Extension{denyAssetViews{}}, mcpOn)
	if _, err := s.cms.StoreAsset(s.ctx(), "", "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}

	out, isErr := mcpCall(t, s, "delete_asset", map[string]any{"path": "a.txt"})
	if !isErr {
		t.Fatalf("delete_asset = %v, want the lookup's error", out)
	}
	s.Disk("public").AssertExists("assets/a.txt")
}

// skriveri:asset:delete looks up what names the file before it deletes,
// like delete_asset, so its failure leaves the file in place.
func TestDeleteAssetCommandDoesNotFailAfterDeleting(t *testing.T) {
	t.Parallel()
	s := assetSiteWith(t, []skriveri.Extension{denyAssetViews{}})
	if _, err := s.cms.StoreAsset(s.ctx(), "", "a.txt", strings.NewReader("a")); err != nil {
		t.Fatal(err)
	}

	s.Command("skriveri:asset:delete --json a.txt").AssertExitCode(1)
	s.Disk("public").AssertExists("assets/a.txt")
}
