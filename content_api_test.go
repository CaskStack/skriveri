package skriveri_test

import (
	"path/filepath"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

const apiBlog = "/api/v1/entries/blog"

func contentSite(t *testing.T, tree bool, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	if tree {
		col := &content.Collection{Handle: "blog", Title: "Blog", Dated: true, Tree: true, Route: "/blog/{slug}"}
		if err := content.SaveCollection(filepath.Join(dir, "collections", "blog.yaml"), col); err != nil {
			t.Fatal(err)
		}
	}

	cms := skriveri.New()
	cms.Extend(&fakeExtension{roles: fakeRoles{"reader": {"view blog entries"}}})
	t.Cleanup(func() { _ = cms.Close() })
	with = append(with, laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false"}))
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			role := web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				return next(r.WithContext(withRoles(r, r.Header.Get("X-Roles"))))
			})
			cms.ContentRoutes(route.Middleware(role), map[string][]string{"blog": {"title", "content"}})
		}},
	}, with...)
	return &site{Client: client, cms: cms, dir: dir}
}

func TestContentAPIPublicationAndFields(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := contentSite(t, false, driver...)
		s.TravelTo(day)
		api := s.WithHeader("X-Roles", "reader")
		api.Get(apiBlog).AssertOK().AssertExactJSON(map[string]any{
			"data": []any{}, "meta": map[string]int{"page": 1, "per_page": 20, "total": 0},
		})
		dated(s, t, "old", "Old", "", day.Add(-time.Hour), nil)
		live := dated(s, t, "live", "Live", "", day, map[string]any{"content": "*Hello*", "summary": "Private notes"})
		dated(s, t, "draft", "Draft", content.StatusDraft, day, nil)
		soon := day.Add(time.Hour)
		dated(s, t, "soon", "Soon", content.StatusPublished, soon, nil)
		copy := live.Clone()
		copy.Data["title"] = "Pending edits"
		if _, err := s.cms.SaveWorkingCopy(s.ctx(), copy, s.cms.WorkingCopyBase(live), time.Time{}); err != nil {
			t.Fatal(err)
		}

		row := map[string]any{"slug": "live", "date": day.Format(time.RFC3339), "fields": map[string]any{"title": "Live", "content": "*Hello*"}}
		api.Get(apiBlog+"/live").AssertOK().AssertHeader("Cache-Control", "no-store").AssertExactJSON(map[string]any{"data": row})
		api.Get(apiBlog+"?per_page=1").AssertOK().AssertHeader("Cache-Control", "no-store").AssertExactJSON(map[string]any{
			"data": []any{row}, "meta": map[string]int{"page": 1, "per_page": 1, "total": 2},
		})
		api.Get(apiBlog+"?per_page=1&page=2").AssertOK().AssertJSONPath("data.0.slug", "old").AssertJSONPath("meta.page", 2)
		api.Get(apiBlog + "?per_page=100&page=1000000").AssertOK().AssertExactJSON(map[string]any{
			"data": []any{}, "meta": map[string]int{"page": 1000000, "per_page": 100, "total": 2},
		})
		for _, slug := range []string{"draft", "soon", "missing"} {
			api.Get(apiBlog+"/"+slug).AssertNotFound().AssertJSONPath("error.code", "not_found")
		}
		s.TravelTo(soon)
		api.Get(apiBlog).AssertOK().AssertJSONPath("meta.total", 3).AssertJSONPath("data.0.slug", "soon")
		api.Get(apiBlog + "/soon").AssertOK()
	})
}

func TestContentAPIAccess(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := contentSite(t, false, driver...)
		s.post(t, "live", "Secret", content.StatusPublished)
		s.save(t, &content.Entry{Collection: "pages", Slug: "about", Data: map[string]any{"title": "Secret"}})
		for _, path := range []string{apiBlog, apiBlog + "/live"} {
			s.WithHeader("X-Roles", "reader").Get(path).AssertOK()
			s.Get(path).AssertNotFound().AssertHeader("Cache-Control", "no-store").AssertJSONPath("error.code", "not_found").AssertDontSee("Secret").AssertDontSee("view blog entries")
		}
		// Even an actor with all abilities cannot read an unlisted collection.
		for _, path := range []string{"/api/v1/entries/pages", "/api/v1/entries/pages/about"} {
			s.WithHeader("X-Roles", "super").Get(path).AssertNotFound().AssertJSONPath("error.code", "not_found")
		}
	})
}

func TestContentAPIHiddenAncestor(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := contentSite(t, true, driver...)
		root := s.post(t, "guide", "Guide", content.StatusPublished)
		leaf := s.post(t, "start", "Start", content.StatusPublished)
		wantAllowed(t, "save tree", s.cms.SavePageTree(s.ctx(), &content.PageTree{Collection: "blog", Items: []content.PageTreeItem{{Entry: root.ID, Children: []content.PageTreeItem{{Entry: leaf.ID}}}}}))
		api := s.WithHeader("X-Roles", "reader")
		api.Get(apiBlog + "/start").AssertOK()
		root.Status = content.StatusDraft
		s.save(t, root)
		api.Get(apiBlog + "/start").AssertNotFound()
		api.Get(apiBlog).AssertOK().AssertJSONPath("meta.total", 0).AssertJSONCount("data", 0)
	})
}

func TestContentAPIRoutesAndQueries(t *testing.T) {
	t.Parallel()
	publicSite(t, blogRoutes()).Get(apiBlog).AssertNotFound()
	s := contentSite(t, false)
	s.post(t, "live", "Live", content.StatusPublished)
	api := s.WithHeader("X-Roles", "reader")
	for _, q := range []string{"?page=0", "?page=1000001", "?page=-1", "?page=%2B1", "?page=18446744073709551616", "?per_page=4294967296", "?page=", "?page=1&page=2", "?per_page=0", "?per_page=101", "?per_page=x", "?site=*", "?status=draft", "?fields=summary", "?skriveri_preview=secret", "/live?page=1"} {
		api.Get(apiBlog+q).AssertBadRequest().AssertHeader("Cache-Control", "no-store").AssertJSONPath("error.code", "invalid_query").AssertDontSee("secret")
	}
	api.PostJSON(apiBlog, map[string]any{}).AssertMethodNotAllowed()
	api.Delete(apiBlog + "/live").AssertMethodNotAllowed()
	api.Get(apiBlog + "/live").AssertOK()
}
