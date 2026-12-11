package content_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
)

// keptBlueprint has a replicator of text and image sets (the image set
// holds a grid of credits with a replicator of notes) and a group.
func keptBlueprint() *content.Blueprint {
	return &content.Blueprint{Handle: "page", Fields: []content.Field{
		{Handle: "title", Type: "text"},
		{Handle: "seo", Type: "group", Fields: []content.Field{{Handle: "description", Type: "text"}}},
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "text", Required: true}}},
			{Handle: "image", Fields: []content.Field{
				{Handle: "caption", Type: "text"},
				{Handle: "credits", Type: "grid", Fields: []content.Field{
					{Handle: "name", Type: "text"},
					{Handle: "notes", Type: "replicator", Sets: []content.FieldSet{
						{Handle: "plain", Fields: []content.Field{{Handle: "text", Type: "text"}}},
					}},
				}},
			}},
		}},
		{Handle: "extra", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "text"}}},
		}},
	}}
}

func video(url string) map[string]any {
	return map[string]any{"type": "video", "url": url, "length": int64(90), "tags": []any{"a", "b"}, "meta": map[string]any{"k": "v"}}
}

func TestAnUnknownSetIsKeptOnlyWhenTheStoredEntryHoldsItUnchanged(t *testing.T) {
	bp, types := keptBlueprint(), content.NewFieldTypes()
	stored := map[string]any{"title": "T", "blocks": []any{
		map[string]any{"type": "text", "body": "a"},
		video("https://example.com/v"),
		map[string]any{"type": "text", "body": "b"},
	}}
	held := content.HeldSetsOf(types, bp.Fields, stored)
	if held.Len() != 1 {
		t.Fatalf("held = %d", held.Len())
	}

	// Sent back unchanged, in its position, exactly as stored: its keys
	// and values are not normalised, so what is stored is what is kept.
	in := content.CloneData(stored)
	got, err := bp.ValidateKeeping(types, in, held)
	if err != nil {
		t.Fatalf("held set refused: %v", err)
	}
	if !reflect.DeepEqual(got["blocks"], stored["blocks"]) {
		t.Errorf("blocks = %#v, want %#v", got["blocks"], stored["blocks"])
	}
	// The set returned is the stored one, even when it arrives with
	// numbers and lists as JSON decodes them.
	fromJSON := content.CloneData(stored)
	set := fromJSON["blocks"].([]any)[1].(map[string]any)
	set["length"], set["tags"] = float64(90), []any{"a", "b"}
	got, err = bp.ValidateKeeping(types, fromJSON, held)
	if err != nil || !reflect.DeepEqual(got["blocks"], stored["blocks"]) {
		t.Errorf("from JSON: %v\n%#v", err, got["blocks"])
	}
	// The returned set shares nothing with the stored one.
	got["blocks"].([]any)[1].(map[string]any)["meta"].(map[string]any)["k"] = "changed"
	if stored["blocks"].([]any)[1].(map[string]any)["meta"].(map[string]any)["k"] != "v" {
		t.Error("the kept set shares its values with the stored entry")
	}
	// A key order of its own does not matter, nor does a time written as
	// text, as a form of the same value.
	reordered := map[string]any{"meta": map[string]any{"k": "v"}, "tags": []any{"a", "b"}, "length": int64(90), "url": "https://example.com/v", "type": "video"}
	if _, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{reordered}}, held); err != nil {
		t.Errorf("reordered keys: %v", err)
	}

	// Without the stored entry, the same data is refused, and the error
	// says which types exist.
	_, err = bp.ValidateKeeping(types, in, nil)
	assertErrors(t, err, []string{`blocks.1.type set_type names no set of this field: use one of "text", "image"; got "video"`})
	if !strings.Contains(err.Error(), "kept only when the stored entry already holds it unchanged") {
		t.Errorf("the error does not say how a set is kept: %v", err)
	}
	// A new set of the same type, a changed one, one of another type, and
	// one that is held at another field, are all refused.
	for name, bad := range map[string]map[string]any{
		"new":     {"type": "video", "url": "https://example.com/other"},
		"changed": func() map[string]any { v := video("https://example.com/v"); v["length"] = int64(91); return v }(),
		"extra":   func() map[string]any { v := video("https://example.com/v"); v["more"] = true; return v }(),
		"typo":    {"type": "vidoe", "url": "https://example.com/v"},
		"missing": {"url": "https://example.com/v", "length": int64(90), "tags": []any{"a", "b"}, "meta": map[string]any{"k": "v"}},
		"empty":   {"type": "", "url": "x"},
		"number":  {"type": float64(3)},
	} {
		_, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{bad}}, held)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		var verr *content.ValidationError
		if ok := asValidation(err, &verr); !ok || len(verr.Errors) != 1 || verr.Errors[0].Field != "blocks.0.type" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The same set in another field is a different field: refused.
	if _, err := bp.ValidateKeeping(types, map[string]any{"extra": []any{video("https://example.com/v")}}, held); err == nil {
		t.Error("a set held by blocks was kept in extra")
	}
}

// A held set is kept as often as the stored entry holds it: a copy beyond
// that is a new set of an unknown type, refused with a message that says
// how many are held and how many the save has.
func TestAKeptSetIsKeptAsOftenAsItIsHeld(t *testing.T) {
	bp, types := keptBlueprint(), content.NewFieldTypes()
	v := video("https://example.com/v")
	held := content.HeldSetsOf(types, bp.Fields, map[string]any{"blocks": []any{v, map[string]any{"type": "text", "body": "a"}}})
	if held.Len() != 1 || held.Count("blocks", v) != 1 {
		t.Fatalf("held = %d, count = %d", held.Len(), held.Count("blocks", v))
	}
	_, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{video("https://example.com/v"), video("https://example.com/v"), video("https://example.com/v")}}, held)
	assertErrors(t, err, []string{"blocks.1.type set_copy", "blocks.2.type set_copy"})
	if msg := err.Error(); !strings.Contains(msg, `the stored entry holds 1 set of type "video" equal to this one here (in "blocks"); this save has 3`) {
		t.Errorf("the error does not say why: %v", err)
	}
	// One validation's use of a held set does not count against the next.
	for range 2 {
		if _, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{video("https://example.com/v")}}, held); err != nil {
			t.Errorf("the one copy held: %v", err)
		}
	}

	// Two equal sets held: two are kept, a third is refused.
	two := content.HeldSetsOf(types, bp.Fields, map[string]any{"blocks": []any{v, video("https://example.com/v")}})
	if two.Len() != 2 || two.Count("blocks", v) != 2 {
		t.Fatalf("held = %d, count = %d", two.Len(), two.Count("blocks", v))
	}
	if _, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{video("https://example.com/v"), map[string]any{"type": "text", "body": "x"}, video("https://example.com/v")}}, two); err != nil {
		t.Errorf("both held copies: %v", err)
	}
	_, err = bp.ValidateKeeping(types, map[string]any{"blocks": []any{video("https://example.com/v"), video("https://example.com/v"), video("https://example.com/v")}}, two)
	assertErrors(t, err, []string{"blocks.2.type set_copy"})
	if !strings.Contains(err.Error(), "holds 2 sets of type \"video\"") || !strings.Contains(err.Error(), "this save has 3") {
		t.Errorf("error = %v", err)
	}

	// Several data maps (a global set's values and those it inherits):
	// each set as often as the map holding it most often holds it.
	both := content.HeldSetsOf(types, bp.Fields, map[string]any{"blocks": []any{v}}, map[string]any{"blocks": []any{v, v}}, map[string]any{"blocks": []any{v}})
	if both.Count("blocks", v) != 2 {
		t.Errorf("count across data maps = %d, want 2", both.Count("blocks", v))
	}
}

// A kept set inside a grid's replicator may move to another row of the
// grid, or of another set holding it, since that is the same field by
// definition path; it may not be copied into another row.
func TestAKeptSetMovesWithinItsFieldButIsNotCopied(t *testing.T) {
	bp, types := keptBlueprint(), content.NewFieldTypes()
	note := map[string]any{"type": "sticker", "emoji": "x"}
	image := func(credits ...any) map[string]any {
		return map[string]any{"type": "image", "caption": "c", "credits": credits}
	}
	credit := func(name string, notes ...any) map[string]any { return map[string]any{"name": name, "notes": notes} }
	stored := map[string]any{"blocks": []any{image(credit("Ann", note), credit("Bob"))}}
	held := content.HeldSetsOf(types, bp.Fields, stored)

	// Moved to Bob's row, and to another image's credits: kept.
	for name, data := range map[string]map[string]any{
		"another row":   {"blocks": []any{image(credit("Ann"), credit("Bob", note))}},
		"another image": {"blocks": []any{image(credit("Ann")), image(credit("Cy", note))}},
	} {
		if _, err := bp.ValidateKeeping(types, data, held); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Copied into Bob's row: refused, with the path of the copy.
	_, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{image(credit("Ann", note), credit("Bob", note))}}, held)
	assertErrors(t, err, []string{"blocks.0.credits.1.notes.0.type set_copy"})

	// A revision restored over the stored entry keeps as many as it holds.
	revision := map[string]any{"blocks": []any{image(credit("Ann", note, note), credit("Bob", note))}}
	got, dropped := content.PruneDataKeeping(types, bp.Fields, revision, held)
	if want := []string{"blocks.0.credits.0.notes.1", "blocks.0.credits.1.notes.0"}; !reflect.DeepEqual(dropped, want) {
		t.Errorf("dropped = %v, want %v (got %#v)", dropped, want, got)
	}
}

func asValidation(err error, target **content.ValidationError) bool {
	v, ok := err.(*content.ValidationError)
	if ok {
		*target = v
	}
	return ok
}

func TestAKeptSetDoesNotHideOtherProblems(t *testing.T) {
	bp, types := keptBlueprint(), content.NewFieldTypes()
	stored := map[string]any{"blocks": []any{video("u")}}
	held := content.HeldSetsOf(types, bp.Fields, stored)
	_, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{
		video("u"),
		map[string]any{"type": "text"}, // missing body
		map[string]any{"type": "text", "body": "x", "z": 1}, // unknown key of a known set
		video("typo"),
	}}, held)
	assertErrors(t, err, []string{
		"blocks.1.body required",
		`blocks.2.z unknown is not a field of set "text"`,
		"blocks.3.type set_type",
	})
}

func TestAKeptSetIsFoundAtEveryDepth(t *testing.T) {
	bp, types := keptBlueprint(), content.NewFieldTypes()
	note := map[string]any{"type": "sticker", "emoji": "x", "size": int64(2)}
	stored := map[string]any{"blocks": []any{
		map[string]any{"type": "image", "caption": "c", "credits": []any{
			map[string]any{"name": "Ann", "notes": []any{map[string]any{"type": "plain", "text": "hi"}, note}},
			map[string]any{"name": "Bob", "notes": []any{note}},
		}},
	}}
	unknown := content.UnknownSets(types, bp.Fields, stored)
	if len(unknown) != 2 || unknown[0].Path != "blocks.0.credits.0.notes.1" || unknown[0].DefinitionPath != "blocks.image.credits.notes" || unknown[0].Type != "sticker" ||
		unknown[1].Path != "blocks.0.credits.1.notes.0" {
		t.Fatalf("UnknownSets = %+v", unknown)
	}
	held := content.HeldSetsOf(types, bp.Fields, stored)
	// A row removed and another reordered: the sets are still held.
	in := map[string]any{"blocks": []any{
		map[string]any{"type": "image", "caption": "c2", "credits": []any{
			map[string]any{"name": "Bob", "notes": []any{note, map[string]any{"type": "plain", "text": "new"}}},
		}},
	}}
	got, err := bp.ValidateKeeping(types, in, held)
	if err != nil {
		t.Fatal(err)
	}
	notes := got["blocks"].([]any)[0].(map[string]any)["credits"].([]any)[0].(map[string]any)["notes"].([]any)
	if !reflect.DeepEqual(notes[0], note) || notes[1].(map[string]any)["text"] != "new" {
		t.Errorf("notes = %#v", notes)
	}
	// A changed one deep inside is refused, with its path.
	in["blocks"].([]any)[0].(map[string]any)["credits"].([]any)[0].(map[string]any)["notes"] = []any{map[string]any{"type": "sticker", "emoji": "y", "size": int64(2)}}
	_, err = bp.ValidateKeeping(types, in, held)
	assertErrors(t, err, []string{"blocks.0.credits.0.notes.0.type set_type"})
}

func TestKeepingNeedsNoRegistryChanges(t *testing.T) {
	// The registry is shared by every save: a save that keeps sets leaves
	// it as it was, and a type registered later is seen at once.
	types := content.NewFieldTypes()
	bp := keptBlueprint()
	held := content.HeldSetsOf(types, bp.Fields, map[string]any{"blocks": []any{video("u")}})
	if _, err := bp.ValidateKeeping(types, map[string]any{"blocks": []any{video("u")}}, held); err != nil {
		t.Fatal(err)
	}
	if _, err := bp.Validate(types, map[string]any{"blocks": []any{video("u")}}); err == nil {
		t.Error("Validate kept a set no stored entry held")
	}
	if names := types.Names(); len(names) == 0 {
		t.Error("registry empty")
	}
}

func TestKeptSetsAreNotNormalisedWhenRead(t *testing.T) {
	types := content.NewFieldTypes()
	f := keptBlueprint().Fields[2]
	in := []any{
		map[string]any{"type": "video", "on": "2024-02-03", "at": time.Date(2024, 2, 3, 1, 2, 3, 0, time.UTC)},
		map[string]any{"type": "text", "body": "x"},
	}
	got, err := types.NormalizeStored(f, in)
	if err != nil {
		t.Fatalf("a stored set of an unknown type is an error: %v", err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Errorf("got %#v", got)
	}
	// An unknown set whose type is broken still is one.
	_, err = types.NormalizeStored(f, []any{map[string]any{"type": ""}, map[string]any{"body": "no type"}, map[string]any{"type": 4}})
	assertErrors(t, err, []string{"0.type set_type", "1.type required", "2.type type"})
}

func TestUnknownChildKeysAreRefusedAsUnknownTopLevelKeysAre(t *testing.T) {
	bp, types := keptBlueprint(), content.NewFieldTypes()
	stored := map[string]any{"title": "T", "old": "gone", "seo": map[string]any{"description": "d", "old": "gone"}, "blocks": []any{map[string]any{"type": "text", "body": "b", "old": "gone"}}}
	held := content.HeldSetsOf(types, bp.Fields, stored)
	_, err := bp.ValidateKeeping(types, stored, held)
	assertErrors(t, err, []string{
		`seo.old unknown is not a field of this group`,
		`blocks.0.old unknown is not a field of set "text"`,
		`old unknown is not a field of blueprint "page"`,
	})
}

func TestPruneDataKeepingKeepsOnlyHeldSets(t *testing.T) {
	bp, types := keptBlueprint(), content.NewFieldTypes()
	current := map[string]any{"blocks": []any{video("held")}}
	held := content.HeldSetsOf(types, bp.Fields, current)
	revision := map[string]any{"title": "T", "gone": "x", "blocks": []any{
		video("held"),
		video("other"),
		map[string]any{"type": "text", "body": "b", "old": 1},
		map[string]any{"type": "", "x": 1},
	}}
	got, dropped := content.PruneDataKeeping(types, bp.Fields, revision, held)
	if want := []string{"gone", "blocks.1", "blocks.2.old", "blocks.3"}; !reflect.DeepEqual(dropped, want) {
		t.Errorf("dropped = %v, want %v", dropped, want)
	}
	if blocks := got["blocks"].([]any); len(blocks) != 2 || blocks[0].(map[string]any)["url"] != "held" {
		t.Errorf("blocks = %#v", blocks)
	}
	// Without held sets it is PruneData.
	_, dropped = content.PruneData(types, bp.Fields, revision)
	if want := []string{"gone", "blocks.0", "blocks.1", "blocks.2.old", "blocks.3"}; !reflect.DeepEqual(dropped, want) {
		t.Errorf("PruneData dropped = %v, want %v", dropped, want)
	}
}
