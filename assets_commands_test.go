package skriveri_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestTheAssetCommands(t *testing.T) {
	t.Parallel()
	s := assetSite(t, laraveltest.Env(map[string]string{"APP_URL": "https://example.test"}))
	src := filepath.Join(t.TempDir(), "Cover Photo.pdf")
	if err := os.WriteFile(src, []byte(pdfData), 0o644); err != nil {
		t.Fatal(err)
	}

	s.Command("skriveri:assets").AssertSuccessful().AssertErrorOutputContains("no assets here yet")
	added := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:asset:add", "--json", "--to=docs/2024", src}).AssertSuccessful())
	if added["path"] != "docs/2024/cover-photo.pdf" || added["kind"] != "document" || added["url"] != "https://example.test/storage/assets/docs/2024/cover-photo.pdf" {
		t.Fatalf("added = %v", added)
	}
	s.CommandArgs([]string{"skriveri:asset:add", "--to=docs/2024", "--name=Menu.PDF", src}).AssertSuccessful().AssertErrorOutputContains("docs/2024/menu.pdf")
	s.CommandArgs([]string{"skriveri:asset:add", "--to=docs/2024", src}).AssertSuccessful().AssertErrorOutputContains("docs/2024/cover-photo-2.pdf")
	s.Disk("public").AssertContents("assets/docs/2024/cover-photo.pdf", pdfData)

	listing := decode[map[string]any](t, s.Command("skriveri:assets --json").AssertSuccessful())
	if listing["dir"] != "" || len(listing["folders"].([]any)) != 1 || len(listing["assets"].([]any)) != 0 {
		t.Fatalf("listing = %v", listing)
	}
	listing = decode[map[string]any](t, s.Command("skriveri:assets --json docs/2024").AssertSuccessful())
	if got := listing["assets"].([]any); len(got) != 3 || got[0].(map[string]any)["name"] != "cover-photo-2.pdf" {
		t.Fatalf("assets = %v", got)
	}
	s.Command("skriveri:assets docs/2024").AssertSuccessful().AssertOutputContains("menu.pdf").AssertOutputContains("https://example.test/storage/assets/docs/2024/menu.pdf")

	// Errors are JSON with the asset codes.
	errorOf := func(res *laraveltest.CommandResult) map[string]any {
		t.Helper()
		return decode[map[string]map[string]any](t, res)["error"]
	}
	if e := errorOf(s.Command("skriveri:assets --json nope").AssertExitCode(1)); e["code"] != content.AssetNotFound {
		t.Errorf("unknown folder: %v", e)
	}
	if e := errorOf(s.Command("skriveri:assets --json ../etc").AssertExitCode(1)); e["code"] != content.AssetPathInvalid || e["field"] != "dir" {
		t.Errorf("invalid folder: %v", e)
	}
	if e := errorOf(s.CommandArgs([]string{"skriveri:asset:add", "--json", "--name=../evil.pdf", src}).AssertExitCode(1)); e["code"] != content.AssetPathInvalid || e["field"] != "file" {
		t.Errorf("a name with a path: %v", e)
	}
	html := filepath.Join(t.TempDir(), "evil.png")
	if err := os.WriteFile(html, []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if e := errorOf(s.CommandArgs([]string{"skriveri:asset:add", "--json", html}).AssertExitCode(1)); e["code"] != content.AssetTypeNotAllowed || !strings.Contains(e["message"].(string), "PNG image") {
		t.Errorf("a fake image: %v", e)
	}
	if e := errorOf(s.Command("skriveri:asset:add --json").AssertExitCode(2)); e["code"] != "invalid_arguments" {
		t.Errorf("no file: %v", e)
	}
	if e := errorOf(s.Command("skriveri:asset:add --json missing.pdf").AssertExitCode(2)); e["code"] != "invalid_arguments" {
		t.Errorf("a missing file: %v", e)
	}

	// Deleting names the entries that still use the asset.
	post := s.save(t, &content.Entry{Collection: "blog", Slug: "menu", Data: map[string]any{"title": "Menu", "images": []any{"docs/2024/menu.pdf"}}})
	deleted := decode[map[string]any](t, s.Command("skriveri:asset:delete --json docs/2024/menu.pdf").AssertSuccessful())
	refs := deleted["references"].([]any)
	if deleted["deleted"] != "docs/2024/menu.pdf" || len(refs) != 1 || refs[0].(map[string]any)["id"] != post.ID {
		t.Fatalf("deleted = %v", deleted)
	}
	s.Disk("public").AssertMissing("assets/docs/2024/menu.pdf")
	s.Command("skriveri:asset:delete docs/2024/cover-photo.pdf").AssertSuccessful().AssertErrorOutputContains("Deleted docs/2024/cover-photo.pdf")
	if e := errorOf(s.Command("skriveri:asset:delete --json docs/2024/menu.pdf").AssertExitCode(1)); e["code"] != content.AssetNotFound {
		t.Errorf("deleting twice: %v", e)
	}
	if e := errorOf(s.Command("skriveri:asset:delete --json .env").AssertExitCode(1)); e["code"] != content.AssetPathInvalid {
		t.Errorf("a dot-file: %v", e)
	}
}
