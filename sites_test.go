package skriveri_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
)

// twoSites is the sites.yaml of the site tests: English at "/", the
// default, and Norwegian at "/no".
const twoSites = `en:
  title: English
  locale: en-GB
  url: /
no:
  title: Norsk
  locale: nb-NO
  url: /no
`

// multiSite is a site with twoSites, whose blog is in both sites and whose
// pages are in English only.
func multiSite(t *testing.T, with ...laraveltest.Option) *site {
	t.Helper()
	s := newSite(t, append([]laraveltest.Option{tempRevisions(t)}, with...)...)
	writeFile(t, s.dir, "sites.yaml", twoSites)
	s.inSites(t, "blog", "en", "no")

	return s
}

// tempRevisions keeps a test's revisions in a temporary directory.
func tempRevisions(t *testing.T) laraveltest.Option {
	return laraveltest.Env(map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(t.TempDir(), "revisions")})
}

// inSites sets a collection's sites through the store, as a changed
// collection file reads.
func (s *site) inSites(t *testing.T, collection string, sites ...string) {
	t.Helper()
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	col, err := st.Collections().Find(s.ctx(), collection)
	if err != nil {
		t.Fatal(err)
	}
	col.Sites = sites
	if err := st.Collections().Save(s.ctx(), col); err != nil {
		t.Fatal(err)
	}
}

// in returns a context of the site's application working in a site.
func (s *site) in(t *testing.T, ctx context.Context, handle string) context.Context {
	t.Helper()
	ctx, err := s.cms.WithSite(ctx, handle)
	if err != nil {
		t.Fatal(err)
	}

	return ctx
}

func TestWithoutSitesYAMLThereIsOneDefaultSite(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	sites := s.cms.Sites(s.ctx())
	if len(sites) != 1 || *sites[0] != (content.Site{Handle: "default", Title: "Default", Locale: "en", URL: "/"}) {
		t.Fatalf("Sites = %+v", sites)
	}
	if s.cms.MultiSite(s.ctx()) {
		t.Error("MultiSite with no sites.yaml")
	}
	if _, err := s.cms.WithSite(s.ctx(), "no"); !isUnknownSite(err, "no") {
		t.Errorf("WithSite(no) = %v, want an unknown site", err)
	}
	perms, err := s.cms.Permissions(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range perms {
		if strings.HasPrefix(p, "access") {
			t.Errorf("Permissions lists %q without sites.yaml", p)
		}
	}
}

func isUnknownSite(err error, handle string) bool {
	var u *content.UnknownSiteError
	return errors.As(err, &u) && u.Site == handle
}

func TestSitesYAMLIsReadAgainWhenItChanges(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	writeFile(t, s.dir, "sites.yaml", twoSites)
	sites := s.cms.Sites(s.ctx())
	if len(sites) != 2 || sites[0].Handle != "en" || sites[1].Locale != "nb-NO" || sites[1].Prefix() != "/no" {
		t.Fatalf("Sites = %+v", sites)
	}
	if !s.cms.MultiSite(s.ctx()) || s.cms.DefaultSite(s.ctx()).Handle != "en" {
		t.Error("the first site is not the default")
	}
	ctx := s.in(t, s.ctx(), "no")
	if got := s.cms.SiteFrom(ctx).Handle; got != "no" {
		t.Errorf("SiteFrom = %s", got)
	}
	if got := s.cms.SiteFrom(s.ctx()).Handle; got != "en" {
		t.Errorf("SiteFrom without a site = %s", got)
	}
	perms, _ := s.cms.Permissions(s.ctx())
	if !slices.Contains(perms, "access sites") || !slices.Contains(perms, "access no site") {
		t.Errorf("Permissions = %v, want the site permissions", perms)
	}

	// A broken file keeps the last good sites in use, and is a problem.
	writeFile(t, s.dir, "sites.yaml", twoSites+"sv:\n  url: /no\n")
	if got := s.cms.Sites(s.ctx()); len(got) != 2 {
		t.Errorf("Sites while broken = %+v, want the last good two", got)
	}
	found := false
	for _, p := range s.cms.Problems(s.ctx()) {
		if p.Path == filepath.Join(s.dir, "sites.yaml") && strings.Contains(p.Message, `sites "no" and "sv" have the same url`) {
			found = true
		}
	}
	if !found {
		t.Errorf("Problems = %v, want the broken sites.yaml", s.cms.Problems(s.ctx()))
	}
}

func TestAddingSitesNeedsNoMigration(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		old := s.post(t, "hello", "Hello", "")

		// The installation gains sites: what there was is the default
		// site's, where it was.
		writeFile(t, s.dir, "sites.yaml", twoSites)
		s.inSites(t, "blog", "en", "no")
		got, err := s.cms.EntryBySlug(s.ctx(), "blog", "hello")
		if err != nil || got.ID != old.ID || got.Site != "" {
			t.Fatalf("the old entry in the default site: %+v, %v", got, err)
		}
		if u, _ := s.cms.EntryURL(s.ctx(), got); u != "/blog/hello" {
			t.Errorf("its URL = %q", u)
		}
		no := s.in(t, s.ctx(), "no")
		if list, err := s.cms.Entries(no, content.NewQuery("blog")); err != nil || len(list) != 0 {
			t.Errorf("site no's entries = %v, %v; want none", list, err)
		}
		hei := s.save(t, &content.Entry{Collection: "blog", Site: "no", Slug: "hello", Data: map[string]any{"title": "Hei"}})
		if hei.Site != "no" {
			t.Errorf("saved in site %q", hei.Site)
		}
		if u, _ := s.cms.EntryURL(s.ctx(), hei); u != "/no/blog/hello" {
			t.Errorf("site no's URL = %q", u)
		}
		all, err := s.cms.Entries(s.ctx(), content.NewQuery("blog").WithSite(content.AllSites))
		if err != nil || len(all) != 2 {
			t.Errorf("every site's entries = %v, %v", all, err)
		}
		if driver == nil {
			if _, err := os.Stat(filepath.Join(s.dir, "collections", "blog", "hello.md")); err != nil {
				t.Errorf("the old file moved: %v", err)
			}
			if _, err := os.Stat(filepath.Join(s.dir, "collections", "blog", "no", "hello.md")); err != nil {
				t.Errorf("site no's file: %v", err)
			}
		} else {
			s.AssertDatabaseHas(database.Table, db.Values{"id": old.ID, "site": ""})
			s.AssertDatabaseHas(database.Table, db.Values{"id": hei.ID, "site": "no"})
		}
		if p := s.cms.Problems(s.ctx()); len(p) != 0 {
			t.Errorf("problems: %v", p)
		}
	})
}

func TestTheContextsSiteScopesEntries(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := multiSite(t, driver...)
		en := s.post(t, "hello", "Hello", "")
		no := s.in(t, s.ctx(), "no")
		hei, err := s.cms.SaveEntry(no, &content.Entry{Collection: "blog", Slug: "hello", Data: map[string]any{"title": "Hei"}})
		if err != nil {
			t.Fatal(err)
		}
		if hei.Site != "no" {
			t.Errorf("a new entry in site no's context is in site %q", hei.Site)
		}
		// The default site's handle is the default site, stored as empty.
		enToo := s.save(t, &content.Entry{Collection: "blog", Site: "en", Slug: "two", Data: map[string]any{"title": "Two"}})
		if enToo.Site != "" {
			t.Errorf("saved with the default site's handle: site %q", enToo.Site)
		}

		for _, tc := range []struct {
			ctx  context.Context
			want []string
		}{{s.ctx(), []string{en.ID, enToo.ID}}, {no, []string{hei.ID}}} {
			list, err := s.cms.Entries(tc.ctx, content.NewQuery("blog").OrderBy("id", content.Asc))
			if err != nil {
				t.Fatal(err)
			}
			if got := entryIDs(list); !slices.Equal(got, tc.want) {
				t.Errorf("entries in %s = %v, want %v", s.cms.SiteFrom(tc.ctx).Handle, got, tc.want)
			}
		}
		if n, _ := s.cms.CountEntries(no, content.NewQuery("blog")); n != 1 {
			t.Errorf("CountEntries in no = %d", n)
		}
		if got, _, _ := s.cms.SearchEntries(no, content.NewQuery("blog"), "hei"); len(got) != 1 {
			t.Errorf("search in no = %v", got)
		}
		// A query's own site wins over the context's.
		if got, _ := s.cms.Entries(no, content.NewQuery("blog").WithSite("en")); len(got) != 2 {
			t.Errorf("site en's entries from no's context = %v", got)
		}
		if got, err := s.cms.EntryBySlug(no, "blog", "hello"); err != nil || got.ID != hei.ID {
			t.Errorf("EntryBySlug in no = %v, %v", got, err)
		}
		if _, err := s.cms.EntryBySlug(no, "blog", "two"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("EntryBySlug of an English slug in no: %v", err)
		}
		// An entry is found by ID in whichever site it is.
		if got, err := s.cms.Entry(s.ctx(), hei.ID); err != nil || got.Site != "no" {
			t.Errorf("Entry(hei) = %v, %v", got, err)
		}
		if _, err := s.cms.Entries(s.ctx(), content.NewQuery("blog").WithSite("sv")); !isUnknownSite(err, "sv") {
			t.Errorf("a query in an unknown site: %v", err)
		}

		// An update keeps the site; another site is an error.
		upd, err := s.cms.SaveEntry(s.ctx(), &content.Entry{ID: hei.ID, Collection: "blog", Slug: "hello", Data: map[string]any{"title": "Hei igjen"}})
		if err != nil || upd.Site != "no" {
			t.Errorf("an update without a site: %+v, %v", upd, err)
		}
		_, err = s.cms.SaveEntry(s.ctx(), &content.Entry{ID: hei.ID, Collection: "blog", Site: "en", Slug: "hello", Data: map[string]any{"title": "Moved"}})
		wantFieldError(t, err, "site", "immutable", `entry `+hei.ID+` is in site "no" and cannot move to site "en"`)

		// The pages are in English only.
		_, err = s.cms.SaveEntry(no, &content.Entry{Collection: "pages", Slug: "om", Data: map[string]any{"title": "Om"}})
		fe := wantFieldError(t, err, "site", "site", `collection "pages" is not in site "no": it is in en`)
		if fe != nil && !slices.Equal(fe.Params["sites"].([]string), []string{"en"}) {
			t.Errorf("params = %v", fe.Params)
		}
		_, err = s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Site: "sv", Slug: "x", Data: map[string]any{"title": "X"}})
		wantFieldError(t, err, "site", "site", `there is no site "sv": use one of en, no`)
	})
}

// wantFieldError fails the test unless err is a validation error with a
// problem of the field and rule whose message contains msg, and returns
// the problem.
func wantFieldError(t *testing.T, err error, field, rule, msg string) *content.FieldError {
	t.Helper()
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		t.Errorf("got %v, want a validation error on %s", err, field)
		return nil
	}
	for i, fe := range verr.Errors {
		if fe.Field == field && fe.Rule == rule && strings.Contains(fe.Message, msg) {
			return &verr.Errors[i]
		}
	}
	t.Errorf("got %v, want %s (%s): %s", verr.Errors, field, rule, msg)

	return nil
}

func entryIDs(list []*content.Entry) []string {
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.ID
	}

	return out
}

func TestLocalizeEntry(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := multiSite(t, driver...)
		orig := s.save(t, &content.Entry{Collection: "blog", Slug: "hello", Data: map[string]any{"title": "Hello", "views": 3}})
		loc, err := s.cms.LocalizeEntry(s.ctx(), orig.ID, "no")
		if err != nil {
			t.Fatal(err)
		}
		if loc.Site != "no" || loc.Origin != orig.ID || loc.Slug != "hello" || loc.Status != content.StatusDraft || loc.Data["title"] != "Hello" || !loc.Date.Equal(orig.Date) {
			t.Errorf("localisation = %+v", loc)
		}

		// Both list each other, the original first, with their URLs.
		for _, id := range []string{orig.ID, loc.ID} {
			list, err := s.cms.Localizations(s.ctx(), id)
			if err != nil {
				t.Fatal(err)
			}
			if len(list) != 2 || list[0].Site != "en" || !list[0].Original || list[0].Entry.ID != orig.ID || list[0].URL != "/blog/hello" || list[0].Locale != "en-GB" ||
				list[1].Site != "no" || list[1].Original || list[1].Entry.ID != loc.ID || list[1].URL != "/no/blog/hello" {
				t.Errorf("Localizations(%s) = %+v", id, list)
			}
		}

		// A second localisation in the site is refused, from either side.
		for _, id := range []string{orig.ID, loc.ID} {
			_, err := s.cms.LocalizeEntry(s.ctx(), id, "no")
			var exists *content.LocalizationExistsError
			if !errors.As(err, &exists) || exists.Entry != loc.ID || exists.Origin != orig.ID || exists.Site != "no" {
				t.Errorf("localising %s again: %v", id, err)
			}
		}
		_, err = s.cms.LocalizeEntry(s.ctx(), loc.ID, "en")
		var exists *content.LocalizationExistsError
		if !errors.As(err, &exists) || exists.Entry != orig.ID {
			t.Errorf("localising into the original's site: %v", err)
		}
		// So is one saved by hand.
		_, err = s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Site: "no", Origin: orig.ID, Slug: "other", Data: map[string]any{"title": "X"}})
		wantFieldError(t, err, "origin", "localization_exists", "already has a localisation in site \"no\"")
		_, err = s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Site: "no", Origin: content.NewID(), Slug: "other", Data: map[string]any{"title": "X"}})
		wantFieldError(t, err, "origin", "exists", "is not an entry")

		// A taken slug gets the site's handle.
		other := s.post(t, "taken", "Taken", "")
		s.save(t, &content.Entry{Collection: "blog", Site: "no", Slug: "taken", Data: map[string]any{"title": "Opptatt"}})
		loc2, err := s.cms.LocalizeEntry(s.ctx(), other.ID, "no")
		if err != nil || loc2.Slug != "taken-no" {
			t.Errorf("localising with a taken slug: %+v, %v", loc2, err)
		}

		// The update of a localisation keeps its origin.
		upd, err := s.cms.SaveEntry(s.ctx(), &content.Entry{ID: loc.ID, Collection: "blog", Slug: "hei", Status: content.StatusPublished, Data: map[string]any{"title": "Hei"}})
		if err != nil || upd.Origin != orig.ID || upd.Site != "no" {
			t.Errorf("updating the localisation: %+v, %v", upd, err)
		}

		// A collection not in the site cannot be localised there.
		page := s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "About"}})
		_, err = s.cms.LocalizeEntry(s.ctx(), page.ID, "no")
		wantFieldError(t, err, "site", "site", `collection "pages" is not in site "no"`)
		if _, err := s.cms.LocalizeEntry(s.ctx(), page.ID, "sv"); !isUnknownSite(err, "sv") {
			t.Errorf("localising into an unknown site: %v", err)
		}
		if p := s.cms.Problems(s.ctx()); len(p) != 0 {
			t.Errorf("problems: %v", p)
		}
	})
}

// siteRoles is the roles.yaml of the site permission tests.
const siteRoles = `editor:
  permissions: [view entries, create entries, edit entries, publish entries]
norsk:
  permissions: [view entries, create entries, edit entries, access no site]
everywhere:
  permissions: [view entries, create entries, access sites]
`

func TestSitePermissions(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := multiSite(t, driver...)
		writeFile(t, s.dir, "roles.yaml", siteRoles)
		en := s.post(t, "hello", "Hello", "")
		hei := s.save(t, &content.Entry{Collection: "blog", Site: "no", Slug: "hei", Status: content.StatusDraft, Data: map[string]any{"title": "Hei"}})

		// A role with no site permission works in the default site only,
		// as roles written before there were sites did.
		editor := s.as("editor")
		wantAllowed(t, "editor views en", errOf(s.cms.Entries(editor, content.NewQuery("blog"))))
		wantForbidden(t, "editor views no", errOf(s.cms.Entries(s.in(t, editor, "no"), content.NewQuery("blog"))), "access no site")
		wantForbidden(t, "editor reads hei", errOf(s.cms.Entry(editor, hei.ID)), "access no site")
		wantForbidden(t, "editor saves in no", errOf(s.cms.SaveEntry(editor, &content.Entry{Collection: "blog", Site: "no", Slug: "x", Data: map[string]any{"title": "X"}})), "access no site")
		wantForbidden(t, "editor localises", errOf(s.cms.LocalizeEntry(editor, en.ID, "no")), "access no site")
		wantForbidden(t, "editor lists every site", errOf(s.cms.Entries(editor, content.NewQuery("blog").WithSite(content.AllSites))), "access sites")
		if got := handlesOf(s.cms.AccessibleSites(editor)); !slices.Equal(got, []string{"en"}) {
			t.Errorf("editor's sites = %v", got)
		}
		if got, _ := s.cms.Localizations(editor, en.ID); len(got) != 1 {
			t.Errorf("editor's localisations = %+v, want only en", got)
		}

		// "access no site" gives no, and not en.
		norsk := s.as("norsk")
		wantAllowed(t, "norsk views no", errOf(s.cms.Entries(s.in(t, norsk, "no"), content.NewQuery("blog"))))
		wantForbidden(t, "norsk views en", errOf(s.cms.Entries(norsk, content.NewQuery("blog"))), "access en site")
		wantAllowed(t, "norsk edits hei", errOf(s.cms.SaveEntry(norsk, &content.Entry{ID: hei.ID, Collection: "blog", Slug: "hei", Status: content.StatusDraft, Data: map[string]any{"title": "Hei"}})))
		if got := handlesOf(s.cms.AccessibleSites(norsk)); !slices.Equal(got, []string{"no"}) {
			t.Errorf("norsk's sites = %v", got)
		}

		// "access sites" gives every site, as super does.
		for _, role := range []string{"everywhere"} {
			ctx := s.as(role)
			wantAllowed(t, role+" lists every site", errOf(s.cms.Entries(ctx, content.NewQuery("blog").WithSite(content.AllSites))))
			wantAllowed(t, role+" localises", errOf(s.cms.LocalizeEntry(ctx, en.ID, "no")))
		}
		super := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "root", Super: true})
		if got := handlesOf(s.cms.AccessibleSites(super)); len(got) != 2 {
			t.Errorf("super's sites = %v", got)
		}
		if !s.cms.Can(s.as("everywhere"), "access no site") || s.cms.Can(editor, "access no site") || !s.cms.Can(norsk, "access no site") {
			t.Error("Can disagrees with the site permissions")
		}

		// A site permission naming no site is a problem.
		writeFile(t, s.dir, "roles.yaml", siteRoles+"ghost:\n  permissions: [access sv site]\n")
		found := false
		for _, p := range s.cms.Problems(s.ctx()) {
			if strings.Contains(p.Message, `"access sv site", but there is no site "sv": use one of access sites, access en site, access no site`) {
				found = true
			}
		}
		if !found {
			t.Errorf("Problems = %v, want the unknown site", s.cms.Problems(s.ctx()))
		}
		err := s.cms.SaveRole(s.ctx(), &content.Role{Handle: "bad", Permissions: []string{"access sv site"}})
		if err == nil || !strings.Contains(err.Error(), `no site "sv"`) {
			t.Errorf("SaveRole with an unknown site: %v", err)
		}
	})
}

func errOf[T any](_ T, err error) error { return err }

func handlesOf(sites []*content.Site) []string {
	out := make([]string, len(sites))
	for i, s := range sites {
		out[i] = s.Handle
	}

	return out
}

func TestExistingRolesKeepWorkingWithoutSites(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	writeFile(t, s.dir, "roles.yaml", siteRoles)
	editor := s.as("editor")
	wantAllowed(t, "editor saves", errOf(s.cms.SaveEntry(editor, &content.Entry{Collection: "blog", Slug: "x", Data: map[string]any{"title": "X"}})))
	wantAllowed(t, "editor lists", errOf(s.cms.Entries(editor, content.NewQuery("blog"))))
	if got := handlesOf(s.cms.AccessibleSites(editor)); !slices.Equal(got, []string{"default"}) {
		t.Errorf("sites = %v", got)
	}
}

func TestGlobalsFallBackToTheDefaultSite(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, append([]laraveltest.Option{tempRevisions(t)}, driver...)...)
		writeFile(t, s.dir, "sites.yaml", twoSites)
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		set, err := st.GlobalSets().Find(s.ctx(), "site")
		if err != nil {
			t.Fatal(err)
		}
		set.Sites, set.Revisions = []string{"en", "no"}, true
		if err := st.GlobalSets().Save(s.ctx(), set); err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.SaveGlobal(s.ctx(), "site", map[string]any{"site_name": "Acme", "tagline": "Hello", "theme": "dark"}); err != nil {
			t.Fatal(err)
		}
		no := s.in(t, s.ctx(), "no")
		g, err := s.cms.Global(no, "site")
		if err != nil {
			t.Fatal(err)
		}
		if g.Site != "no" || g.Data["site_name"] != "Acme" || !slices.Equal(g.Inherited, []string{"site_name", "tagline", "theme"}) {
			t.Errorf("before any override: site %q, data %v, inherited %v", g.Site, g.Data, g.Inherited)
		}

		// The required site_name may be inherited.
		g, err = s.cms.SaveGlobal(no, "site", map[string]any{"tagline": "Hei"})
		if err != nil {
			t.Fatal(err)
		}
		if g.Data["tagline"] != "Hei" || g.Data["site_name"] != "Acme" || !slices.Equal(g.Inherited, []string{"site_name", "theme"}) {
			t.Errorf("with an override: data %v, inherited %v", g.Data, g.Inherited)
		}
		if own := g.Own(); len(own) != 1 || own["tagline"] != "Hei" {
			t.Errorf("Own = %v", own)
		}
		if en, _ := s.cms.Global(s.ctx(), "site"); en.Data["tagline"] != "Hello" || len(en.Inherited) != 0 || en.Site != "" {
			t.Errorf("the default site's values changed: %+v", en)
		}
		stored, err := st.Globals().FindInSite(s.ctx(), "site", "no")
		if err != nil || len(stored.Data) != 1 {
			t.Errorf("stored in no: %v, %v; want the override only", stored, err)
		}
		// The override's problems are reported, the inherited values' not.
		_, err = s.cms.SaveGlobal(no, "site", map[string]any{"theme": "neon"})
		wantFieldError(t, err, "theme", "options", "")

		// A nil change clears the override.
		g, err = s.cms.UpdateGlobal(no, "site", map[string]any{"tagline": nil, "theme": "light"})
		if err != nil || g.Data["tagline"] != "Hello" || g.Data["theme"] != "light" || !slices.Equal(g.Inherited, []string{"site_name", "tagline"}) {
			t.Errorf("UpdateGlobal: %+v, %v", g, err)
		}

		// Each site has its own history.
		revs, _, err := s.cms.Revisions(s.ctx(), content.GlobalSiteSubject("site", "no"), skriveri.RevisionOptions{})
		if err != nil || len(revs) != 2 || revs[0].Data["theme"] != "light" || revs[0].Data["site_name"] != nil {
			t.Fatalf("site no's history: %v, %v", revs, err)
		}
		if def, _, _ := s.cms.Revisions(s.ctx(), content.GlobalSubject("site"), skriveri.RevisionOptions{}); len(def) != 1 {
			t.Errorf("the default site's history = %v", def)
		}
		res, err := s.cms.RestoreRevision(s.ctx(), revs[1].ID)
		if err != nil || res.Global.Site != "no" || res.Global.Data["tagline"] != "Hei" {
			t.Errorf("restoring site no's revision: %+v, %v", res, err)
		}
		if en, _ := s.cms.Global(s.ctx(), "site"); en.Data["tagline"] != "Hello" {
			t.Errorf("restoring site no's revision changed the default site's: %v", en.Data)
		}

		// A set not in a site has the default site's values there, and
		// cannot be saved in it.
		footer, err := s.cms.Global(no, "footer")
		if err != nil || footer.Site != "" {
			t.Errorf("footer in no: %+v, %v", footer, err)
		}
		_, err = s.cms.SaveGlobal(no, "footer", map[string]any{"title": "Bunn"})
		wantFieldError(t, err, "site", "site", `global set "footer" is not in site "no": it is in en`)
	})
}

func TestRestoringADeletedLocalisation(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := multiSite(t, driver...)
		st, _ := s.cms.Store()
		col, _ := st.Collections().Find(s.ctx(), "blog")
		col.Revisions = true
		if err := st.Collections().Save(s.ctx(), col); err != nil {
			t.Fatal(err)
		}
		orig := s.post(t, "hello", "Hello", "")
		loc, err := s.cms.LocalizeEntry(s.ctx(), orig.ID, "no")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.cms.DeleteEntry(s.ctx(), loc.ID); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.cms.DeletedEntries(s.ctx(), "blog"); len(got) != 0 {
			t.Errorf("deleted in en = %v", got)
		}
		no := s.in(t, s.ctx(), "no")
		deleted, err := s.cms.DeletedEntries(no, "blog")
		if err != nil || len(deleted) != 1 || deleted[0].Site != "no" || deleted[0].Origin != orig.ID {
			t.Fatalf("deleted in no = %v, %v", deleted, err)
		}
		// Restored from the default site's context, it goes back to no.
		res, err := s.cms.RestoreRevision(s.ctx(), deleted[0].ID)
		if err != nil || res.Entry.Site != "no" || res.Entry.Origin != orig.ID || res.Entry.Slug != "hello" {
			t.Errorf("restored: %+v, %v", res, err)
		}
	})
}

func TestEntryURLsOfHostSites(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	writeFile(t, s.dir, "sites.yaml", "en:\n  url: https://example.com\nno:\n  url: https://example.no/\nde:\n  url: https://example.com/de\n")
	s.inSites(t, "blog", "en", "no", "de")
	for _, tc := range []struct{ site, want string }{
		{"en", "https://example.com/blog/hello"},
		{"no", "https://example.no/blog/hello"},
		{"de", "https://example.com/de/blog/hello"},
	} {
		e := s.save(t, &content.Entry{Collection: "blog", Site: tc.site, Slug: "hello", Data: map[string]any{"title": "Hello"}})
		if got, _ := s.cms.EntryURL(s.ctx(), e); got != tc.want {
			t.Errorf("URL in %s = %q, want %q", tc.site, got, tc.want)
		}
	}
}

func TestDoctorReportsSiteProblems(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := multiSite(t, driver...)
		s.inSites(t, "pages", "en", "sv")
		st, _ := s.cms.Store()
		orig := s.post(t, "hello", "Hello", "")
		raw := func(e *content.Entry) {
			t.Helper()
			if err := st.Entries().Save(s.ctx(), e); err != nil {
				t.Fatal(err)
			}
		}
		// Two localisations of one entry in one site, an origin that is
		// gone, entries in an undefined site, and in a site the collection
		// is not in.
		raw(&content.Entry{Collection: "blog", Site: "no", Origin: orig.ID, Slug: "a", Data: map[string]any{"title": "A"}})
		dup := &content.Entry{Collection: "blog", Site: "no", Origin: orig.ID, Slug: "b", Data: map[string]any{"title": "B"}}
		raw(dup)
		gone := &content.Entry{Collection: "blog", Site: "no", Origin: content.NewID(), Slug: "c", Data: map[string]any{"title": "C"}}
		raw(gone)
		raw(&content.Entry{Collection: "blog", Site: "fi", Slug: "d", Data: map[string]any{"title": "D"}})
		raw(&content.Entry{Collection: "pages", Site: "no", Slug: "e", Data: map[string]any{"title": "E"}})

		var messages []string
		for _, p := range s.cms.Problems(s.ctx()) {
			messages = append(messages, p.Message)
		}
		all := strings.Join(messages, "\n")
		for _, want := range []string{
			`collection "pages" lists site "sv", which is not defined: use en, no`,
			`are both localisations of ` + orig.ID + ` in site "no"`,
			"entry " + gone.ID + ` in site "no" is a localisation of ` + gone.Origin + `, which is not an entry`,
			`collection "blog" has entries in site "fi", which is not defined`,
			`collection "pages" has entries in site "no", but the collection is not in that site`,
		} {
			if !strings.Contains(all, want) {
				t.Errorf("problems lack %q:\n%s", want, all)
			}
		}
		if len(messages) != 5 {
			t.Errorf("%d problems, want 5:\n%s", len(messages), all)
		}
		if driver == nil {
			s.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains(filepath.Join("collections", "blog", "fi"))
		}
	})
}

func TestTermsAreSharedBySites(t *testing.T) {
	t.Parallel()
	s := taxonomySite(t)
	writeFile(t, s.dir, "sites.yaml", twoSites)
	s.inSites(t, "blog", "en", "no")
	s.save(t, &content.Entry{Collection: "blog", Slug: "a", Data: map[string]any{"title": "A", "topics": []any{"go"}}})
	s.save(t, &content.Entry{Collection: "blog", Site: "no", Slug: "a", Data: map[string]any{"title": "A", "topics": []any{"go"}}})
	n, err := s.cms.TermUsage(s.ctx(), "tags", "go")
	if err != nil || n != 2 {
		t.Errorf("TermUsage = %d, %v; want both sites' entries", n, err)
	}
	changed, err := s.cms.RenameTerm(s.ctx(), "tags", "go", "golang", false)
	if err != nil || changed != 2 {
		t.Errorf("RenameTerm changed %d, %v; want both sites' entries", changed, err)
	}
}

// Assets are shared: a file used only by a translation is in use, and the
// panel's link to it opens the translation in its own site.
func TestAssetsAreSharedBySites(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := multiSite(t, append([]laraveltest.Option{laraveltest.FakeDisk("public")}, driver...)...)
		en := s.save(t, &content.Entry{Collection: "blog", Slug: "a", Data: map[string]any{"title": "A", "images": []any{"images/a.png"}}})
		no := s.save(t, &content.Entry{Collection: "blog", Site: "no", Origin: en.ID, Slug: "a", Data: map[string]any{"title": "Ei", "images": []any{"images/a.png", "images/no.png"}}})

		refs, err := s.cms.AssetReferences(s.ctx(), "images/a.png")
		if err != nil || len(refs) != 2 || refs[0].ID != en.ID || refs[1].ID != no.ID || refs[0].Site != "" || refs[1].Site != "no" {
			t.Fatalf("references of a.png = %+v, %v; want both sites' entries", refs, err)
		}
		refs, err = s.cms.AssetReferences(s.ctx(), "images/no.png")
		if err != nil || len(refs) != 1 || refs[0].ID != no.ID {
			t.Fatalf("references of no.png = %+v, %v; want the translation", refs, err)
		}
		// Working in the default site doesn't hide the translation's use.
		refs, err = s.cms.AssetReferences(s.in(t, s.ctx(), "en"), "images/no.png")
		if err != nil || len(refs) != 1 {
			t.Fatalf("references of no.png in en = %+v, %v", refs, err)
		}
		edit := "/cp/collections/blog/" + no.ID
		asJSON(s.Client).Get("/cp/assets/references?path=images/no.png").AssertOK().
			AssertJSONPath("references.0.id", no.ID).AssertJSONPath("references.0.edit_url", edit)
		s.Client.WithoutRedirects().Get(edit).AssertRedirect(edit + "?site=no")
	})
}
