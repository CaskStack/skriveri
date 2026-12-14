package skriveri_test

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
)

func TestPublicNavigationResolvesVisibleBranches(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		e := s.post(t, "before", "Before", content.StatusPublished)
		draft := s.post(t, "draft", "Draft", content.StatusDraft)
		future := s.save(t, &content.Entry{Collection: "blog", Slug: "later", Status: content.StatusPublished, Date: time.Now().Add(24 * time.Hour), Data: map[string]any{"title": "Later"}})
		deleted := s.post(t, "gone", "Gone", content.StatusPublished)
		child := []content.NavigationItem{{Label: "Child", URL: "/child", Data: map[string]any{"icon": "star"}}}
		n := &content.Navigation{Handle: "main", Title: "Main", Items: []content.NavigationItem{
			{Entry: draft.ID, Children: child}, {Entry: future.ID, Children: child}, {Entry: deleted.ID, Children: child},
			{Entry: e.ID, Children: child}, {Entry: e.ID, Label: "Custom"},
		}}
		wantAllowed(t, "save navigation", s.cms.SaveNavigation(s.ctx(), n))
		wantAllowed(t, "remove linked entry", s.cms.DeleteEntry(s.ctx(), deleted.ID))
		e.Slug = "after"
		e.Data["title"] = "After"
		s.save(t, e)
		links, err := s.cms.PublicNavigation(s.ctx(), "main")
		if err != nil || len(links) != 2 || links[0].URL != "/blog/after" || links[0].Label != "After" || links[1].Label != "Custom" {
			t.Fatalf("links = %+v, %v", links, err)
		}
		if children := links[0].Children; len(children) != 1 || children[0].URL != "/child" || children[0].Data["icon"] != "star" {
			t.Fatalf("children = %+v", children)
		}
	})
}

func TestNavigationViewFunction(t *testing.T) {
	t.Parallel()
	s := structSite(t, structViews(map[string]string{"p/nav.html": `{{range skriveriNavigation "main"}}<a href="{{.URL}}">{{.Label}}</a>{{else}}empty{{end}}`}))
	mustContain(t, s.page(t, "nav"), "empty")
	n := &content.Navigation{Handle: "main", Title: "Main", Items: []content.NavigationItem{{Label: "A & B", URL: "/team"}}}
	wantAllowed(t, "save menu", s.cms.SaveNavigation(s.ctx(), n))
	mustContain(t, s.page(t, "nav"), `<a href="/team">A &amp; B</a>`)
}
