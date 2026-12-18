package skriveri_test

import (
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestPageTreePanel(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	client := asInertia(s.Client).WithoutRedirects()
	const base = "/cp/collections/blog/tree"
	client.Get(base).AssertNotFound()
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	col, err := st.Collections().Find(s.ctx(), "blog")
	if err != nil {
		t.Fatal(err)
	}
	col.Tree = true
	if err = st.Collections().Save(s.ctx(), col); err != nil {
		t.Fatal(err)
	}
	a := s.post(t, "alpha", "Alpha", content.StatusPublished)
	b := s.post(t, "beta", "Beta", content.StatusDraft)
	client.Get("/cp/collections/blog").AssertProp("collection.tree", true)
	client.Get(base).AssertOK().AssertInertia("PageTrees/Edit").AssertProp("items.0.title", "Alpha").AssertProp("can_edit", true)
	items := []content.PageTreeItem{{Entry: a.ID, Children: []content.PageTreeItem{{Entry: b.ID}}}}
	body := func() []byte {
		version := client.Get(base).Prop[string]("live_version")
		return jsonBody(t, map[string]any{"version": version, "items": items})
	}
	client.PutBody(base, "application/json", body()).AssertRedirect(base)
	client.Get(base).AssertProp("items.0.children.0.entry", b.ID).AssertProp("items.0.children.0.status", "draft")
	items[0].Children[0].Entry = a.ID
	client.From(base).PutBody(base, "application/json", body()).AssertRedirectBackWithErrors("items")
	client.PutBody(base, "application/json", []byte(`{"items":[],"site":"another"}`)).AssertStatus(400)
	client.Delete("/cp/collections/blog/" + a.ID).AssertRedirect("/cp/collections/blog/" + a.ID)
	client.Get(base).AssertProp("items.0.children.0.entry", b.ID)
}
