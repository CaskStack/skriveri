package content_test

import (
	"github.com/caskstack/skriveri/content"
	"testing"
)

func TestNavigationTargets(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"/", "/blog?tag=cms#top", "#contact", "https://example.org/docs", "http://localhost:8080/", "mailto:editor@example.org", "tel:+12025550123"} {
		if !content.ValidNavigationURL(s) {
			t.Errorf("expected valid link %q", s)
		}
	}
	for _, s := range []string{"", "//example.org", "/\\example.org", "javascript:alert(1)", "data:text/html,test", "https://user@example.com", "https:bad", "/a\nb", "/a b"} {
		if content.ValidNavigationURL(s) {
			t.Errorf("accepted %q", s)
		}
	}
	for _, item := range []content.NavigationItem{{}, {Entry: "bad"}, {URL: "/"}, {URL: "/", Label: "Home", Entry: content.NewID()}} {
		if err := content.ValidateNavigation(&content.Navigation{Handle: "main", Items: []content.NavigationItem{item}}); err == nil {
			t.Errorf("accepted invalid item %+v", item)
		}
	}
}

func TestNavigationBounds(t *testing.T) {
	t.Parallel()
	leaf := content.NavigationItem{URL: "/", Label: "Home"}
	menu := &content.Navigation{Handle: "main"}
	for i := 0; i < content.MaxNavigationDepth; i++ {
		parent := leaf
		parent.Children = menu.Items
		menu.Items = []content.NavigationItem{parent}
	}
	if err := content.ValidateNavigation(menu); err != nil {
		t.Fatal(err)
	}
	menu.Items = []content.NavigationItem{{URL: "/", Label: "Next", Children: menu.Items}}
	if err := content.ValidateNavigation(menu); err == nil {
		t.Fatal("accepted another level")
	}
	menu.Items = make([]content.NavigationItem, content.MaxNavigationItems)
	for i := range menu.Items {
		menu.Items[i] = leaf
	}
	if err := content.ValidateNavigation(menu); err != nil {
		t.Fatal(err)
	}
	menu.Items[0].Children = []content.NavigationItem{leaf}
	if err := content.ValidateNavigation(menu); err == nil {
		t.Fatal("omitted child from item limit")
	}
}
