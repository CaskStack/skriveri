package content_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

// listFields has a replicator of text and image sets (the image set holds
// a grid of credits) and a grid of cast rows.
func listFields() []content.Field {
	return []content.Field{
		{Handle: "blocks", Type: "replicator", Sets: []content.FieldSet{
			{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "text"}}},
			{Handle: "image", Fields: []content.Field{
				{Handle: "caption", Type: "text"},
				{Handle: "credits", Type: "grid", Fields: []content.Field{{Handle: "name", Type: "text"}}},
			}},
		}},
		{Handle: "cast", Type: "grid", Fields: []content.Field{{Handle: "actor", Type: "text"}, {Handle: "type", Type: "text"}}},
	}
}

func text(body string) any { return map[string]any{"type": "text", "body": body} }

func image(caption string, credits ...string) any {
	m := map[string]any{"type": "image", "caption": caption}
	if len(credits) > 0 {
		rows := make([]any, len(credits))
		for i, c := range credits {
			rows[i] = map[string]any{"name": c}
		}
		m["credits"] = rows
	}
	return m
}

func texts(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = text(fmt.Sprintf("block %d", i))
	}
	return out
}

// itemLines prints a list field's item changes as "change old->new".
func itemLines(t *testing.T, changes []content.FieldChange, field string) []string {
	t.Helper()
	for _, ch := range changes {
		if ch.Field != field {
			continue
		}
		var out []string
		for _, c := range ch.Children {
			if c.Item == nil {
				t.Fatalf("child %s has no positions", c.Field)
			}
			out = append(out, fmt.Sprintf("%s %d->%d", c.Change, c.Item.Old, c.Item.New))
		}
		return out
	}
	return nil
}

func diffBlocks(t *testing.T, older, newer []any) []string {
	t.Helper()
	changes := content.DiffFields(map[string]any{"blocks": older}, map[string]any{"blocks": newer}, listFields(), nil)
	return itemLines(t, changes, "blocks")
}

func TestDiffListRemoveFromMiddle(t *testing.T) {
	older := texts(10)
	newer := append(append([]any{}, older[:2]...), older[3:]...)
	got := diffBlocks(t, older, newer)
	if want := []string{"removed 2->-1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	changes := content.DiffFields(map[string]any{"blocks": older}, map[string]any{"blocks": newer}, listFields(), nil)
	if f := changes[0].Children[0].Field; f != "blocks.2" {
		t.Errorf("a removed item is named by its older position, got %q", f)
	}
}

func TestDiffListInsertInMiddle(t *testing.T) {
	older := texts(10)
	newer := append(append(append([]any{}, older[:4]...), image("new")), older[4:]...)
	got := diffBlocks(t, older, newer)
	if want := []string{"added -1->4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDiffListReorderTwo(t *testing.T) {
	older := texts(5)
	newer := append([]any{}, older...)
	newer[1], newer[3] = newer[3], newer[1]
	got := diffBlocks(t, older, newer)
	// Swapping two items keeps three in place; the other two are two moves
	// of one item each, or one move of an item past the others: here a
	// longest common subsequence keeps 0, 1... and the rest are moved.
	for _, line := range got {
		if !strings.HasPrefix(line, "moved ") {
			t.Errorf("a reorder is moves, got %v", got)
		}
	}
	if len(got) == 0 || len(got) > 2 {
		t.Errorf("got %v, want one or two moves", got)
	}
	// Deterministic.
	for range 5 {
		if again := diffBlocks(t, older, newer); !reflect.DeepEqual(again, got) {
			t.Fatalf("not deterministic: %v and %v", got, again)
		}
	}
	// Moving the last block to the front is one move.
	moved := append([]any{older[4]}, older[:4]...)
	if got := diffBlocks(t, older, moved); !reflect.DeepEqual(got, []string{"moved 4->0"}) {
		t.Errorf("last to first: %v", got)
	}
	changes := content.DiffFields(map[string]any{"blocks": older}, map[string]any{"blocks": moved}, listFields(), nil)
	if c := changes[0].Children[0]; c.Change != content.ChangeMoved || c.Field != "blocks.0" || c.Children != nil || !reflect.DeepEqual(c.Old, c.New) {
		t.Errorf("moved item = %+v", c)
	}
}

func TestDiffListChangeOne(t *testing.T) {
	older := texts(10)
	newer := append([]any{}, older...)
	newer[6] = text("edited")
	changes := content.DiffFields(map[string]any{"blocks": older}, map[string]any{"blocks": newer}, listFields(), nil)
	if got := itemLines(t, changes, "blocks"); !reflect.DeepEqual(got, []string{"changed 6->6"}) {
		t.Errorf("got %v", got)
	}
	if got := changeLines(changes, ""); !reflect.DeepEqual(got, []string{"blocks changed", "  blocks.6 changed", "    blocks.6.body changed"}) {
		t.Errorf("got %v", got)
	}
}

func TestDiffListChangeOneRemoveAnother(t *testing.T) {
	older := texts(10)
	newer := append([]any{}, older[:3]...)
	newer = append(newer, older[4:]...) // block 3 removed
	newer[6] = text("edited")           // old 7 edited, now at 6
	changes := content.DiffFields(map[string]any{"blocks": older}, map[string]any{"blocks": newer}, listFields(), nil)
	got := itemLines(t, changes, "blocks")
	// Block 3 and old block 7 are leftovers of one kind: the edited block
	// pairs with the first of them, in order, so the report is one change
	// and one removal; which block is which is a guess no ids can settle,
	// but the numbers add up.
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	var changed, removed int
	for _, line := range got {
		switch {
		case strings.HasPrefix(line, "changed "):
			changed++
		case strings.HasPrefix(line, "removed "):
			removed++
		}
	}
	if changed != 1 || removed != 1 {
		t.Errorf("got %v, want one changed and one removed", got)
	}
	// Of different kinds there is no doubt.
	older2 := []any{text("a"), image("b"), text("c"), text("d")}
	newer2 := []any{text("a"), image("b2"), text("d")}
	if got := diffBlocks(t, older2, newer2); !reflect.DeepEqual(got, []string{"changed 1->1", "removed 2->-1"}) {
		t.Errorf("got %v", got)
	}
}

func TestDiffListKindsDoNotPair(t *testing.T) {
	older := []any{text("a"), image("b")}
	newer := []any{text("a"), text("b")}
	got := diffBlocks(t, older, newer)
	if want := []string{"added -1->1", "removed 1->-1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDiffGridRows(t *testing.T) {
	row := func(a string) any { return map[string]any{"actor": a, "type": "lead"} }
	older := map[string]any{"cast": []any{row("A"), row("B"), row("C"), row("D")}}
	changes := func(newer ...any) []string {
		return itemLines(t, content.DiffFields(older, map[string]any{"cast": newer}, listFields(), nil), "cast")
	}
	if got := changes(row("B"), row("C"), row("D")); !reflect.DeepEqual(got, []string{"removed 0->-1"}) {
		t.Errorf("remove the first: %v", got)
	}
	if got := changes(row("A"), row("B"), row("X"), row("C"), row("D")); !reflect.DeepEqual(got, []string{"added -1->2"}) {
		t.Errorf("insert: %v", got)
	}
	if got := changes(row("A"), row("B2"), row("C"), row("D")); !reflect.DeepEqual(got, []string{"changed 1->1"}) {
		t.Errorf("change: %v", got)
	}
	// A grid's field named "type" is an ordinary field: it decides nothing.
	if got := changes(row("A"), map[string]any{"actor": "B", "type": "cameo"}, row("C"), row("D")); !reflect.DeepEqual(got, []string{"changed 1->1"}) {
		t.Errorf("a field named type: %v", got)
	}
	ch := content.DiffFields(older, map[string]any{"cast": []any{row("A"), row("B2"), row("C"), row("D")}}, listFields(), nil)
	if got := changeLines(ch, ""); !reflect.DeepEqual(got, []string{"cast changed", "  cast.1 changed", "    cast.1.actor changed"}) {
		t.Errorf("got %v", got)
	}
}

func TestDiffListNested(t *testing.T) {
	older := []any{text("a"), image("pic", "Ann", "Bob", "Cy"), text("b")}
	newer := []any{text("a"), image("pic", "Ann", "Cy"), text("b")}
	changes := content.DiffFields(map[string]any{"blocks": older}, map[string]any{"blocks": newer}, listFields(), nil)
	want := []string{
		"blocks changed",
		"  blocks.1 changed",
		"    blocks.1.credits changed",
		"      blocks.1.credits.1 removed",
	}
	if got := changeLines(changes, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	credits := changes[0].Children[0].Children[0].Children[0]
	if credits.Item == nil || credits.Item.Old != 1 || credits.Item.New != -1 {
		t.Errorf("the credit's positions: %+v", credits.Item)
	}
	// An item removed above it moves the changed item's path with the
	// newer list, and the inner list is compared inside the pairing.
	newer2 := []any{image("pic", "Ann", "Cy"), text("b")}
	changes = content.DiffFields(map[string]any{"blocks": older}, map[string]any{"blocks": newer2}, listFields(), nil)
	want = []string{
		"blocks changed",
		"  blocks.0 changed",
		"    blocks.0.credits changed",
		"      blocks.0.credits.1 removed",
		"  blocks.0 removed",
	}
	if got := changeLines(changes, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDiffListWithoutDefinitions(t *testing.T) {
	older := map[string]any{"rows": []any{map[string]any{"n": "a"}, map[string]any{"n": "b"}, map[string]any{"n": "c"}}}
	newer := map[string]any{"rows": []any{map[string]any{"n": "a"}, map[string]any{"n": "c"}}}
	ch := content.DiffData(older, newer, []string{"rows"}, nil)
	if len(ch) != 1 || len(ch[0].Children) != 1 || ch[0].Children[0].Change != content.ChangeRemoved || ch[0].Children[0].Item.Old != 1 {
		t.Errorf("got %+v", ch)
	}
}

func TestDiffListLimits(t *testing.T) {
	older := texts(content.MaxListItems)
	// Remove from the middle of a full list.
	newer := append(append([]any{}, older[:250]...), older[251:]...)
	if got := diffBlocks(t, older, newer); !reflect.DeepEqual(got, []string{"removed 250->-1"}) {
		t.Errorf("500 items: %v", got)
	}
	// The worst case for the table: nothing in common but order.
	reversed := make([]any, len(older))
	for i := range older {
		reversed[len(older)-1-i] = older[i]
	}
	got := diffBlocks(t, older, reversed)
	if len(got) != content.MaxListItems-1 {
		t.Errorf("a reversed list of 500 reports %d changes, want 499 moves", len(got))
	}
	// Past the work bound (not reachable with stored data): still
	// answers, and still finds what was removed and added.
	big, bigger := make([]any, 3000), make([]any, 3000)
	for i := range big {
		big[i] = map[string]any{"n": fmt.Sprint(i)}
		bigger[i] = map[string]any{"n": fmt.Sprint(i + 1)}
	}
	ch := content.DiffData(map[string]any{"rows": big}, map[string]any{"rows": bigger}, []string{"rows"}, nil)
	if len(ch) != 1 || len(ch[0].Children) == 0 {
		t.Fatalf("beyond the bound: %d changes", len(ch))
	}
}
