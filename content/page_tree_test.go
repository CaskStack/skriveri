package content_test

import (
	"errors"
	"testing"

	"github.com/caskstack/skriveri/content"
)

func TestPageTreeCollectionRoutes(t *testing.T) {
	for _, route := range []string{"", "/{slug}", "/docs/{slug}"} {
		c := content.Collection{Handle: "pages", Route: route, Tree: true}
		data, err := c.EncodeYAML()
		if err != nil {
			t.Fatal(err)
		}
		got, err := content.ParseCollection("pages", data)
		if err != nil || !got.Tree || got.Route != route {
			t.Fatalf("collection %q round trip: %+v, %v", route, got, err)
		}
	}
	for _, route := range []string{"/pages", "/a/{slug}/b", "/{slug}/{slug}", "bad/{slug}", "/{year}/{slug}", "//docs/{slug}", "/docs/../{slug}", "/docs?x/{slug}"} {
		c := content.Collection{Handle: "pages", Route: route, Tree: true}
		if c.Check() == nil {
			t.Fatalf("accepted tree route %q", route)
		}
	}
	flat := content.Collection{Handle: "pages", Route: "/a/{slug}/b"}
	if err := flat.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestValidatePageTree(t *testing.T) {
	id := content.NewID()
	cycle := []content.PageTreeItem{{Entry: id}}
	cycle[0].Children = cycle
	for _, tree := range []*content.PageTree{
		nil, {Collection: "../pages"}, {Collection: "pages", Site: "../fr"},
		{Collection: "pages", Items: []content.PageTreeItem{{Entry: "invalid"}}},
		{Collection: "pages", Items: []content.PageTreeItem{{Entry: id}, {Entry: id}}},
		{Collection: "pages", Items: cycle},
	} {
		var invalid *content.ConfigError
		if err := content.ValidatePageTree(tree); !errors.As(err, &invalid) || invalid.Kind != content.KindPageTree {
			t.Fatalf("expected page tree configuration error, got %v", err)
		}
	}
	tree := &content.PageTree{Collection: "pages"}
	for range content.MaxPageTreeDepth {
		tree.Items = []content.PageTreeItem{{Entry: content.NewID(), Children: tree.Items}}
	}
	for range 1000 {
		tree.Items = append(tree.Items, content.PageTreeItem{Entry: content.NewID()})
	}
	if err := content.ValidatePageTree(tree); err != nil {
		t.Fatal(err)
	}
	tree.Items = []content.PageTreeItem{{Entry: content.NewID(), Children: tree.Items}}
	if err := content.ValidatePageTree(tree); err == nil {
		t.Fatal("accepted excessive depth")
	}
}
