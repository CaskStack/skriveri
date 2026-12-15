package storagetest

import (
	"context"
	"errors"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func testFieldsets(t *testing.T, s storage.Store, ctx context.Context) {
	repo := s.Blueprints()
	sources, ok := repo.(storage.BlueprintSources)
	if !ok {
		t.Skip("driver does not provide editable blueprint sources")
	}
	set := &content.Blueprint{Handle: "shared", Fields: []content.Field{{Handle: "byline", Type: "text", Required: true}}}
	bp := &content.Blueprint{Handle: "story", Imports: []string{"shared"}, Fields: []content.Field{{Handle: "title", Type: "text"}}}
	invalid := func(err error) {
		t.Helper()
		var ce *content.ConfigError
		if !errors.As(err, &ce) {
			t.Fatalf("want configuration error, got %v", err)
		}
	}
	invalid(repo.Save(ctx, bp))
	invalid(sources.SaveFieldset(ctx, bp))
	invalid(sources.SaveFieldset(ctx, &content.Blueprint{Handle: "empty"}))
	if err := sources.SaveFieldset(ctx, set); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, bp); err != nil {
		t.Fatal(err)
	}
	other := bp.Clone()
	other.Handle = "post"
	if err := repo.Save(ctx, other); err != nil {
		t.Fatal(err)
	}

	defs, err := sources.Sources(ctx)
	if err != nil || len(defs) != 2 || defs[0].Handle != "post" || len(defs[0].Imports) != 1 || len(defs[0].Fields) != 1 {
		t.Fatalf("sources: %+v %v", defs, err)
	}
	defs[0].Imports[0] = "mutated"
	sets, err := sources.Fieldsets(ctx)
	if err != nil || len(sets) != 1 {
		t.Fatalf("fieldsets: %+v %v", sets, err)
	}
	sets[0].Fields[0].Handle = "mutated"
	all, err := repo.All(ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("expanded list: %+v %v", all, err)
	}
	for _, b := range all {
		if len(b.Imports) != 0 || len(b.Fields) != 2 || b.Fields[0].Handle != "byline" {
			t.Fatalf("expanded blueprint: %+v", b)
		}
		if _, err := b.Validate(content.NewFieldTypes(), map[string]any{"title": "News"}); err == nil {
			t.Fatal("imported required field ignored")
		}
	}
	// Neither side of a naming collision can be saved. Both blueprints
	// must still work after rejection, and see the next valid edit.
	collision := set.Clone()
	collision.Fields[0].Handle = "title"
	invalid(sources.SaveFieldset(ctx, collision))
	collision = bp.Clone()
	collision.Fields[0].Handle = "byline"
	invalid(repo.Save(ctx, collision))
	sets, err = sources.Fieldsets(ctx)
	if err != nil || len(sets) != 1 || sets[0].Fields[0].Handle != "byline" {
		t.Fatalf("fieldset changed: %+v %v", sets, err)
	}
	set.Fields[0].Display = "Written by"
	if err := sources.SaveFieldset(ctx, set); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post", "story"} {
		b, err := repo.Find(ctx, name)
		if err != nil || len(b.Fields) != 2 || b.Fields[0].Display != "Written by" || b.Fields[1].Handle != "title" {
			t.Fatalf("refresh %s: %+v %v", name, b, err)
		}
	}
}
