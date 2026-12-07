package skriveri_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// panelSiteRoles is the roles.yaml of the multi-site panel tests.
const panelSiteRoles = `editor:
  permissions: [view entries, create entries, edit entries, edit site globals]
norsk:
  permissions: [view entries, create entries, edit entries, edit site globals, access no site]
`

// sitesPanel is a site with twoSites whose blog and site global set are in
// both sites, the pages and the footer set in English only, and whose
// Config.User reads the user's roles from the X-Roles header.
func sitesPanel(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeGlobals(t, dir)
	writeFile(t, dir, "sites.yaml", twoSites)
	writeFile(t, dir, "collections/blog.yaml", "title: Blog\ndated: true\nroute: /blog/{slug}\nsites: [en, \"no\"]\n")
	writeFile(t, dir, "globals/site.yaml", "title: Site settings\nsites: [en, \"no\"]\n")
	writeFile(t, dir, "roles.yaml", panelSiteRoles)
	client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
		cfg.User = func(r *web.Request) (skriveri.User, error) {
			roles := r.Header.Get("X-Roles")
			return skriveri.User{ID: "u1", Name: "Ada", Roles: strings.Split(roles, ","), Super: roles == "super"}, nil
		}
	}, append([]laraveltest.Option{local, laraveltest.FakeDisk("public"), tempRevisions(t)}, with...)...)

	return &site{Client: client, cms: cms, dir: dir}
}

func TestThePanelOfOneSiteHasNoSites(t *testing.T) {
	t.Parallel()
	s := globalSite(t)
	post := s.post(t, "hello", "Hello", content.StatusPublished)
	res := asInertia(s.with("editor")).Get("/cp?site=no").
		AssertOK().
		AssertPropMissing("site").
		AssertPropMissing("sites").
		AssertPropMissing("can.sites").
		AssertProp("nav.globals", []map[string]string{{"handle": "site", "title": "Site settings"}})
	if c := res.Cookie("skriveri_site"); c != nil {
		t.Errorf("one site remembers a site: %v", c)
	}
	asInertia(s.with("super")).Get("/cp/collections/blog/"+post.ID).
		AssertOK().
		AssertProp("entry.site", "default").
		AssertProp("entry.origin", nil).
		AssertPropMissing("localizations").
		AssertPropMissing("localize_to")
	asInertia(s.with("super")).Get("/cp/globals/site").
		AssertOK().
		AssertPropMissing("inherited").
		AssertPropMissing("defaults")
}

func TestTheSiteSwitcherScopesThePanel(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := sitesPanel(t, driver...)
		hello := s.post(t, "hello", "Hello", content.StatusPublished)
		only := s.post(t, "only-en", "Only English", content.StatusPublished)
		hei, err := s.cms.LocalizeEntry(s.ctx(), hello.ID, "no")
		if err != nil {
			t.Fatal(err)
		}
		visit := asInertia(s.with("super"))
		en := map[string]any{"handle": "en", "title": "English", "locale": "en-GB", "url": "/", "default": true}
		no := map[string]any{"handle": "no", "title": "Norsk", "locale": "nb-NO", "url": "/no", "default": false}

		// The default site at first.
		visit.Get("/cp/collections/blog").
			AssertOK().
			AssertProp("site", en).
			AssertProp("sites", []map[string]any{en, no}).
			AssertProp("can.sites", map[string]bool{"en": true, "no": true}).
			AssertProp("nav.collections", []map[string]string{{"handle": "blog", "title": "Blog"}, {"handle": "pages", "title": "Pages"}}).
			AssertProp("nav.globals", []map[string]string{{"handle": "footer", "title": "Footer"}, {"handle": "site", "title": "Site settings"}}).
			AssertProp("pagination.total", 2)

		// Switching lists the site's entries, and only its collections
		// and global sets, and the cookie remembers it.
		res := visit.Get("/cp/collections/blog?site=no").
			AssertOK().
			AssertProp("site", no).
			AssertProp("entries.0.id", hei.ID).
			AssertProp("pagination.total", 1).
			AssertProp("nav.collections", []map[string]string{{"handle": "blog", "title": "Blog"}}).
			AssertProp("nav.globals", []map[string]string{{"handle": "site", "title": "Site settings"}})
		if c := res.Cookie("skriveri_site"); c == nil || c.Path != "/cp" {
			t.Fatalf("the site cookie: %v", c)
		}
		visit.Get("/cp/collections/blog").AssertProp("site.handle", "no").AssertProp("pagination.total", 1)
		// The pickers search the site's entries.
		s.with("super").WithHeader("Accept", "application/json").Get("/cp/collections/blog/entries/search").
			AssertOK().
			AssertJSONCount("entries", 1).
			AssertJSONPath("entries.0.id", hei.ID)
		// An unknown site is passed over.
		visit.Get("/cp/collections/blog?site=fr").AssertProp("site.handle", "no")

		// An entry's page is in the entry's site.
		visit.WithoutRedirects().Get("/cp/collections/blog/" + only.ID).
			AssertRedirect("/cp/collections/blog/" + only.ID + "?site=en")
		visit.Get("/cp/collections/blog/"+only.ID+"?site=en").
			AssertOK().
			AssertProp("site.handle", "en").
			AssertProp("entry.site", "en").
			AssertProp("localizations", []map[string]any{{
				"site": "en", "title": "English", "locale": "en-GB", "id": only.ID, "slug": "only-en", "status": "published",
				"original": true, "current": true, "url": "/blog/only-en", "cp_url": "/cp/collections/blog/" + only.ID + "?site=en",
			}}).
			AssertProp("localize_to", []map[string]string{{"handle": "no", "title": "Norsk"}})
		visit.Get("/cp/collections/blog/"+hei.ID+"?site=no").
			AssertOK().
			AssertProp("entry.site", "no").
			AssertProp("entry.origin", hello.ID).
			AssertProp("localizations.0.id", hello.ID).
			AssertProp("localizations.0.original", true).
			AssertProp("localizations.0.current", false).
			AssertProp("localizations.1.id", hei.ID).
			AssertProp("localizations.1.current", true).
			AssertProp("localizations.1.url", "/no/blog/hello").
			AssertProp("localize_to", []map[string]string{})

		// Translating creates a draft in the site and goes to it.
		created := visit.WithoutRedirects().From("/cp/collections/blog/"+only.ID).
			PostJSON("/cp/collections/blog/"+only.ID+"/localize", map[string]any{"site": "no"}).
			AssertFound()
		locs, err := s.cms.Localizations(s.ctx(), only.ID)
		if err != nil || len(locs) != 2 || locs[1].Site != "no" || locs[1].Entry.Status != content.StatusDraft || locs[1].Entry.Slug != "only-en" {
			t.Fatalf("after translating: %+v, %v", locs, err)
		}
		created.AssertRedirect("/cp/collections/blog/" + locs[1].Entry.ID + "?site=no")
		visit.WithoutRedirects().From("/cp/collections/blog/"+only.ID).
			PostJSON("/cp/collections/blog/"+only.ID+"/localize", map[string]any{"site": "no"}).
			AssertUnprocessable().AssertJSONPath("errors.site.0", "Entry "+only.ID+" of collection \"blog\" already has a localisation in site \"no\": entry "+locs[1].Entry.ID+" (slug \"only-en\"); edit that entry instead.")
		asJSON(s.with("super")).PostJSON("/cp/collections/blog/"+only.ID+"/localize", map[string]any{"site": "fr"}).
			AssertUnprocessable().
			AssertJSONPath("errors.site.0", `There is no site "fr": use one of en, no.`)
		pages := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		asJSON(s.with("super")).PostJSON("/cp/collections/pages/"+pages.ID+"/localize", map[string]any{"site": "no"}).
			AssertUnprocessable()
	})
}

func TestThePanelOffersTheSitesAUserMayWorkIn(t *testing.T) {
	t.Parallel()
	s := sitesPanel(t)
	hello := s.post(t, "hello", "Hello", content.StatusPublished)

	// A role without a site permission works in the default site only.
	asInertia(s.with("editor")).Get("/cp/collections/blog?site=no").
		AssertOK().
		AssertProp("site.handle", "en").
		AssertProp("sites", []map[string]any{{"handle": "en", "title": "English", "locale": "en-GB", "url": "/", "default": true}}).
		AssertProp("can.sites", map[string]bool{"en": true, "no": false})
	asJSON(s.with("editor")).PostJSON("/cp/collections/blog/"+hello.ID+"/localize", map[string]any{"site": "no"}).
		AssertForbidden()

	// One with access to no only works there.
	asInertia(s.with("norsk")).Get("/cp/collections/blog").
		AssertOK().
		AssertProp("site.handle", "no").
		AssertProp("can.sites", map[string]bool{"en": false, "no": true})
	asInertia(s.with("norsk")).Get("/cp/collections/blog/" + hello.ID).AssertNotFound()
}

func TestTheGlobalsPageShowsWhatIsInherited(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := sitesPanel(t, driver...)
		if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"site_name": "Acme", "tagline": "Hello"}); err != nil {
			t.Fatal(err)
		}
		visit := asInertia(s.with("super"))
		visit.Get("/cp/globals/site?site=no").
			AssertOK().
			AssertProp("global.site", "no").
			AssertProp("values.site_name", "Acme").
			AssertProp("inherited", []string{"site_name", "tagline"}).
			AssertProp("defaults.site_name", "Acme")

		// A save sends only the overrides.
		visit.From("/cp/globals/site").PutJSON("/cp/globals/site", map[string]any{"data": map[string]any{"tagline": "Hei"}}).AssertOK()
		visit.Get("/cp/globals/site").
			AssertProp("values.tagline", "Hei").
			AssertProp("values.site_name", "Acme").
			AssertProp("inherited", []string{"site_name"})
		no, err := s.cms.WithSite(s.ctx(), "no")
		if err != nil {
			t.Fatal(err)
		}
		g, err := s.cms.Global(no, "site")
		if err != nil || g.Own()["tagline"] != "Hei" || len(g.Own()) != 1 {
			t.Fatalf("the no values: %+v, %v", g, err)
		}

		// The default site inherits nothing.
		visit.Get("/cp/globals/site?site=en").
			AssertProp("global.site", "en").
			AssertProp("values.tagline", "Hello").
			AssertProp("inherited", []string{}).
			AssertProp("defaults", nil)
	})
}
