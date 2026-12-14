package storage_test

import (
	"reflect"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func TestCopyNavigations(t *testing.T) {
	ctx := t.Context()
	src, dst := openFlat(t), openFlat(t)
	for _, site := range []string{"", "fr"} {
		n := &content.Navigation{Handle: "main", Site: site, Items: []content.NavigationItem{{Entry: content.NewID()}}}
		if err := src.Navigations().Save(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if _, err := storage.Copy(ctx, dst, src); err != nil {
			t.Fatal(err)
		}
	}
	want, err := src.Navigations().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, err := dst.Navigations().All(ctx)
	if err != nil || len(got) != 2 || !reflect.DeepEqual(got, want) {
		t.Fatalf("copied menus: %+v, %v", got, err)
	}
}

func TestNavigationValidation(t *testing.T) {
	for _, url := range []string{"/page?q=1#top", "#here", "http://example.com", "https://example.com", "mailto:editor@example.com", "tel:+123"} {
		if !content.ValidNavigationURL(url) {
			t.Errorf("rejected %q", url)
		}
	}
	for _, url := range []string{"//host", "/\\host", "javascript:alert(1)", "JaVaScRiPt:alert(1)", "data:text/plain,x", " https://example.com", "https://", "http:bad", "/\n/host", "file:///a"} {
		if content.ValidNavigationURL(url) {
			t.Errorf("accepted %q", url)
		}
	}
	link := content.NavigationItem{Label: "Home", URL: "/"}
	for _, n := range []*content.Navigation{
		nil, {Handle: "../x"}, {Handle: "main", Site: "../x"},
		{Handle: "main", Items: []content.NavigationItem{{URL: "/"}}},
		{Handle: "main", Items: []content.NavigationItem{{Entry: "bad"}}},
		{Handle: "main", Items: []content.NavigationItem{{Label: "Home", URL: "/", Entry: content.NewID()}}},
		{Handle: "main", Items: []content.NavigationItem{{Label: "Home"}}},
	} {
		if err := content.ValidateNavigation(n); err == nil {
			t.Errorf("accepted invalid menu %+v", n)
		}
	}
	n := &content.Navigation{Handle: "main"}
	for range content.MaxNavigationItems {
		n.Items = append(n.Items, link)
	}
	if err := content.ValidateNavigation(n); err != nil {
		t.Fatal(err)
	}
	n.Items[0].Children = []content.NavigationItem{link}
	if err := content.ValidateNavigation(n); err == nil {
		t.Error("accepted too many items")
	}
	n.Items = nil
	for range content.MaxNavigationDepth {
		link.Children = n.Items
		n.Items = []content.NavigationItem{link}
	}
	if err := content.ValidateNavigation(n); err != nil {
		t.Fatal(err)
	}
	link.Children = n.Items
	n.Items = []content.NavigationItem{link}
	if err := content.ValidateNavigation(n); err == nil {
		t.Error("accepted too many levels")
	}
}
