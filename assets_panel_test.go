package skriveri_test

import (
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	disks "go.laravel.com/storage"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// assetSite is a site whose public disk is a fake: an empty temporary
// directory that the application still serves at /storage.
func assetSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()

	return assetSiteWith(t, nil, with...)
}

// assetSiteWith is assetSite with extensions installed.
func assetSiteWith(t *testing.T, exts []skriveri.Extension, with ...laraveltest.Option) *site {
	t.Helper()

	return newSiteWith(t, exts, append([]laraveltest.Option{laraveltest.FakeDisk("public")}, with...)...)
}

// asJSON makes a client send what the panel's fetch calls send.
func asJSON(c *laraveltest.Client) *laraveltest.Client {
	return c.WithHeader("Accept", "application/json")
}

// pngFile returns a 3×2 PNG image to upload as field files[].
func pngFile(name string) webtest.File {
	f := webtest.FakeImage("files[]", "x.png", 3, 2)
	f.Name = name
	return f
}

// file returns a file to upload as field files[].
func file(name, data string) webtest.File {
	return webtest.File{Field: "files[]", Name: name, Content: []byte(data)}
}

const pdfData = "%PDF-1.4\n%fake\n"

func upload(s *site, dir string, files ...webtest.File) *webtest.Response {
	return asJSON(s.Client).Upload("/cp/assets", url.Values{"dir": {dir}}, files...)
}

func TestTheAssetsPageListsAFolder(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	upload(s, "", pngFile("Cover Photo.PNG"), file("Notes.txt", "hello")).AssertCreated().
		AssertJSONPath("assets.0.path", "cover-photo.png").
		AssertJSONPath("assets.0.name", "cover-photo.png").
		AssertJSONPath("assets.0.dir", "").
		AssertJSONPath("assets.0.mime", "image/png").
		AssertJSONPath("assets.0.kind", "image").
		AssertJSONPath("assets.0.width", 3).
		AssertJSONPath("assets.0.height", 2).
		AssertJSONPath("assets.1.path", "notes.txt").
		AssertJSONPath("assets.1.kind", "document").
		AssertJSONPath("assets.1.size", 5).
		AssertJSONMissingPath("assets.1.width")
	s.Disk("public").AssertExists("assets/cover-photo.png").AssertContents("assets/notes.txt", "hello")
	asJSON(s.Client).PostJSON("/cp/assets/folders", map[string]any{"dir": "", "name": "Images"}).AssertCreated().
		AssertJSON(map[string]any{"folder": map[string]any{"name": "images", "path": "images"}})
	upload(s, "images/2024", pngFile("a.png")).AssertCreated().AssertJSONPath("assets.0.path", "images/2024/a.png")

	s.Get("/cp/assets").
		AssertOK().
		AssertInertia("Assets/Index").
		AssertProp("dir", "").
		AssertProp("breadcrumbs", []map[string]any{{"name": "Assets", "dir": ""}}).
		AssertProp("folders", []map[string]any{{"name": "images", "path": "images"}}).
		AssertProp("assets.0.name", "cover-photo.png").
		AssertProp("assets.1.name", "notes.txt").
		AssertProp("available", true).
		AssertPropMissing("problem").
		AssertProp("upload.max_bytes", 16<<20).
		AssertProp("upload.max_files", 10).
		AssertProp("upload.extensions.0", "jpg").
		AssertProp("nav.assets.url", "/cp/assets")
	s.Get("/cp/assets?dir=images/2024").
		AssertOK().
		AssertProp("breadcrumbs", []map[string]any{{"name": "Assets", "dir": ""}, {"name": "images", "dir": "images"}, {"name": "2024", "dir": "images/2024"}}).
		AssertProp("assets.0.path", "images/2024/a.png")

	// The picker's listing is the same, as JSON.
	asJSON(s.Client).Get("/cp/assets/browse?dir=images").
		AssertOK().
		AssertJSONPath("dir", "images").
		AssertJSONPath("folders.0.path", "images/2024").
		AssertJSONPath("available", true)

	// The URL serves the file.
	url := s.Get("/cp/assets/browse").JSON[map[string]any]()["assets"].([]any)[0].(map[string]any)["url"].(string)
	if !strings.HasSuffix(url, "/storage/assets/cover-photo.png") {
		t.Fatalf("url = %q", url)
	}
	s.Get("/storage/assets/cover-photo.png").AssertOK().AssertHeader("Content-Type", "image/png")
}

func TestTheAssetsPageRefusesAnUnknownOrInvalidFolder(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	s.Get("/cp/assets?dir=nope").AssertNotFound()
	asJSON(s.Client).Get("/cp/assets/browse?dir=nope").AssertNotFound().AssertJSONPath("code", content.AssetNotFound)
	for _, dir := range []string{"../etc", "/abs", `a\b`, "./a", "a/../b", ".hidden", "a/.git", "a//b"} {
		s.Get("/cp/assets?dir=" + url.QueryEscape(dir)).AssertNotFound()
		asJSON(s.Client).Get("/cp/assets/browse?dir="+url.QueryEscape(dir)).AssertNotFound().AssertJSONPath("code", content.AssetPathInvalid)
		res := upload(s, dir, file("a.txt", "x")).AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
		assertErrors(t, res, map[string]string{"dir": "That folder isn't a valid asset folder."})
	}
}

func TestAnUploadStoresNothingUnlessEveryFilePasses(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	res := upload(s, "", pngFile("good.png"), file("evil.png", "<html><script>alert(1)</script></html>"), file("tool.exe", "MZ"), file("ok.txt", "x")).
		AssertUnprocessable().
		AssertJSONPath("code", content.AssetTypeNotAllowed).
		AssertJSONPath("message", "2 of 4 files can't be uploaded, so nothing was uploaded.")
	assertErrors(t, res, map[string]string{
		"files.1": "evil.png doesn't look like a PNG image. Upload the original file.",
		"files.2": "tool.exe is not a type you can upload. Allowed: jpg, jpeg, png, gif, webp, avif, pdf, txt, csv, md, mp3, wav, ogg, m4a, mp4, webm, mov, zip, doc, docx, xls, xlsx, ppt, pptx.",
	})
	s.Disk("public").AssertMissing("assets/good.png").AssertMissing("assets/ok.txt").AssertMissing("assets/evil.png")
}

// assertErrors checks that a JSON error response's errors are exactly
// want, one message per key.
func assertErrors(t *testing.T, res *webtest.Response, want map[string]string) {
	t.Helper()
	body := res.JSON[struct {
		Errors map[string][]string `json:"errors"`
	}]()
	if len(body.Errors) != len(want) {
		t.Errorf("errors = %v, want %v", body.Errors, want)
	}
	for k, msg := range want {
		if got := body.Errors[k]; len(got) != 1 || got[0] != msg {
			t.Errorf("errors[%q] = %q, want %q", k, got, msg)
		}
	}
}

func TestUploadedNamesAreMadeSafeAndNeverOverwrite(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	upload(s, "", file("Café Menu.PDF", pdfData), file("café menu.pdf", pdfData)).AssertCreated().
		AssertJSONPath("assets.0.path", "cafe-menu.pdf").
		AssertJSONPath("assets.1.path", "cafe-menu-2.pdf")
	upload(s, "", file("CAFE MENU.pdf", pdfData)).AssertCreated().AssertJSONPath("assets.0.path", "cafe-menu-3.pdf")
	upload(s, "", file("日本.txt", "x"), file("Hello, World!.txt", "y")).AssertCreated().
		AssertJSONPath("assets.0.path", "file.txt").
		AssertJSONPath("assets.1.path", "hello-world.txt")
	// A folder's name is taken too.
	asJSON(s.Client).PostJSON("/cp/assets/folders", map[string]any{"dir": "", "name": "notes.txt"}).AssertCreated().
		AssertJSONPath("folder.name", "notes.txt")
	upload(s, "", file("notes.txt", "z")).AssertCreated().AssertJSONPath("assets.0.path", "notes-2.txt")
	s.Disk("public").AssertContents("assets/cafe-menu.pdf", pdfData).AssertContents("assets/file.txt", "x")
}

func TestUploadsMustBeAnAllowedType(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	for _, f := range []webtest.File{
		file("logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		file("page.html", "<html></html>"),
		file("app.js", "alert(1)"),
		file("noext", "x"),
	} {
		res := upload(s, "", f).AssertUnprocessable().AssertJSONPath("code", content.AssetTypeNotAllowed)
		assertErrors(t, res, map[string]string{"files.0": f.Name + " is not a type you can upload. Allowed: jpg, jpeg, png, gif, webp, avif, pdf, txt, csv, md, mp3, wav, ogg, m4a, mp4, webm, mov, zip, doc, docx, xls, xlsx, ppt, pptx."})
	}
	// The content must match images, PDFs, audio, and video.
	for name, data := range map[string]string{
		"a.jpg": "<html>", "a.gif": "GIF00", "a.pdf": "not a pdf", "a.mp4": "<html>", "a.mp3": "<html>", "a.webp": "RIFF0000WAVE",
	} {
		upload(s, "", file(name, data)).AssertUnprocessable().AssertJSONPath("code", content.AssetTypeNotAllowed)
	}
	upload(s, "", file("none.png", "")).AssertUnprocessable()

	// A name is one segment: dot segments and leading dots are refused, not
	// folded into a safe name. (The framework keeps only the base name of
	// an uploaded file, so a separator never reaches the handler; the
	// service refuses one, as TestTheAssetServiceRefusesUnsafePaths shows.)
	for _, name := range []string{".env", "..hidden.txt", ".."} {
		res := upload(s, "", file("ok.txt", "x"), file(name, "x")).AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
		assertErrors(t, res, map[string]string{"files.1": name + " isn't a valid file name. Rename it without slashes or a leading dot, such as photo.jpg."})
	}
	s.Disk("public").AssertMissing("assets/ok.txt").AssertMissing("assets/env")
	upload(s, "").AssertUnprocessable().AssertJSONPath("code", "invalid_arguments")
	s.Disk("public").AssertMissing("assets/logo.svg").AssertMissing("assets/a.jpg")
}

func TestAnUploadOverTheSizeLimitIsRefused(t *testing.T) {
	t.Parallel()
	s := assetSite(t, laraveltest.Env(map[string]string{"SKRIVERI_ASSET_MAX_SIZE": "1024"}))
	big := strings.Repeat("x", 1025)
	res := upload(s, "", file("small.txt", "ok"), file("big.txt", big)).
		AssertStatus(413).
		AssertJSONPath("code", content.AssetTooLarge).
		AssertJSONPath("message", "1 of 2 files can't be uploaded, so nothing was uploaded.")
	assertErrors(t, res, map[string]string{"files.1": "big.txt is larger than 1 KiB, the most a file may be."})
	s.Disk("public").AssertMissing("assets/small.txt")
	upload(s, "", file("exact.txt", strings.Repeat("x", 1024))).AssertCreated()

	// A request over the route's limit is refused before the handler
	// runs, as JSON without a code.
	huge := strings.Repeat("x", 12<<10+1<<20)
	upload(s, "", file("huge.txt", huge)).AssertStatus(413).AssertJSONMissingPath("code").AssertJSONPathWhere("message", func(m string) bool { return m != "" })
}

func TestAssetFoldersAreCreatedAndDeleted(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	api := asJSON(s.Client)
	api.PostJSON("/cp/assets/folders", map[string]any{"dir": "", "name": "Summer Photos"}).AssertCreated().
		AssertJSON(map[string]any{"folder": map[string]any{"name": "summer-photos", "path": "summer-photos"}})
	api.PostJSON("/cp/assets/folders", map[string]any{"dir": "", "name": "summer photos"}).AssertCreated().
		AssertJSONPath("folder.path", "summer-photos-2")
	api.PostJSON("/cp/assets/folders", map[string]any{"dir": "summer-photos", "name": "2024"}).AssertCreated().
		AssertJSONPath("folder.path", "summer-photos/2024")
	for _, name := range []string{"../x", "a/b", `a\b`, ".", "..", ".hidden", "x/.."} {
		res := api.PostJSON("/cp/assets/folders", map[string]any{"dir": "", "name": name}).AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
		assertErrors(t, res, map[string]string{"name": "Use a single folder name, without slashes or a leading dot, such as photos or 2024."})
	}
	api.Get("/cp/assets/browse").AssertOK().AssertJSONPath("folders.0.name", "summer-photos").AssertJSONCount("folders", 2)
	for _, name := range []string{"", "!!!", "日本"} {
		res := api.PostJSON("/cp/assets/folders", map[string]any{"dir": "", "name": name}).AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
		assertErrors(t, res, map[string]string{"name": "Use a folder name with letters or digits, such as photos or 2024."})
	}
	api.PostJSON("/cp/assets/folders", map[string]any{"dir": "../x", "name": "a"}).AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)

	// A folder that holds anything can't be deleted.
	api.Delete("/cp/assets/folders?path=summer-photos").AssertConflict().
		AssertJSON(map[string]any{"code": content.FolderNotEmpty, "message": `The folder "summer-photos" isn't empty. Delete what's in it first.`})
	upload(s, "summer-photos/2024", file("a.txt", "x")).AssertCreated()
	api.Delete("/cp/assets/folders?path=summer-photos/2024").AssertConflict()
	api.Delete("/cp/assets?path=summer-photos/2024/a.txt").AssertOK().AssertJSON(map[string]any{"deleted": "summer-photos/2024/a.txt"})
	// Hidden files, such as .gitkeep, don't count, and go with the folder.
	if err := disks.Use("public").Put(s.ctx(), "assets/summer-photos/2024/.gitkeep", nil); err != nil {
		t.Fatal(err)
	}
	api.Delete("/cp/assets/folders?path=summer-photos/2024").AssertOK().AssertJSON(map[string]any{"deleted": "summer-photos/2024"})
	api.Delete("/cp/assets/folders?path=summer-photos/2024").AssertNotFound().AssertJSONPath("code", content.AssetNotFound)
	api.Delete("/cp/assets/folders?path=").AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
	api.Delete("/cp/assets/folders?path=../x").AssertUnprocessable()
	api.Get("/cp/assets/browse?dir=summer-photos").AssertOK().AssertJSONPath("folders", []any{})
}

func TestAssetsAreDeletedAndLookedUp(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	api := asJSON(s.Client)
	upload(s, "images", pngFile("a.png")).AssertCreated()

	got := api.Get("/cp/assets/lookup?path=images/a.png&path=images/missing.png&path=../etc/passwd").JSON[map[string]map[string]any]()["assets"]
	if got["images/a.png"] == nil || got["images/missing.png"] != nil || got["../etc/passwd"] != nil || len(got) != 3 {
		t.Fatalf("lookup = %v", got)
	}
	api.Get("/cp/assets/lookup").AssertOK().AssertJSON(map[string]any{"assets": map[string]any{}})

	api.Delete("/cp/assets?path=images/a.png").AssertOK().AssertJSON(map[string]any{"deleted": "images/a.png"})
	s.Disk("public").AssertMissing("assets/images/a.png")
	api.Delete("/cp/assets?path=images/a.png").AssertNotFound().
		AssertJSON(map[string]any{"code": content.AssetNotFound, "message": `The asset "images/a.png" doesn't exist.`})
	for _, p := range []string{"", "../a.png", "/etc/passwd", `images\a.png`, "images/./a.png", ".env", "images/.secret"} {
		api.Delete("/cp/assets?path="+url.QueryEscape(p)).AssertUnprocessable().AssertJSONPath("code", content.AssetPathInvalid)
	}
	// A folder isn't an asset.
	api.Delete("/cp/assets?path=images").AssertNotFound()
}

func TestTheAssetEndpointsAreBehindTheGate(t *testing.T) {
	t.Parallel()
	s := newSite(t, laraveltest.FakeDisk("public"), laraveltest.Env(map[string]string{"APP_ENV": "production", "APP_URL": "http://example.com"}))
	api := asJSON(s.Client)
	s.Get("/cp/assets").AssertForbidden()
	api.Get("/cp/assets/browse").AssertForbidden()
	api.Get("/cp/assets/lookup?path=a.png").AssertForbidden()
	api.Get("/cp/assets/references?path=a.png").AssertForbidden()
	api.Get("/cp/assets/thumbnail?path=a.png").AssertForbidden()
	api.PostJSON("/cp/assets/metadata", map[string]any{"path": "a.png", "alt": "", "caption": ""}).AssertForbidden()
	api.PostJSON("/cp/assets/move", map[string]any{"from": "a.png", "to": "b.png"}).AssertForbidden()
	upload(s, "", file("a.txt", "x")).AssertForbidden()
	api.PostJSON("/cp/assets/folders", map[string]any{"name": "a"}).AssertForbidden()
	api.Delete("/cp/assets?path=a.txt").AssertForbidden()
	api.Delete("/cp/assets/folders?path=a").AssertForbidden()
	s.Disk("public").AssertMissing("assets/a.txt")
}

func TestTheAssetEndpointsNeedTheCSRFTokenWithoutSecFetchSite(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	browser := asJSON(s.Client).WithHeader("Sec-Fetch-Site", "cross-site")
	browser.Upload("/cp/assets", nil, file("a.txt", "x")).AssertForbidden().AssertHeader("X-CSRF-Error", "token-mismatch").AssertJSONMissingPath("code")

	// The panel's root view carries the token for fetch.
	page := s.Get("/cp/assets").AssertOK()
	token := metaContent(t, page, "csrf-token")
	browser.WithHeader("X-CSRF-TOKEN", token).Upload("/cp/assets", nil, file("a.txt", "x")).AssertCreated()
}

// metaContent returns the content of the page's meta tag with a name.
func metaContent(t *testing.T, res *webtest.Response, name string) string {
	t.Helper()
	body := res.Body
	marker := `<meta name="` + name + `" content="`
	i := strings.Index(body, marker)
	if i < 0 {
		t.Fatalf("no meta %s in the page", name)
	}
	rest := body[i+len(marker):]
	token := rest[:strings.IndexByte(rest, '"')]
	if token == "" {
		t.Fatalf("meta %s is empty", name)
	}

	return token
}

func TestAnAssetsDiskWithoutPublicURLsIsUnavailable(t *testing.T) {
	t.Parallel()
	s := newSite(t, laraveltest.FakeDisk("local"), laraveltest.Env(map[string]string{"SKRIVERI_ASSETS_DISK": "local"}))
	api := asJSON(s.Client)
	s.Get("/cp/assets").AssertOK().
		AssertProp("available", false).
		AssertProp("assets", []any{})
	if p := s.Get("/cp/assets").Prop[string]("problem"); !strings.Contains(p, `"local"`) || !strings.Contains(p, "no public URLs") {
		t.Errorf("problem = %q", p)
	}
	api.Get("/cp/assets/browse").AssertOK().AssertJSONPath("available", false)
	upload(s, "", file("a.txt", "x")).AssertServiceUnavailable().AssertJSONPath("code", content.AssetsUnavailable)
	api.PostJSON("/cp/assets/folders", map[string]any{"name": "a"}).AssertServiceUnavailable()
	api.Get("/cp/assets/lookup?path=a.txt").AssertServiceUnavailable()
	api.Delete("/cp/assets?path=a.txt").AssertServiceUnavailable()
	s.Disk("local").AssertMissing("assets/a.txt")

	// doctor and the dashboard say so.
	s.Command("skriveri:doctor").AssertFailed().AssertOutputContains("no public URLs")
	s.Get("/cp").AssertOK().AssertProp("problems.0.path", "storage disk local, directory assets").AssertProp("problems.0.kind", "unreadable")
}

func TestAnUnknownAssetsDiskIsUnavailable(t *testing.T) {
	t.Parallel()
	s := newSite(t, laraveltest.Env(map[string]string{"SKRIVERI_ASSETS_DISK": "media"}))
	s.Command("skriveri:doctor --json").AssertFailed().AssertOutputContains(`there is no storage disk named \"media\"`)
	asJSON(s.Client).Get("/cp/assets/browse").AssertOK().AssertJSONPath("available", false)
}

func TestAssetDetailsAndMovesInPanel(t *testing.T) {
	t.Parallel()
	s := assetSite(t)
	upload(s, "", pngFile("lake.png")).AssertCreated()
	api := asJSON(s.Client)
	api.Get("/cp/assets/thumbnail?path=lake.png").AssertOK().
		AssertJSONPathWhere("url", func(u string) bool { return u != "" })
	api.PostJSON("/cp/assets/metadata", map[string]any{"path": "lake.png", "alt": "Mountain lake", "caption": "June"}).
		AssertOK().AssertJSONPath("asset.alt", "Mountain lake").AssertJSONPath("asset.caption", "June")
	api.PostJSON("/cp/assets/metadata", map[string]any{"path": "lake.png", "alt": ""}).AssertStatus(400)
	api.PostJSON("/cp/assets/move", map[string]any{"from": "lake.png", "to": "shore.png"}).
		AssertOK().AssertJSONPath("asset.path", "shore.png").AssertJSONPath("asset.caption", "June")
	api.Get("/cp/assets/browse").AssertOK().AssertJSONPath("assets.0.alt", "Mountain lake")
	api.PostJSON("/cp/assets/metadata", map[string]any{"path": "shore.png", "alt": "", "caption": ""}).
		AssertOK().AssertJSONPath("asset.alt", "").AssertJSONPath("asset.caption", "")
}
