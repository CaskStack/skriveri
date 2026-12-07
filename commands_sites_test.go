package skriveri_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

// sitesRoles is the roles.yaml of the multi-site command and MCP tests.
const sitesRoles = `editor:
  permissions: [view entries, create entries, edit entries, edit site globals]
translator:
  permissions: [view entries, create entries, edit entries, access no site]
`

// sitesInstall is a site with twoSites, the blog and the site global set
// in both, and sitesRoles, set up before the application starts, so its
// MCP route serves the sites tools.
func sitesInstall(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeGlobals(t, dir)
	writeFile(t, dir, "sites.yaml", twoSites)
	writeFile(t, dir, "collections/blog.yaml", "title: Blog\ndated: true\nroute: /blog/{slug}\nsites: [en, \"no\"]\n")
	writeFile(t, dir, "globals/site.yaml", "title: Site settings\nsites: [en, \"no\"]\n")
	writeFile(t, dir, "roles.yaml", sitesRoles)
	client, cms := newCMS(t, dir, nil, append([]laraveltest.Option{local, mcpOn, laraveltest.FakeDisk("public"), tempRevisions(t)}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

// commandError returns the error object of a command's --json output.
func commandError(t *testing.T, res *laraveltest.CommandResult) map[string]any {
	t.Helper()
	return decode[map[string]map[string]any](t, res)["error"]
}

func TestTheSitesCommands(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := sitesInstall(t, driver...)
		hello := s.post(t, "hello", "Hello", content.StatusPublished)
		s.post(t, "only-en", "Only English", content.StatusPublished)

		got := decode[map[string]any](t, s.Command("skriveri:sites --json").AssertSuccessful())
		sites := got["sites"].([]any)
		if got["configured"] != true || len(sites) != 2 || sites[1].(map[string]any)["handle"] != "no" || sites[1].(map[string]any)["language"] != "nb" || sites[0].(map[string]any)["default"] != true {
			t.Fatalf("skriveri:sites --json = %v", got)
		}
		s.Command("skriveri:sites").AssertSuccessful().AssertOutputContains("Norsk").AssertOutputContains("nb-NO")

		// Translating an entry.
		loc := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:entry:localize", "--json", hello.ID, "no"}).AssertSuccessful())
		if loc["site"] != "no" || loc["origin"] != hello.ID || loc["status"] != "draft" || loc["slug"] != "hello" {
			t.Fatalf("skriveri:entry:localize --json = %v", loc)
		}
		e := commandError(t, s.CommandArgs([]string{"skriveri:entry:localize", "--json", hello.ID, "no"}).AssertExitCode(1))
		if e["code"] != content.CodeLocalizationExists || e["entry"] != loc["id"] {
			t.Fatalf("translating twice: %v", e)
		}
		e = commandError(t, s.CommandArgs([]string{"skriveri:entry:localize", "--json", hello.ID, "fr"}).AssertExitCode(1))
		if e["code"] != content.CodeSiteNotFound || !strings.Contains(e["message"].(string), "use one of en, no") {
			t.Fatalf("an unknown site: %v", e)
		}
		s.Command("skriveri:entry:localize --json " + hello.ID).AssertExitCode(2)

		// --site scopes the entry commands.
		list := decode[[]map[string]any](t, s.Command("skriveri:entries --json --site=no blog").AssertSuccessful())
		if len(list) != 1 || list[0]["id"] != loc["id"] {
			t.Fatalf("entries in no: %v", list)
		}
		if list := decode[[]map[string]any](t, s.Command("skriveri:entries --json blog").AssertSuccessful()); len(list) != 2 {
			t.Fatalf("entries in en: %v", list)
		}
		one := decode[map[string]any](t, s.Command("skriveri:entry --json --site=no blog hello").AssertSuccessful())
		if one["id"] != loc["id"] {
			t.Fatalf("entry blog hello in no: %v", one)
		}
		s.Command("skriveri:entry --site=no blog hello").AssertSuccessful().AssertOutputContains("origin").AssertOutputContains(hello.ID)
		e = commandError(t, s.Command("skriveri:entries --json --site=fr blog").AssertExitCode(1))
		if e["code"] != content.CodeSiteNotFound {
			t.Fatalf("--site=fr: %v", e)
		}

		// Globals inherit outside the default site.
		s.CommandArgs([]string{"skriveri:global:set", "site", "site_name", "Acme"}).AssertSuccessful()
		s.CommandArgs([]string{"skriveri:global:set", "site", "tagline", "Hello"}).AssertSuccessful()
		set := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:global:set", "--json", "--site=no", "site", "tagline", "Hei"}).AssertSuccessful())
		if set["site"] != "no" || set["data"].(map[string]any)["tagline"] != "Hei" || set["data"].(map[string]any)["site_name"] != "Acme" {
			t.Fatalf("global:set in no: %v", set)
		}
		if inh := set["inherited"].([]any); len(inh) != 1 || inh[0] != "site_name" {
			t.Fatalf("inherited: %v", set["inherited"])
		}
		en := decode[map[string]any](t, s.Command("skriveri:global --json site").AssertSuccessful())
		if en["site"] != "en" || en["data"].(map[string]any)["tagline"] != "Hello" {
			t.Fatalf("global in en: %v", en)
		}
		cleared := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:global:set", "--json", "--site=no", "site", "tagline", "null"}).AssertSuccessful())
		if cleared["data"].(map[string]any)["tagline"] != "Hello" {
			t.Fatalf("clearing an override inherits again: %v", cleared)
		}
	})
}

func TestTheCommandsOfOneSiteAreUnchanged(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	hello := s.post(t, "hello", "Hello", content.StatusPublished)
	got := decode[map[string]any](t, s.Command("skriveri:sites --json").AssertSuccessful())
	if got["configured"] != false || len(got["sites"].([]any)) != 1 || got["sites"].([]any)[0].(map[string]any)["handle"] != "default" {
		t.Fatalf("skriveri:sites --json = %v", got)
	}
	s.Command("skriveri:entry blog hello").AssertSuccessful().AssertOutputMissing("origin")
	one := decode[map[string]any](t, s.Command("skriveri:entry --json "+hello.ID).AssertSuccessful())
	if one["site"] != "default" || one["origin"] != nil {
		t.Fatalf("entry --json = %v", one)
	}
	e := commandError(t, s.CommandArgs([]string{"skriveri:entry:localize", "--json", hello.ID, "no"}).AssertExitCode(1))
	if e["code"] != content.CodeSiteNotFound || !strings.Contains(e["message"].(string), "sites.yaml") {
		t.Fatalf("localize with one site: %v", e)
	}
}

func TestExportCarriesSitesAndTranslations(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := sitesInstall(t, driver...)
		hello := s.post(t, "hello", "Hello", content.StatusPublished)
		loc, err := s.cms.LocalizeEntry(s.ctx(), hello.ID, "no")
		if err != nil {
			t.Fatal(err)
		}
		no := s.in(t, s.ctx(), "no")
		if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"site_name": "Acme"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.UpdateGlobal(no, "site", map[string]any{"tagline": "Hei"}); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "export")
		got := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:export", "--json", out}).AssertSuccessful())
		if got["entries"] != float64(2) || got["sites_path"] != filepath.Join(out, "sites.yaml") {
			t.Fatalf("export: %v", got)
		}
		if b, err := os.ReadFile(filepath.Join(out, "sites.yaml")); err != nil || string(b) != twoSites {
			t.Fatalf("exported sites.yaml: %q, %v", b, err)
		}
		if _, err := os.Stat(filepath.Join(out, "collections", "blog", "no", "hello.md")); err != nil {
			t.Fatalf("the Norwegian entry's file: %v", err)
		}

		// Into an installation of the other driver, which has the sites.
		other := []laraveltest.Option{}
		if len(driver) == 0 {
			other = onDatabase()
		}
		dst := sitesInstall(t, other...)
		imp := decode[map[string]any](t, dst.CommandArgs([]string{"skriveri:import", "--json", out}).AssertSuccessful())
		if imp["entries"].(map[string]any)["created"] != float64(2) {
			t.Fatalf("import: %v", imp)
		}
		locs, err := dst.cms.Localizations(dst.ctx(), loc.ID)
		if err != nil || len(locs) != 2 || locs[0].Entry.ID != hello.ID || locs[1].Entry.ID != loc.ID || locs[1].Site != "no" || locs[1].Entry.Origin != hello.ID {
			t.Fatalf("after the import: %+v, %v", locs, err)
		}
		g, err := dst.cms.Global(dst.in(t, dst.ctx(), "no"), "site")
		if err != nil || g.Data["tagline"] != "Hei" || g.Data["site_name"] != "Acme" {
			t.Fatalf("the no values after the import: %+v, %v", g, err)
		}
		// Importing again changes nothing.
		again := decode[map[string]any](t, dst.CommandArgs([]string{"skriveri:import", "--json", out}).AssertSuccessful())
		if again["entries"].(map[string]any)["unchanged"] != float64(2) {
			t.Fatalf("importing again: %v", again)
		}
	})
}
