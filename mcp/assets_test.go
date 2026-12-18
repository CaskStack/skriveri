package mcp_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// connectWithAssets returns an agent for an application whose public disk
// is a fake.
func connectWithAssets(t *testing.T, opts mcp.Options, with ...laraveltest.Option) *agent {
	t.Helper()
	cms, ctx := newCMS(t, append([]laraveltest.Option{laraveltest.FakeDisk("public")}, with...)...)

	return connectTo(t, cms, ctx, opts)
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestAnAgentUploadsListsAndDeletesAssets(t *testing.T) {
	t.Parallel()
	a := connectWithAssets(t, mcp.Options{})
	pdf := "%PDF-1.4\n"

	out := a.ok(mcp.ToolUploadAsset, map[string]any{"dir": "docs", "name": "Price List.PDF", "content": b64(pdf)})
	asset := out["asset"].(map[string]any)
	if asset["path"] != "docs/price-list.pdf" || asset["kind"] != "document" || asset["size"] != float64(len(pdf)) || !strings.HasSuffix(asset["url"].(string), "/storage/assets/docs/price-list.pdf") {
		t.Fatalf("asset = %v", asset)
	}
	// Never overwrites; padding is optional.
	out = a.ok(mcp.ToolUploadAsset, map[string]any{"dir": "docs", "name": "price list.pdf", "content": strings.TrimRight(b64(pdf), "=")})
	if out["asset"].(map[string]any)["path"] != "docs/price-list-2.pdf" {
		t.Fatalf("second upload = %v", out)
	}

	out = a.ok(mcp.ToolListAssets, map[string]any{})
	if f := out["folders"].([]any); len(f) != 1 || f[0].(map[string]any)["path"] != "docs" {
		t.Fatalf("root = %v", out)
	}
	out = a.ok(mcp.ToolListAssets, map[string]any{"dir": "docs"})
	if got := out["assets"].([]any); len(got) != 2 {
		t.Fatalf("docs = %v", out)
	}

	// The entry that uses an asset is named when it is deleted.
	e, err := a.cms.SaveEntry(a.ctx, &content.Entry{Collection: "blog", Slug: "prices", Data: map[string]any{"title": "Prices", "images": []any{"docs/price-list.pdf"}}})
	if err != nil {
		t.Fatal(err)
	}
	res, out := a.call(mcp.ToolDeleteAsset, map[string]any{"path": "docs/price-list.pdf"})
	refs := out["references"].([]any)
	if res.IsError || out["deleted"] != "docs/price-list.pdf" || len(refs) != 1 || refs[0].(map[string]any)["id"] != e.ID || !strings.Contains(text(res), "1 entry still name") {
		t.Fatalf("delete = %v %s", out, text(res))
	}
	a.fail(mcp.ToolDeleteAsset, map[string]any{"path": "docs/price-list.pdf"}, content.AssetNotFound)
}

func TestTheAssetToolsSayWhatToFix(t *testing.T) {
	t.Parallel()
	a := connectWithAssets(t, mcp.Options{})

	out := a.fail(mcp.ToolUploadAsset, map[string]any{"name": "photo.png", "content": b64("<html><script>x</script></html>")}, content.AssetTypeNotAllowed)
	if !strings.Contains(out["message"].(string), "a PNG image") || out["field"] != "file" {
		t.Errorf("fake image: %v", out)
	}
	out = a.fail(mcp.ToolUploadAsset, map[string]any{"name": "logo.svg", "content": b64("<svg/>")}, content.AssetTypeNotAllowed)
	if allowed, _ := out["allowed"].([]any); len(allowed) == 0 {
		t.Errorf("svg: %v", out)
	}
	for _, name := range []string{"../x.txt", "a/b.txt", `a\b.txt`, ".env", ".."} {
		a.fail(mcp.ToolUploadAsset, map[string]any{"name": name, "content": b64("x")}, content.AssetPathInvalid)
	}
	for _, dir := range []string{"../x", "/abs", ".git", "a/./b"} {
		a.fail(mcp.ToolUploadAsset, map[string]any{"dir": dir, "name": "a.txt", "content": b64("x")}, content.AssetPathInvalid)
		a.fail(mcp.ToolListAssets, map[string]any{"dir": dir}, content.AssetPathInvalid)
	}
	a.fail(mcp.ToolListAssets, map[string]any{"dir": "missing"}, content.AssetNotFound)
	a.fail(mcp.ToolDeleteAsset, map[string]any{"path": "../etc/passwd"}, content.AssetPathInvalid)
	a.fail(mcp.ToolDeleteAsset, map[string]any{}, mcp.CodeInvalidArguments)
	a.fail(mcp.ToolUploadAsset, map[string]any{"name": "a.txt", "content": "not base64!"}, mcp.CodeInvalidArguments)
	a.fail(mcp.ToolUploadAsset, map[string]any{"name": "a.txt"}, mcp.CodeInvalidArguments)
	out = a.fail(mcp.ToolUploadAsset, map[string]any{"name": "big.txt", "content": b64(strings.Repeat("x", mcp.MaxUploadBytes+1))}, content.AssetTooLarge)
	if out["max_bytes"] != float64(mcp.MaxUploadBytes) {
		t.Errorf("too large: %v", out)
	}
	// Exactly the cap is fine.
	a.ok(mcp.ToolUploadAsset, map[string]any{"name": "max.txt", "content": b64(strings.Repeat("x", mcp.MaxUploadBytes))})
}

func TestTheSitesOwnSizeLimitAppliesToAgents(t *testing.T) {
	t.Parallel()
	a := connectWithAssets(t, mcp.Options{}, laraveltest.Env(map[string]string{"SKRIVERI_ASSET_MAX_SIZE": "4"}))
	out := a.fail(mcp.ToolUploadAsset, map[string]any{"name": "a.txt", "content": b64("12345")}, content.AssetTooLarge)
	if out["max_bytes"] != float64(4) || !strings.Contains(out["message"].(string), "SKRIVERI_ASSET_MAX_SIZE") {
		t.Errorf("got %v", out)
	}
}

func TestAnUnusableAssetsDiskIsAProblem(t *testing.T) {
	t.Parallel()
	a := connectWithAssets(t, mcp.Options{}, laraveltest.Env(map[string]string{"SKRIVERI_ASSETS_DISK": "local"}))
	a.fail(mcp.ToolListAssets, map[string]any{}, content.AssetsUnavailable)
	a.fail(mcp.ToolUploadAsset, map[string]any{"name": "a.txt", "content": b64("x")}, content.AssetsUnavailable)
	out := a.ok(mcp.ToolContentProblems, map[string]any{})
	if out["count"] != float64(1) || !strings.Contains(text2(out), "no public URLs") {
		t.Fatalf("problems = %v", out)
	}
}

func text2(out map[string]any) string {
	return out["problems"].([]any)[0].(map[string]any)["message"].(string)
}

func TestReadOnlyAgentsCanOnlyListAssets(t *testing.T) {
	t.Parallel()
	a := connectWithAssets(t, mcp.Options{ReadOnly: true})
	a.ok(mcp.ToolListAssets, map[string]any{})
	for _, tool := range []string{mcp.ToolUploadAsset, mcp.ToolDeleteAsset, mcp.ToolSetAssetMetadata, mcp.ToolMoveAsset, mcp.ToolAssetVariant} {
		res, err := a.cs.CallTool(a.ctx, &sdk.CallToolParams{Name: tool, Arguments: map[string]any{"name": "a.txt", "content": b64("x"), "path": "a.txt"}})
		if err == nil && !res.IsError {
			t.Errorf("%s worked on a read-only server", tool)
		}
	}
	if !strings.Contains(a.cs.InitializeResult().Instructions, "list_assets") || strings.Contains(a.cs.InitializeResult().Instructions, "upload_asset") {
		t.Error("the read-only instructions are wrong about assets")
	}
}

func TestAnAgentEditsAssets(t *testing.T) {
	t.Parallel()
	a := connectWithAssets(t, mcp.Options{})
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 10, 8))); err != nil {
		t.Fatal(err)
	}
	a.ok(mcp.ToolUploadAsset, map[string]any{"name": "cover.png", "content": b64(buf.String())})
	a.fail(mcp.ToolSetAssetMetadata, map[string]any{"path": "cover.png", "alt": "Cover"}, mcp.CodeInvalidArguments)
	meta := a.ok(mcp.ToolSetAssetMetadata, map[string]any{"path": "cover.png", "alt": "Cover", "caption": ""})
	if meta["asset"].(map[string]any)["alt"] != "Cover" {
		t.Fatalf("metadata = %v", meta)
	}
	out := a.ok(mcp.ToolMoveAsset, map[string]any{"path": "cover.png", "to": "book.png"})
	if asset := out["asset"].(map[string]any); asset["path"] != "book.png" || asset["alt"] != "Cover" {
		t.Fatalf("moved = %v", asset)
	}
	resized := a.ok(mcp.ToolAssetVariant, map[string]any{"path": "book.png", "height": 4})
	if url, ok := resized["url"].(string); !ok || url == "" {
		t.Fatalf("variant = %v", resized)
	}
}

func TestListAssetsPagesAFolder(t *testing.T) {
	t.Parallel()
	a := connectWithAssets(t, mcp.Options{})
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		a.ok(mcp.ToolUploadAsset, map[string]any{"name": n, "content": b64("x")})
	}
	out := a.ok(mcp.ToolListAssets, map[string]any{})
	if out["total"] != float64(3) || len(out["assets"].([]any)) != 3 {
		t.Fatalf("unpaged = %v", out)
	}
	out = a.ok(mcp.ToolListAssets, map[string]any{"limit": 2, "offset": 1})
	if out["total"] != float64(3) || len(out["assets"].([]any)) != 2 || out["limit"] != float64(2) || out["offset"] != float64(1) {
		t.Fatalf("paged = %v", out)
	}
	res, _ := a.call(mcp.ToolListAssets, map[string]any{"limit": 2})
	if !strings.Contains(text(res), "3 files") || !strings.Contains(text(res), "Showing 2 from offset 0") {
		t.Errorf("paged text = %q", text(res))
	}
	out = a.ok(mcp.ToolListAssets, map[string]any{"offset": 9})
	if len(out["assets"].([]any)) != 0 || out["total"] != float64(3) {
		t.Fatalf("past the end = %v", out)
	}
}
