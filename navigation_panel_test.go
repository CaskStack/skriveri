package skriveri_test

import (
	"github.com/caskstack/skriveri/content"
	"os"
	"path/filepath"
	"testing"
)

func TestNavigationPanel(t *testing.T) {
	t.Parallel()
	s := newSite(t)
	e := s.post(t, "hello", "Hello", content.StatusPublished)
	client := asInertia(s.Client).WithoutRedirects()
	const base = "/cp/navigation"
	client.Get(base).AssertOK().AssertInertia("Navigation/Index").AssertProp("nav.navigation", true).AssertProp("can_create", true)
	client.Get(base+"/create").AssertOK().AssertInertia("Navigation/Edit").AssertProp("creating", true).AssertProp("entries", []any{})
	m := content.Navigation{Handle: "main", Title: "Main", Items: []content.NavigationItem{{Label: "Home", URL: "/", Children: []content.NavigationItem{{Entry: e.ID}}}}}
	client.PostBody(base, "application/json", jsonBody(t, m)).AssertRedirect(base + "/main/edit")
	client.From(base+"/create").PostBody(base, "application/json", jsonBody(t, m)).AssertRedirectBackWithErrors("handle")
	client.Get(base+"/main/edit").AssertOK().AssertInertia("Navigation/Edit").AssertProp("menu.items.0.children.0.entry", e.ID).AssertProp("entries.0.id", e.ID).AssertProp("entries.0.title", "Hello")
	version := client.Get(base + "/main/edit").Prop[string]("live_version")
	update := func() []byte {
		return jsonBody(t, map[string]any{"version": version, "handle": m.Handle, "title": m.Title, "items": m.Items})
	}
	m.Items[0].URL = "javascript:void(0)"
	client.From(base+"/main/edit").PutBody(base+"/main", "application/json", update()).AssertRedirectBackWithErrors("items")
	m.Items[0].URL = "/updated"
	client.PutBody(base+"/main", "application/json", update()).AssertRedirect(base + "/main/edit")
	got, err := s.cms.Navigation(s.ctx(), "main")
	if err != nil || got.Items[0].URL != "/updated" {
		t.Fatalf("updated menu = %v, %v", got, err)
	}
	client.Delete(base + "/main").AssertRedirect(base)
	client.Get(base + "/main/edit").AssertStatus(404)
	if _, err := s.cms.Entry(s.ctx(), e.ID); err != nil {
		t.Fatal(err)
	}
}

func TestNavigationTransferPreservesConfiguration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const yaml = "# Site owner's notes\ntitle: Main\nitems: [{label: Home, url: /}]\n"
	writeFile(t, dir, "navigation/main.yaml", yaml)
	client, _ := newCMS(t, dir, nil, onDatabase()...)
	for _, cmd := range []string{"skriveri:import ", "skriveri:export "} {
		client.Command(cmd + dir).AssertSuccessful()
		b, err := os.ReadFile(filepath.Join(dir, "navigation/main.yaml"))
		if err != nil || string(b) != yaml {
			t.Fatalf("%s rewrote a shared menu: %s, %v", cmd, b, err)
		}
	}
	out := t.TempDir()
	client.Command("skriveri:export " + out + " --json").AssertSuccessful()
	if _, err := os.Stat(filepath.Join(out, "navigation/main.yaml")); err != nil {
		t.Fatal(err)
	}
}
