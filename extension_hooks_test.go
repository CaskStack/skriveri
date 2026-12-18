package skriveri_test

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/head"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// The tests of the hooks other than Authorizer use fakeShelves, a fake
// extension that partitions content into two "shelves": the default one
// (stored as "") and "b". It is not Skriveri Pro's sites: it has no
// sites.yaml, no localisation, and no permissions, and exists to show
// that the core calls each hook where docs/extensions.md says it does.

// fakeShelfKey is the context key of the shelf a call works in.
type fakeShelfKey struct{}

// fakeLockedKey marks a context that may not work in shelf b.
type fakeLockedKey struct{}

// fakeShelves implements every hook but Authorizer and PanelMiddleware.
type fakeShelves struct{}

func (fakeShelves) ExtensionName() string { return "fake-shelves" }

// shelf returns the shelf ctx works in.
func shelf(ctx context.Context) string {
	s, _ := ctx.Value(fakeShelfKey{}).(string)
	return s
}

// ScopeSite implements skriveri.SiteScoper: "" is the context's shelf,
// "b" and "main" ("") name one, anything else is unknown.
func (f fakeShelves) ScopeSite(ctx context.Context, site string) (string, error) {
	switch site {
	case content.AllSites:
		if err := f.AllowSite(ctx, "b"); err != nil {
			return "", err
		}
		return site, nil
	case "":
		site = shelf(ctx)
	case "main":
		site = ""
	case "b":
	default:
		return "", &content.ConfigError{Kind: "shelf", Handle: site, Err: os.ErrNotExist}
	}

	return site, f.AllowSite(ctx, site)
}

// AllowSite implements skriveri.SiteScoper: a locked context may not work
// in shelf b.
func (fakeShelves) AllowSite(ctx context.Context, site string) error {
	if site == "b" && ctx.Value(fakeLockedKey{}) != nil {
		return &skriveri.ForbiddenError{Permission: "use shelf b", Site: "b", Action: "access"}
	}

	return nil
}

// InSite implements skriveri.SiteScoper.
func (fakeShelves) InSite(ctx context.Context, site string) context.Context {
	return context.WithValue(ctx, fakeShelfKey{}, site)
}

// CheckEntry implements skriveri.EntryChecker: a new entry goes on the
// context's shelf, the slug "nope" is refused, and a new blog post's
// summary is filled in.
func (fakeShelves) CheckEntry(ctx context.Context, check *skriveri.EntryCheck) error {
	if check.Entry.Slug == "nope" {
		check.Fail(content.FieldError{Field: "slug", Rule: "fake", Message: `the slug "nope" is refused by the fake`})
	}
	if check.Previous == nil {
		if check.Entry.Site == "" {
			check.Entry.Site = shelf(ctx)
		}
		if check.Collection.Handle == "blog" {
			check.Entry.Data["summary"] = "checked"
		}
	}

	return nil
}

// PlaceGlobal implements skriveri.GlobalPlacer: in shelf b, the site set
// inherits from the default shelf, and the footer cannot be saved.
func (fakeShelves) PlaceGlobal(_ context.Context, set *content.GlobalSet, site string) skriveri.GlobalPlace {
	if site != "b" {
		return skriveri.GlobalPlace{Site: site}
	}
	if set.Handle == "footer" {
		return skriveri.GlobalPlace{Site: "", Refuse: []content.FieldError{{Field: "shelf", Rule: "fake", Message: "the footer is not on shelf b"}}}
	}

	return skriveri.GlobalPlace{Site: "b", Inherit: true, From: ""}
}

// PresentEntry implements skriveri.EntryPresenter.
func (fakeShelves) PresentEntry(_ context.Context, surface string, e *content.Entry, out map[string]any) {
	out["shelf"] = surface + ":" + e.Site
}

// PresentGlobal implements skriveri.GlobalPresenter.
func (fakeShelves) PresentGlobal(_ context.Context, surface string, g *skriveri.Global, out map[string]any) {
	out["shelf"] = surface + ":" + g.Site
}

// PanelRoutes implements skriveri.PanelRoutes: GET
// /cp/shelf/{collection}/{entry} answers with the entry's shelf.
func (fakeShelves) PanelRoutes(panel *routing.Router) {
	panel.Get("/shelf/{collection}/{entry}", func(r *web.Request) *web.Response {
		cms := skriveri.From(r)
		_, e, res := cms.PanelEntry(r)
		if res != nil {
			return res
		}
		return web.JSON(map[string]any{"id": e.ID, "shelf": e.Site})
	}).Name("shelf.show")
}

// PanelShare implements skriveri.PanelSharer: the switcher, and nav
// without the pages in shelf b.
func (fakeShelves) PanelShare(r *web.Request, props inertia.Props) error {
	props["switcher"] = map[string]any{"label": "Shelf", "current": shelf(r), "options": []map[string]any{}}

	return nil
}

// PanelPage implements skriveri.PanelPager: an entry's page lists a
// version, and ?away redirects.
func (fakeShelves) PanelPage(r *web.Request, page *skriveri.PanelPage) (*web.Response, error) {
	if r.URL.Query().Has("away") {
		return web.Redirect("/elsewhere"), nil
	}
	if page.Component == "Entries/Edit" && page.Entry != nil {
		page.Props["versions"] = map[string]any{"title": "Shelves", "items": []map[string]any{{"key": "main", "title": "Main", "status": "published", "current": true, "url": "/cp"}}}
	}
	if page.Component == "Globals/Edit" && page.Global != nil {
		page.Props["details"] = []map[string]any{{"label": "Shelf", "value": page.Global.Set.Handle}}
	}

	return nil, nil
}

// CommandFlags implements skriveri.CommandFlagger: --shelf on
// skriveri:entries.
func (f fakeShelves) CommandFlags(command string, flags *flag.FlagSet) func(ctx context.Context) (context.Context, error) {
	if command != "skriveri:entries" {
		return nil
	}
	name := flags.String("shelf", "", "Work on this shelf")

	return func(ctx context.Context) (context.Context, error) {
		if *name == "" {
			return ctx, nil
		}
		site, err := f.ScopeSite(ctx, *name)
		if err != nil {
			return ctx, err
		}
		return f.InSite(ctx, site), nil
	}
}

// MCPContext implements skriveri.MCPExtender: calls work on shelf b.
func (fakeShelves) MCPContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, fakeShelfKey{}, "b")
}

// MCPExtension implements skriveri.MCPExtender: a tool, instructions,
// and a wrapper that marks list_entries' results.
func (fakeShelves) MCPExtension(context.Context) mcp.Extension {
	return mcp.Extension{
		Instructions: "The fake shelves are on.",
		Tools: []mcp.Tool{{
			Tool: &sdk.Tool{Name: "fake_shelf", Description: "Say which shelf the call is on.", InputSchema: mcp.ObjectSchema(nil)},
			Handler: func(ctx context.Context, _ json.RawMessage) (*sdk.CallToolResult, error) {
				return mcp.Success("On shelf "+shelf(ctx)+".", map[string]any{"shelf": shelf(ctx)}), nil
			},
		}},
		Wrap: func(tool *sdk.Tool, h mcp.Handler) mcp.Handler {
			if tool.Name != mcp.ToolListEntries {
				return h
			}
			mcp.AddProp(tool, "marker", mcp.Prop("string", "A marker to echo."))
			return func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
				var marker string
				rest, _, err := mcp.TakeArg(raw, "marker", &marker)
				if err != nil {
					return nil, err
				}
				res, err := h(ctx, rest)
				if err != nil || res.IsError {
					return res, err
				}
				return mcp.Restructure(res, func(s map[string]any) { s["marker"] = marker }), nil
			}
		},
	}
}

// ExtensionProblems implements skriveri.ProblemReporter.
func (fakeShelves) ExtensionProblems(context.Context) []skriveri.Problem {
	return []skriveri.Problem{{Path: "shelves.yaml", Message: "the fake shelves have a problem", Kind: skriveri.ProblemInvalid}}
}

// Export implements skriveri.Exporter.
func (fakeShelves) Export(_ context.Context, dir string) (skriveri.ExportResult, error) {
	path := filepath.Join(dir, "shelves.txt")
	if err := os.WriteFile(path, []byte("main\nb\n"), 0o644); err != nil {
		return skriveri.ExportResult{}, err
	}

	return skriveri.ExportResult{JSON: map[string]any{"shelves_path": path}, Lines: []string{"Exported the shelves."}}, nil
}

// PublicRoutes implements skriveri.PublicRouter: the default shelf at
// "/", and shelf b, with only the blog, under "/b".
func (f fakeShelves) PublicRoutes(route *routing.Router, register func(route *routing.Router, name string, collection func(*content.Collection) bool)) {
	register(route, "", nil)
	b := route.Prefix("/b").Middleware(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
		return next(r.WithContext(f.InSite(r.Context(), "b")))
	}))
	register(b, "b.", func(col *content.Collection) bool { return col.Handle == "blog" })
}

// PublicURL implements skriveri.PublicURLer: shelf b's pages are under
// "/b", and its pages collection has none.
func (fakeShelves) PublicURL(_ context.Context, site string, col *content.Collection, path string) string {
	if site != "b" {
		return path
	}
	if col != nil && col.Handle == "pages" {
		return ""
	}

	return "/b" + path
}

// PublicEntry implements skriveri.PublicPager.
func (fakeShelves) PublicEntry(r *web.Request, e *skriveri.SiteEntry, page *skriveri.PublicEntryPage) error {
	if page.Head {
		head.Merge(r, head.Head{Robots: "noindex, shelf-" + shelf(r)})
	}
	if page.Props != nil {
		page.Props["shelf"] = shelf(r)
	}

	return nil
}

// shelvesSite is a site with the blog, the pages, and the globals, and
// fakeShelves installed.
func shelvesSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeGlobals(t, dir)
	client, cms := newExtendedCMS(t, dir, []skriveri.Extension{fakeShelves{}}, nil, append([]laraveltest.Option{local}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

func TestASiteScoperScopesTheServiceLayer(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := shelvesSite(t, driver...)
		main := s.post(t, "hello", "Hello", content.StatusPublished)
		b := context.WithValue(s.ctx(), fakeShelfKey{}, "b")
		onB, err := s.cms.SaveEntry(b, &content.Entry{Collection: "blog", Slug: "hello", Data: map[string]any{"title": "Hei"}})
		if err != nil || onB.Site != "b" {
			t.Fatalf("saving on shelf b: %+v, %v", onB, err)
		}
		if list, _ := s.cms.Entries(s.ctx(), content.NewQuery("blog")); len(list) != 1 || list[0].ID != main.ID {
			t.Errorf("the default shelf's entries = %v", list)
		}
		if list, _ := s.cms.Entries(b, content.NewQuery("blog")); len(list) != 1 || list[0].ID != onB.ID {
			t.Errorf("shelf b's entries = %v", list)
		}
		if list, _ := s.cms.Entries(s.ctx(), content.NewQuery("blog").WithSite(content.AllSites)); len(list) != 2 {
			t.Errorf("every shelf's entries = %v", list)
		}
		if _, err := s.cms.Entries(s.ctx(), content.NewQuery("blog").WithSite("zz")); err == nil {
			t.Error("an unknown shelf was accepted")
		}
		// AllowSite guards an entry found by ID in another shelf.
		locked := context.WithValue(s.ctx(), fakeLockedKey{}, true)
		wantForbidden(t, "a locked context reads shelf b", errOf(s.cms.Entry(locked, onB.ID)), "use shelf b")
		wantAllowed(t, "a locked context reads the default shelf", errOf(s.cms.Entry(locked, main.ID)))
		wantForbidden(t, "a locked context lists every shelf", errOf(s.cms.Entries(locked, content.NewQuery("blog").WithSite(content.AllSites))), "use shelf b")
	})
}

func errOf[T any](_ T, err error) error { return err }

func errOf3[T, U any](_ T, _ U, err error) error { return err }

func TestASiteScoperGuardsTheRevisionsOfADeletedEntry(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeGlobals(t, dir)
		writeRevisionsOn(t, dir, nil)
		env := laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "revisions")})
		client, cms := newExtendedCMS(t, dir, []skriveri.Extension{fakeShelves{}}, nil, append([]laraveltest.Option{local, env}, driver...)...)
		s := &site{Client: client, cms: cms, dir: dir}
		b := context.WithValue(s.ctx(), fakeShelfKey{}, "b")
		onB, err := s.cms.SaveEntry(b, &content.Entry{Collection: "blog", Slug: "hei", Data: map[string]any{"title": "Hei"}})
		if err != nil || onB.Site != "b" {
			t.Fatalf("saving on shelf b: %+v, %v", onB, err)
		}
		subject := content.EntrySubject("blog", onB.ID)
		locked := context.WithValue(s.ctx(), fakeLockedKey{}, true)
		list, _, err := s.cms.Revisions(b, subject, skriveri.RevisionOptions{})
		if err != nil || len(list) == 0 {
			t.Fatalf("shelf b's revisions: %v, %v", list, err)
		}
		revID := list[0].ID
		wantForbidden(t, "a locked context lists a live entry's revisions", errOf3(s.cms.Revisions(locked, subject, skriveri.RevisionOptions{})), "use shelf b")

		if err := s.cms.DeleteEntry(b, onB.ID); err != nil {
			t.Fatal(err)
		}
		wantForbidden(t, "a locked context lists a deleted entry's revisions", errOf3(s.cms.Revisions(locked, subject, skriveri.RevisionOptions{})), "use shelf b")
		wantForbidden(t, "a locked context reads a deleted entry's revision", errOf(s.cms.Revision(locked, revID)), "use shelf b")
		wantForbidden(t, "a locked context restores a deleted entry", errOf(s.cms.RestoreRevision(locked, revID)), "use shelf b")
		wantAllowed(t, "shelf b lists its deleted entry's revisions", errOf3(s.cms.Revisions(b, subject, skriveri.RevisionOptions{})))
		wantAllowed(t, "shelf b reads its deleted entry's revision", errOf(s.cms.Revision(b, revID)))
		// An entry with neither an entry nor a revision has nothing to guard.
		wantAllowed(t, "a locked context lists an unknown entry's revisions", errOf3(s.cms.Revisions(locked, content.EntrySubject("blog", "01HZZZZZZZZZZZZZZZZZZZZZZZ"), skriveri.RevisionOptions{})))
	})
}

func TestAnEntryCheckerChecksAndAdjustsSaves(t *testing.T) {
	t.Parallel()
	s := shelvesSite(t)
	_, err := s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Slug: "nope", Data: map[string]any{"title": "Nope"}})
	if err == nil || !strings.Contains(err.Error(), `the slug "nope" is refused by the fake`) {
		t.Errorf("saving a refused slug: %v", err)
	}
	e := s.post(t, "fine", "Fine", "")
	if e.Data["summary"] != "checked" {
		t.Errorf("the checker's change was not saved: %v", e.Data)
	}
	e.Data["summary"] = "mine"
	again, err := s.cms.SaveEntry(s.ctx(), e)
	if err != nil || again.Data["summary"] != "mine" {
		t.Errorf("updating: %v, %v", again, err)
	}
}

func TestAGlobalPlacerDecidesWhereValuesAre(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := shelvesSite(t, driver...)
		if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"site_name": "Acme", "tagline": "Hello"}); err != nil {
			t.Fatal(err)
		}
		b := context.WithValue(s.ctx(), fakeShelfKey{}, "b")
		g, err := s.cms.SaveGlobal(b, "site", map[string]any{"tagline": "Hei"})
		if err != nil {
			t.Fatal(err)
		}
		if g.Site != "b" || g.Data["tagline"] != "Hei" || g.Data["site_name"] != "Acme" || len(g.Inherited) != 1 || g.Inherited[0] != "site_name" {
			t.Errorf("shelf b's values: %+v", g)
		}
		if def, _ := s.cms.Global(s.ctx(), "site"); def.Data["tagline"] != "Hello" {
			t.Errorf("the default shelf's values changed: %v", def.Data)
		}
		_, err = s.cms.SaveGlobal(b, "footer", map[string]any{"title": "Bunn"})
		if err == nil || !strings.Contains(err.Error(), "the footer is not on shelf b") {
			t.Errorf("saving a refused place: %v", err)
		}
	})
}

func TestPresentersAddToEverySurface(t *testing.T) {
	t.Parallel()
	s := shelvesSite(t, mcpOn)
	e := s.post(t, "hello", "Hello", content.StatusPublished)
	if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"site_name": "Acme"}); err != nil {
		t.Fatal(err)
	}

	// The API: --json and the MCP tools.
	if got := decode[map[string]any](t, s.Command("skriveri:entry --json "+e.ID).AssertSuccessful()); got["shelf"] != "api:" {
		t.Errorf("entry --json = %v", got)
	}
	if got := decode[map[string]any](t, s.Command("skriveri:global --json site").AssertSuccessful()); got["shelf"] != "api:" {
		t.Errorf("global --json = %v", got)
	}
	got, isErr := mcpCall(t, s, "get_entry", map[string]any{"id": e.ID})
	if isErr || got["entry"].(map[string]any)["shelf"] != "api:" {
		t.Errorf("get_entry = %v", got)
	}
	// The console's table shows what the presenters add on it.
	s.Command("skriveri:entry " + e.ID).AssertSuccessful().AssertOutputContains("console:")
	// The panel.
	asInertia(s.Client).Get("/cp/collections/blog/"+e.ID).AssertOK().AssertProp("entry.shelf", "panel:")
	asInertia(s.Client).Get("/cp/globals/site").AssertOK().AssertProp("global.shelf", "panel:")
}

func TestThePanelHooks(t *testing.T) {
	t.Parallel()
	s := shelvesSite(t)
	e := s.post(t, "hello", "Hello", content.StatusPublished)
	asInertia(s.Client).Get("/cp").AssertOK().AssertProp("switcher.label", "Shelf")
	asInertia(s.Client).Get("/cp/collections/blog/"+e.ID).AssertOK().
		AssertProp("versions.title", "Shelves").
		AssertProp("versions.items.0.key", "main")
	asInertia(s.Client).Get("/cp/globals/site").AssertOK().AssertProp("details.0.value", "site")
	s.Client.WithoutRedirects().Get("/cp/collections/blog/" + e.ID + "?away=1").AssertRedirect("/elsewhere")
	asJSON(s.Client).Get("/cp/shelf/blog/"+e.ID).AssertOK().AssertJSONPath("id", e.ID).AssertJSONPath("shelf", "")
	asJSON(s.Client).Get("/cp/shelf/blog/01HZZZZZZZZZZZZZZZZZZZZZZZ").AssertNotFound()
}

func TestTheConsoleHooks(t *testing.T) {
	t.Parallel()
	s := shelvesSite(t)
	s.post(t, "hello", "Hello", "")
	b := context.WithValue(s.ctx(), fakeShelfKey{}, "b")
	if _, err := s.cms.SaveEntry(b, &content.Entry{Collection: "blog", Slug: "hei", Data: map[string]any{"title": "Hei"}}); err != nil {
		t.Fatal(err)
	}
	list := decode[[]map[string]any](t, s.Command("skriveri:entries --json --shelf=b blog").AssertSuccessful())
	if len(list) != 1 || list[0]["slug"] != "hei" {
		t.Errorf("entries --shelf=b = %v", list)
	}
	if list := decode[[]map[string]any](t, s.Command("skriveri:entries --json blog").AssertSuccessful()); len(list) != 1 || list[0]["slug"] != "hello" {
		t.Errorf("entries = %v", list)
	}
	// A flag's error fails the command as the command's own would.
	s.Command("skriveri:entries --json --shelf=zz blog").AssertExitCode(1).AssertOutputContains(`"error"`)
	// Only the command the flagger names takes the flag.
	s.Command("skriveri:entry --shelf=b blog hello").AssertExitCode(2)

	// The problems.
	found := false
	for _, p := range s.cms.Problems(s.ctx()) {
		found = found || p.Message == "the fake shelves have a problem"
	}
	if !found {
		t.Errorf("Problems = %v", s.cms.Problems(s.ctx()))
	}

	// The export.
	out := filepath.Join(t.TempDir(), "export")
	got := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:export", "--json", out}).AssertSuccessful())
	if got["shelves_path"] != filepath.Join(out, "shelves.txt") || got["entries"] != float64(2) {
		t.Errorf("export --json = %v", got)
	}
	s.CommandArgs([]string{"skriveri:export", filepath.Join(t.TempDir(), "again")}).AssertSuccessful().AssertErrorOutputContains("Exported the shelves.")
}

func TestTheMCPHooks(t *testing.T) {
	t.Parallel()
	s := shelvesSite(t, mcpOn)
	b := context.WithValue(s.ctx(), fakeShelfKey{}, "b")
	if _, err := s.cms.SaveEntry(b, &content.Entry{Collection: "blog", Slug: "hei", Data: map[string]any{"title": "Hei"}}); err != nil {
		t.Fatal(err)
	}
	s.post(t, "hello", "Hello", "")
	if got, isErr := mcpCall(t, s, "fake_shelf", map[string]any{}); isErr || got["shelf"] != "b" {
		t.Errorf("fake_shelf = %v", got)
	}
	// MCPContext puts every call on shelf b; the wrapper takes its own
	// argument out and adds to the result.
	got, isErr := mcpCall(t, s, "list_entries", map[string]any{"collection": "blog", "marker": "m1"})
	if isErr || got["marker"] != "m1" || got["total"] != float64(1) || got["entries"].([]any)[0].(map[string]any)["slug"] != "hei" {
		t.Errorf("list_entries = %v", got)
	}
	res := rpc(s.Client.WithHeader("Mcp-Protocol-Version", "2025-06-18"), mcpToken, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`).AssertOK()
	if !strings.Contains(res.Body, "The fake shelves are on.") {
		t.Errorf("the instructions lack the extension's: %s", res.Body)
	}
}

func TestThePublicSiteHooks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	cms := skriveri.New()
	cms.Extend(fakeShelves{})
	t.Cleanup(func() { _ = cms.Close() })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    siteViews(),
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			cms.Routes(route)
			route.Get("/page/blog/{slug}", skriveri.ShowPage("blog", "Blog/Show")).Name("page.show")
		}},
	}, laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false", "APP_NAME": "Acme"}), inertiaSite)
	s := &site{Client: client, cms: cms, dir: dir}
	dated(s, t, "hello", "Hello", content.StatusPublished, day, nil)
	b := context.WithValue(s.ctx(), fakeShelfKey{}, "b")
	hei, err := cms.SaveEntry(b, &content.Entry{Collection: "blog", Slug: "hei", Status: content.StatusPublished, Date: day, Data: map[string]any{"title": "Hei"}})
	if err != nil {
		t.Fatal(err)
	}
	about, err := cms.SaveEntry(b, &content.Entry{Collection: "pages", Slug: "about", Status: content.StatusPublished, Data: map[string]any{"title": "About"}})
	if err != nil {
		t.Fatal(err)
	}

	// PublicRouter: each shelf's routes, with their names.
	s.Get("/blog/hello").AssertOK().AssertSeeHTML(`<p class="url">/blog/hello</p>`).AssertSeeHTML(`<meta name="robots" content="noindex, shelf-">`)
	s.Get("/b/blog/hei").AssertOK().AssertSeeHTML(`<p class="url">/b/blog/hei</p>`).AssertSeeHTML(`<meta name="robots" content="noindex, shelf-b">`)
	s.Get("/b/blog/hello").AssertNotFound()
	s.Get("/b/pages/about").AssertNotFound()
	if u := s.Route("skriveri.site.b.blog.show", "slug", "hei"); u != "http://localhost/b/blog/hei" {
		t.Errorf("the route skriveri.site.b.blog.show: %q", u)
	}
	// PublicURLer: an entry's URL is under its shelf, or none.
	if u, _ := cms.EntryURL(s.ctx(), hei); u != "/b/blog/hei" {
		t.Errorf("EntryURL(hei) = %q", u)
	}
	if u, _ := cms.EntryURL(s.ctx(), about); u != "" {
		t.Errorf("EntryURL(about) = %q", u)
	}
	// PublicPager: an Inertia page's props.
	asInertia(s.Client).Get("/page/blog/hello").AssertOK().AssertProp("shelf", "").AssertProp("entry.shelf", "public:")
}

func TestOnlyOneExtensionMayScopeSites(t *testing.T) {
	t.Parallel()
	type other struct{ fakeShelves }
	cms := skriveri.New()
	cms.Extend(fakeShelves{}, other{})
	_, err := laravel.New(laravel.Options{Packages: []laravel.Package{cms}})
	if err == nil || !strings.Contains(err.Error(), "only one may be") {
		t.Errorf("two SiteScopers: %v", err)
	}
}
