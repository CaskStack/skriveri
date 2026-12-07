package skriveri_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/storagetest"
)

// globalRoles is the roles.yaml of the globals tests.
const globalRoles = `viewer:
  permissions: [view site globals]
editor:
  permissions: [edit site globals, view entries]
everything:
  permissions: [edit globals]
blogger:
  permissions: [edit blog entries]
`

// writeGlobals adds the site global set, with the site blueprint, and a
// footer set with no blueprint file of its own (it uses page), to a
// content directory.
func writeGlobals(t *testing.T, dir string) {
	t.Helper()
	if err := content.SaveBlueprint(filepath.Join(dir, "blueprints", "site.yaml"), storagetest.SiteBlueprint()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "globals/site.yaml", "title: Site settings\n")
	writeFile(t, dir, "globals/footer.yaml", "title: Footer\nblueprint: page\n")
}

// globalSite is a site with the globals and their roles, whose Config.User
// reads the user's roles from the X-Roles header, as panelSite's does.
func globalSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeGlobals(t, dir)
	writeFile(t, dir, "roles.yaml", globalRoles)
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			roles := r.Header.Get("X-Roles")
			return skriveri.User{ID: "u1", Name: "Ada", Roles: strings.Split(roles, ","), Super: roles == "super"}, nil
		}
	}, append([]laraveltest.Option{local, laraveltest.FakeDisk("public")}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

func TestAGlobalSetWithoutValuesReadsAsEmpty(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)
		sets, err := s.cms.Globals(s.ctx())
		if err != nil || len(sets) != 2 || sets[0].Handle != "footer" || sets[1].Handle != "site" {
			t.Fatalf("Globals = %v, %v", sets, err)
		}
		g, err := s.cms.Global(s.ctx(), "site")
		if err != nil {
			t.Fatal(err)
		}
		if g.Data == nil || len(g.Data) != 0 || !g.UpdatedAt.IsZero() || g.Title() != "Site settings" || g.Blueprint.Handle != "site" {
			t.Errorf("Global(site) = %+v", g)
		}
		if _, err := s.cms.Global(s.ctx(), "nope"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Global(nope) = %v, want not found", err)
		}
		schema, err := s.cms.GlobalSchema(s.ctx(), "site")
		if err != nil || schema["title"] == nil || schema["properties"].(map[string]any)["site_name"] == nil {
			t.Errorf("GlobalSchema = %v, %v", schema, err)
		}
	})
}

func TestSaveGlobalValidatesAndReportsEveryProblem(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)
		ctx := s.ctx()

		_, err := s.cms.SaveGlobal(ctx, "site", map[string]any{
			"site_name":      "",
			"theme":          "neon",
			"posts_per_page": "many",
			"unknown":        "x",
		})
		var verr *content.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("SaveGlobal = %v, want a validation error", err)
		}
		if verr.Global != "site" || verr.Blueprint != "site" || !strings.Contains(err.Error(), `global set "site"`) {
			t.Errorf("the error names %q/%q: %v", verr.Global, verr.Blueprint, err)
		}
		fields := map[string]string{}
		for _, fe := range verr.Errors {
			fields[fe.Field] = fe.Rule
		}
		for _, f := range []string{"site_name", "theme", "posts_per_page", "unknown"} {
			if fields[f] == "" {
				t.Errorf("no problem reported for %s: %v", f, verr.Errors)
			}
		}
		if fields["site_name"] != "required" {
			t.Errorf("site_name rule = %q, want required", fields["site_name"])
		}

		// Valid values are normalised and stored; empty ones are dropped.
		g, err := s.cms.SaveGlobal(ctx, "site", map[string]any{
			"site_name": "Skriveri", "launched_on": "2024-05-01", "posts_per_page": 10, "tagline": "", "socials": []any{},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := g.Data["launched_on"].(time.Time); !ok || g.Data["posts_per_page"] != int64(10) || g.UpdatedAt.IsZero() {
			t.Errorf("saved = %#v", g.Data)
		}
		if _, ok := g.Data["tagline"]; ok {
			t.Errorf("an empty value was stored: %#v", g.Data)
		}

		// An unchanged save changes nothing.
		s.Travel(time.Hour)
		again, err := s.cms.SaveGlobal(ctx, "site", map[string]any{"site_name": "Skriveri", "launched_on": "2024-05-01", "posts_per_page": 10})
		if err != nil || !again.UpdatedAt.Equal(g.UpdatedAt) {
			t.Errorf("an unchanged save moved UpdatedAt from %v to %v (%v)", g.UpdatedAt, again.UpdatedAt, err)
		}

		// UpdateGlobal changes only what it names; nil clears.
		u, err := s.cms.UpdateGlobal(ctx, "site", map[string]any{"tagline": "Hello", "posts_per_page": nil})
		if err != nil {
			t.Fatal(err)
		}
		if u.Data["site_name"] != "Skriveri" || u.Data["tagline"] != "Hello" || u.Data["posts_per_page"] != nil {
			t.Errorf("UpdateGlobal = %#v", u.Data)
		}
		if _, err := s.cms.UpdateGlobal(ctx, "site", map[string]any{"site_name": nil}); !errors.As(err, &verr) {
			t.Errorf("clearing a required field = %v, want a validation error", err)
		}
		if _, err := s.cms.SaveGlobal(ctx, "nope", map[string]any{}); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("SaveGlobal(nope) = %v, want not found", err)
		}
	})
}

func TestTheServiceChecksGlobalPermissions(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)
		values := map[string]any{"site_name": "Mine"}

		// viewer sees only the site set, and can't change it.
		sets, err := s.cms.Globals(s.as("viewer"))
		if err != nil || len(sets) != 1 || sets[0].Handle != "site" {
			t.Errorf("viewer's Globals = %v, %v", sets, err)
		}
		if _, err := s.cms.Global(s.as("viewer"), "site"); err != nil {
			t.Errorf("viewer can't view site: %v", err)
		}
		_, err = s.cms.Global(s.as("viewer"), "footer")
		wantForbidden(t, "viewing footer", err, "view footer globals")
		_, err = s.cms.SaveGlobal(s.as("viewer"), "site", values)
		wantForbidden(t, "saving as viewer", err, "edit site globals")
		// The permission is checked before the values: invalid values are
		// still forbidden.
		_, err = s.cms.SaveGlobal(s.as("blogger"), "site", map[string]any{"site_name": ""})
		wantForbidden(t, "saving as blogger", err, "edit site globals")
		_, err = s.cms.UpdateGlobal(s.as("viewer"), "site", values)
		wantForbidden(t, "updating as viewer", err, "edit site globals")
		err = s.cms.CreateGlobal(s.as("everything"), &content.GlobalSet{Handle: "new"}, &content.Blueprint{Handle: "new"})
		wantForbidden(t, "creating as everything", err, "super")

		if _, err := s.cms.SaveGlobal(s.as("editor"), "site", values); err != nil {
			t.Errorf("editor can't save site: %v", err)
		}
		if _, err := s.cms.SaveGlobal(s.as("everything"), "footer", map[string]any{"title": "Foot"}); err != nil {
			t.Errorf("edit globals can't save footer: %v", err)
		}

		// The permissions command and the roles check know globals.
		perms, err := s.cms.Permissions(s.ctx())
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"view globals", "edit globals", "view site globals", "edit footer globals"} {
			if !strings.Contains("|"+strings.Join(perms, "|")+"|", "|"+want+"|") {
				t.Errorf("Permissions lacks %q: %v", want, perms)
			}
		}
		err = s.cms.SaveRole(s.ctx(), &content.Role{Handle: "bad", Permissions: []string{"edit nope globals"}})
		var cerr *content.ConfigError
		if !errors.As(err, &cerr) || !strings.Contains(err.Error(), `no global set "nope"`) {
			t.Errorf("saving a role for a missing set = %v", err)
		}
	})
}

func TestCreateGlobalNeverOverwrites(t *testing.T) {
	t.Parallel()
	s := globalSite(t)
	ctx := s.ctx()
	bp := &content.Blueprint{Handle: "social", Fields: []content.Field{{Handle: "mastodon", Type: "text"}}}
	if err := s.cms.CreateGlobal(ctx, &content.GlobalSet{Handle: "social", Title: "Social"}, bp); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, filepath.Join(s.dir, "globals", "social.yaml")); got != "title: Social\n" {
		t.Errorf("definition = %q", got)
	}
	if err := s.cms.CreateGlobal(ctx, &content.GlobalSet{Handle: "social"}, bp); !errors.Is(err, skriveri.ErrExists) {
		t.Errorf("creating it again = %v, want ErrExists", err)
	}
	if err := s.cms.CreateGlobal(ctx, &content.GlobalSet{Handle: "brand", Blueprint: "page"}, &content.Blueprint{Handle: "page"}); !errors.Is(err, skriveri.ErrExists) {
		t.Errorf("creating over an existing blueprint = %v, want ErrExists", err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func TestThePanelEditsAGlobalSet(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)
		post := s.post(t, "hello", "Hello", content.StatusPublished)
		if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"site_name": "Before", "featured": []any{post.ID}, "launched_on": "2024-05-01"}); err != nil {
			t.Fatal(err)
		}

		asInertia(s.with("super")).Get("/cp/globals/site").
			AssertOK().
			AssertInertia("Globals/Edit").
			AssertProp("global.handle", "site").
			AssertProp("global.title", "Site settings").
			AssertProp("global.blueprint", "site").
			AssertProp("blueprint.fields.0.handle", "site_name").
			AssertProp("blueprint.fields.10.config.collection", "blog").
			AssertProp("values.site_name", "Before").
			AssertProp("values.launched_on", "2024-05-01").
			AssertProp("options.entries.featured.selected."+post.ID+".title", "Hello").
			AssertProp("nav.globals", []map[string]string{{"handle": "footer", "title": "Footer"}, {"handle": "site", "title": "Site settings"}}).
			AssertProp("can.globals.site", map[string]bool{"view": true, "edit": true})

		// A save replaces the values.
		asInertia(s.with("editor")).PutJSON("/cp/globals/site", map[string]any{"data": map[string]any{
			"site_name": "After", "footer": "Made with **care**.", "featured": []any{post.ID}, "launched_on": "2024-05-01", "maintenance": nil,
		}}).AssertOK()
		g, err := s.cms.Global(s.ctx(), "site")
		if err != nil || g.Data["site_name"] != "After" || g.Data["footer"] != "Made with **care**." {
			t.Fatalf("after the save: %+v, %v", g, err)
		}

		// Validation errors are worded for people: a JSON client gets a
		// 422, and an Inertia visit goes back with them.
		asJSON(s.with("editor")).PutJSON("/cp/globals/site", map[string]any{"data": map[string]any{"site_name": strings.Repeat("x", 81), "theme": "neon"}}).
			AssertUnprocessable().
			AssertInvalid("data.site_name", "data.theme").
			AssertInvalidMessage("data.site_name", "Must be 80 characters or fewer.").
			AssertInvalidMessage("data.theme", "Choose one of: light, dark.")
		s.with("editor").PutBody("/cp/globals/site", "application/json", []byte("not json")).AssertBadRequest()

		// read-only without edit, forbidden without view, 404 for no set.
		asInertia(s.with("viewer")).Get("/cp/globals/site").
			AssertOK().
			AssertProp("can.globals.site", map[string]bool{"view": true, "edit": false}).
			AssertProp("nav.globals", []map[string]string{{"handle": "site", "title": "Site settings"}})
		asInertia(s.with("viewer")).PutJSON("/cp/globals/site", map[string]any{"data": map[string]any{"site_name": "No"}}).
			AssertForbidden().AssertProp("permission", "edit site globals")
		asInertia(s.with("viewer")).Get("/cp/globals/footer").AssertForbidden().AssertProp("permission", "view footer globals")
		asJSON(s.with("blogger")).PutJSON("/cp/globals/site", map[string]any{"data": map[string]any{}}).
			AssertForbidden().AssertJSONPath("permission", "edit site globals")
		s.with("super").Get("/cp/globals/nope").AssertNotFound()
		s.with("super").PutJSON("/cp/globals/nope", map[string]any{"data": map[string]any{}}).AssertNotFound()
		if g, _ := s.cms.Global(s.ctx(), "site"); g.Data["site_name"] != "After" {
			t.Errorf("a refused save changed the values: %v", g.Data)
		}
	})
}

func TestThePanelWordsGlobalValidationForPeople(t *testing.T) {
	t.Parallel()
	s := globalSite(t)
	asJSON(s.with("super")).PutJSON("/cp/globals/site", map[string]any{"data": map[string]any{"posts_per_page": "many", "socials": []any{"myspace"}}}).
		AssertUnprocessable().
		AssertInvalid("data.site_name", "data.posts_per_page", "data.socials").
		AssertInvalidMessage("data.site_name", "required")
}

// globalViews are the site views of the globals tests.
func globalViews() map[string]string {
	return map[string]string{
		"layout.html": `{{$site := skriveriGlobal "site"}}<title>{{$site.Get "site_name"}}</title>
{{if $site.Has "tagline"}}<p class="tagline">{{$site.Get "tagline"}}</p>{{end}}
{{if $site.Has "missing"}}<p>never</p>{{end}}
<footer>{{$site.HTML "footer"}}</footer>
<p class="escaped">{{$site.HTML "site_name"}}</p>
{{with $site.Asset "logo"}}<img class="logo" src="{{.URL}}" alt="">{{end}}
{{range $site.Related "featured"}}<a class="featured" href="{{.URL}}">{{.Title}}</a>{{end}}
<p class="again">{{(skriveriGlobal "site").Title}}</p>`,
		"missing.html": `{{skriveriGlobal "nope"}}`,
	}
}

func TestTheSiteReadsGlobals(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeGlobals(t, dir)
		views := siteViews()
		for name, text := range globalViews() {
			views["globals-"+name] = &fstest.MapFile{Data: []byte(text)}
		}
		cms := skriveri.New()
		t.Cleanup(func() { _ = cms.Close() })
		client := laraveltest.New(t, laravel.Options{
			Packages: []laravel.Package{cms},
			Views:    views,
			Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
				route.View("/", "globals-layout", nil)
				route.View("/missing", "globals-missing", nil)
			}},
		}, append([]laraveltest.Option{laraveltest.Env(map[string]string{
			"SKRIVERI_CONTENT_PATH": dir,
			"SKRIVERI_WATCH":        "false",
		}), laraveltest.FakeDisk("public")}, driver...)...)
		s := &site{Client: client, cms: cms, dir: dir}

		// Before any values are saved, the layout still renders.
		s.Get("/").AssertOK().AssertSee("<title></title>").AssertDontSee("never")

		published := s.post(t, "hello", "Hello", content.StatusPublished)
		draft := s.post(t, "draft", "Draft", content.StatusDraft)
		if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{
			"site_name": "Acme & Co",
			"tagline":   "Hello there",
			"footer":    "Made with **care**. <script>x</script>",
			"logo":      []any{"brand/logo.png"},
			"featured":  []any{draft.ID, published.ID},
		}); err != nil {
			t.Fatal(err)
		}
		s.Get("/").AssertOK().
			AssertSee("<title>Acme &amp; Co</title>").
			AssertSee(`<p class="tagline">Hello there</p>`).
			AssertSee("<footer><p>Made with <strong>care</strong>.").
			AssertDontSee("<script>x</script>").
			AssertSee(`<p class="escaped">Acme &amp; Co</p>`).
			AssertSee(`/storage/assets/brand/logo.png" alt="">`).
			AssertSee(`<a class="featured" href="/blog/hello">Hello</a>`).
			AssertDontSee(">Draft<").
			AssertSee(`<p class="again">Site settings</p>`)

		// A change shows on the next render.
		if _, err := s.cms.UpdateGlobal(s.ctx(), "site", map[string]any{"footer": "Now *new*."}); err != nil {
			t.Fatal(err)
		}
		s.Get("/").AssertOK().AssertSee("<footer><p>Now <em>new</em>.</p>")

		s.Get("/missing").AssertServerError()
	})
}

func TestTheGlobalsCommands(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)

		list := decode[[]map[string]any](t, s.Command("skriveri:globals --json").AssertSuccessful())
		if len(list) != 2 || list[1]["handle"] != "site" || list[1]["title"] != "Site settings" || list[1]["blueprint"] != "site" || list[1]["updated_at"] != nil {
			t.Fatalf("skriveri:globals --json = %v", list)
		}
		s.Command("skriveri:globals").AssertSuccessful().AssertOutputContains("Site settings").AssertOutputContains("never")

		// skriveri:global:set reads YAML and JSON, keeps text as text,
		// and validates.
		s.Command(`skriveri:global:set site site_name 2024`).AssertSuccessful()
		s.Command(`skriveri:global:set site posts_per_page 12`).AssertSuccessful()
		s.Command(`skriveri:global:set site socials ["github","mastodon"]`).AssertSuccessful()
		s.Command(`skriveri:global:set site maintenance true`).AssertSuccessful()
		got := decode[map[string]any](t, s.Command(`skriveri:global:set site launched_on 2024-05-01 --json`).AssertSuccessful())
		data := got["data"].(map[string]any)
		if data["site_name"] != "2024" || data["posts_per_page"] != float64(12) || data["launched_on"] != "2024-05-01" || data["maintenance"] != true ||
			!reflect.DeepEqual(data["socials"], []any{"github", "mastodon"}) || got["updated_at"] == nil {
			t.Errorf("after setting: %v", got)
		}
		s.Command(`skriveri:global:set site maintenance null`).AssertSuccessful()

		res := s.Command(`skriveri:global:set site theme neon --json`).AssertExitCode(1)
		failure := decode[map[string]map[string]any](t, res)["error"]
		if failure["code"] != "validation_failed" || len(failure["errors"].([]any)) != 1 {
			t.Errorf("an invalid value = %v", failure)
		}
		failure = decode[map[string]map[string]any](t, s.Command(`skriveri:global:set nope a b --json`).AssertExitCode(1))["error"]
		if failure["code"] != "global_not_found" || !reflect.DeepEqual(failure["globals"], []any{"footer", "site"}) {
			t.Errorf("an unknown set = %v", failure)
		}
		s.Command(`skriveri:global:set site site_name`).AssertExitCode(2).AssertErrorOutputContains("value argument is missing")
		s.Command(`skriveri:global:set site socials [unclosed --json`).AssertExitCode(2)

		shown := decode[map[string]any](t, s.Command("skriveri:global site --json").AssertSuccessful())
		if shown["handle"] != "site" || shown["data"].(map[string]any)["site_name"] != "2024" {
			t.Errorf("skriveri:global --json = %v", shown)
		}
		if _, ok := shown["data"].(map[string]any)["maintenance"]; ok {
			t.Errorf("null did not clear maintenance: %v", shown)
		}
		s.Command("skriveri:global site").AssertSuccessful().AssertOutputContains("posts_per_page").AssertOutputContains("2024")
		s.Command("skriveri:global footer").AssertSuccessful().AssertErrorOutputContains("no values yet")
		s.Command("skriveri:global").AssertExitCode(2)
	})
}

func TestTheMakeGlobalCommand(t *testing.T) {
	t.Parallel()
	s := globalSite(t)
	got := decode[map[string]any](t, s.Command("skriveri:make:global social --title=Social --json").AssertSuccessful())
	if got["global"].(map[string]any)["title"] != "Social" || got["blueprint"].(map[string]any)["handle"] != "social" {
		t.Errorf("skriveri:make:global --json = %v", got)
	}
	if def := readText(t, filepath.Join(s.dir, "globals", "social.yaml")); def != "title: Social\n" {
		t.Errorf("definition = %q", def)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "blueprints", "social.yaml")); err != nil {
		t.Errorf("no blueprint: %v", err)
	}
	failure := decode[map[string]map[string]any](t, s.Command("skriveri:make:global social --json").AssertExitCode(1))["error"]
	if failure["code"] != "exists" {
		t.Errorf("making it again = %v", failure)
	}
	s.Command("skriveri:make:global Bad!").AssertExitCode(2)
	s.Command("skriveri:global social").AssertSuccessful()
}

// globalMCPSite is a globals site whose MCP route acts with a role, and is
// read-only when readOnly is set.
func globalMCPSite(t *testing.T, role string, readOnly bool, with ...laraveltest.Option) *site {
	t.Helper()
	env := map[string]string{"SKRIVERI_MCP_ROLE": role}
	if readOnly {
		env["SKRIVERI_MCP_READONLY"] = "true"
	}

	return globalSite(t, append([]laraveltest.Option{mcpOn, laraveltest.Env(env)}, with...)...)
}

func TestTheGlobalsTools(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalMCPSite(t, "", false, driver...)

		out, isErr := mcpCall(t, s, "list_globals", nil)
		if isErr || len(out["globals"].([]any)) != 2 {
			t.Fatalf("list_globals = %v", out)
		}
		out, isErr = mcpCall(t, s, "get_global", map[string]any{"handle": "site"})
		if isErr || out["global"].(map[string]any)["handle"] != "site" || out["schema"].(map[string]any)["properties"] == nil ||
			len(out["global"].(map[string]any)["data"].(map[string]any)) != 0 || out["blueprint"].(map[string]any)["handle"] != "site" {
			t.Fatalf("get_global = %v", out)
		}

		// A partial update: only what is passed changes; null clears.
		if out, isErr = mcpCall(t, s, "update_global", map[string]any{"handle": "site", "data": map[string]any{"site_name": "Agents", "tagline": "Hi"}}); isErr {
			t.Fatalf("update_global = %v", out)
		}
		out, isErr = mcpCall(t, s, "update_global", map[string]any{"handle": "site", "data": map[string]any{"tagline": nil, "posts_per_page": 5}})
		data := out["global"].(map[string]any)["data"].(map[string]any)
		if isErr || data["site_name"] != "Agents" || data["posts_per_page"] != float64(5) || data["tagline"] != nil {
			t.Fatalf("after a partial update: %v", out)
		}

		// Every problem at once, naming the set; nothing changes.
		out, isErr = mcpCall(t, s, "update_global", map[string]any{"handle": "site", "data": map[string]any{"site_name": nil, "theme": "neon"}})
		if !isErr || out["code"] != "validation_failed" || out["global"] != "site" || len(out["errors"].([]any)) != 2 {
			t.Errorf("an invalid update = %v", out)
		}
		out, isErr = mcpCall(t, s, "get_global", map[string]any{"handle": "nope"})
		if !isErr || out["code"] != "global_not_found" || !reflect.DeepEqual(out["globals"], []any{"footer", "site"}) {
			t.Errorf("an unknown set = %v", out)
		}
		if out, isErr = mcpCall(t, s, "update_global", map[string]any{"handle": "site", "data": map[string]any{}}); !isErr || out["code"] != "invalid_arguments" {
			t.Errorf("an empty update = %v", out)
		}
		if g, _ := s.cms.Global(s.ctx(), "site"); g.Data["site_name"] != "Agents" {
			t.Errorf("a failed update changed the values: %v", g.Data)
		}
	})
}

func TestTheGlobalsToolsRespectTheRoleAndReadOnly(t *testing.T) {
	t.Parallel()
	viewer := globalMCPSite(t, "viewer", false)
	out, isErr := mcpCall(t, viewer, "list_globals", nil)
	if isErr || len(out["globals"].([]any)) != 1 {
		t.Errorf("viewer's list_globals = %v", out)
	}
	out, isErr = mcpCall(t, viewer, "update_global", map[string]any{"handle": "site", "data": map[string]any{"site_name": "No"}})
	if !isErr || out["code"] != "forbidden" || out["permission"] != "edit site globals" {
		t.Errorf("viewer's update_global = %v", out)
	}
	out, isErr = mcpCall(t, viewer, "get_global", map[string]any{"handle": "footer"})
	if !isErr || out["code"] != "forbidden" || out["permission"] != "view footer globals" {
		t.Errorf("viewer's get_global footer = %v", out)
	}

	readOnly := globalMCPSite(t, "", true)
	if out, isErr := mcpCall(t, readOnly, "get_global", map[string]any{"handle": "site"}); isErr {
		t.Errorf("read-only get_global = %v", out)
	}
	// A read-only server has no update_global: the call fails as a
	// protocol error, not a tool result.
	if out, isErr := mcpCall(t, readOnly, "update_global", map[string]any{"handle": "site", "data": map[string]any{"site_name": "No"}}); !isErr && out != nil {
		t.Errorf("a read-only server has update_global: %v", out)
	}
	if g, _ := readOnly.cms.Global(readOnly.ctx(), "site"); len(g.Data) != 0 {
		t.Errorf("a read-only server changed the values: %v", g.Data)
	}
}

func TestDoctorReportsGlobalProblems(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)
		writeFile(t, s.dir, "globals/brand.yaml", "title: Brand\n")
		writeFile(t, s.dir, "roles.yaml", globalRoles+"ghost:\n  permissions: [view nope globals]\n")
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		if r, ok := st.(interface{ Reload() error }); ok {
			if err := r.Reload(); err != nil {
				t.Fatal(err)
			}
		}
		// Values that break the blueprint, as a hand edit or an older
		// blueprint leaves them, are stored through the repository.
		if err := st.Globals().Save(s.ctx(), &content.GlobalValues{Handle: "site", Data: map[string]any{"theme": "neon"}}); err != nil {
			t.Fatal(err)
		}

		problems := decode[[]skriveri.Problem](t, s.Command("skriveri:doctor --json").AssertExitCode(1))
		var messages []string
		for _, p := range problems {
			messages = append(messages, p.Kind+" "+p.Path+": "+p.Message)
		}
		all := strings.Join(messages, "\n")
		for _, want := range []string{
			`global set "brand" uses blueprint "brand", which does not exist`,
			`invalid ` + map[bool]string{true: "database, table " + database.GlobalsTable + ", global set site", false: filepath.Join(s.dir, "globals", "site", "values.yaml")}[len(driver) > 0],
			`global set "site" (blueprint "site") is invalid: 2 problems`,
			`no global set "nope"`,
		} {
			if !strings.Contains(all, want) {
				t.Errorf("doctor does not report %q:\n%s", want, all)
			}
		}
	})
}

func TestExportAndImportCarryGlobals(t *testing.T) {
	t.Parallel()
	files := globalSite(t)
	post := files.post(t, "hello", "Hello", content.StatusPublished)
	if _, err := files.cms.SaveGlobal(files.ctx(), "site", map[string]any{
		"site_name": "Files", "footer": "Line one.\n\nLine two.", "launched_on": "2024-05-01", "featured": []any{post.ID}, "posts_per_page": 9007199254740993,
	}); err != nil {
		t.Fatal(err)
	}
	valuesFile := filepath.Join(files.dir, "globals", "site", "values.yaml")
	original := readText(t, valuesFile)

	// Into the database.
	client, cms := newCMS(t, files.dir, nil, onDatabase()...)
	db := &site{Client: client, cms: cms, dir: files.dir}
	if g, _ := cms.Global(db.ctx(), "site"); len(g.Data) != 0 {
		t.Fatalf("the database starts with values %v", g.Data)
	}
	report := decode[map[string]any](t, db.Command("skriveri:import "+files.dir+" --json").AssertSuccessful())
	if report["globals"] != float64(1) {
		t.Errorf("import report = %v", report)
	}
	db.AssertDatabaseCount(database.GlobalsTable, 1)
	g, err := cms.Global(db.ctx(), "site")
	if err != nil || g.Data["site_name"] != "Files" || g.Data["posts_per_page"] != int64(9007199254740993) {
		t.Fatalf("imported values = %+v, %v", g, err)
	}

	// And out again, byte for byte.
	out := t.TempDir()
	exported := decode[map[string]any](t, db.Command("skriveri:export "+out+" --json").AssertSuccessful())
	if exported["globals"] != float64(1) {
		t.Errorf("export report = %v", exported)
	}
	if got := readText(t, filepath.Join(out, "globals", "site", "values.yaml")); got != original {
		t.Errorf("exported values file:\n%s\nwant:\n%s", got, original)
	}
	if got := readText(t, filepath.Join(out, "globals", "footer.yaml")); got != "title: Footer\nblueprint: page\n" {
		t.Errorf("exported definition = %q", got)
	}
}
