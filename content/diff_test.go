package content_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/content"
)

// changeLines prints changes and their children, indented, one per line.
func changeLines(changes []content.FieldChange, indent string) []string {
	var out []string
	for _, ch := range changes {
		line := indent + ch.Field + " " + ch.Change
		if ch.Lines != nil {
			line += fmt.Sprintf(" lines=%d", len(ch.Lines))
		}
		if ch.Added != nil {
			line += fmt.Sprintf(" +%v -%v", ch.Added, ch.Removed)
		}
		out = append(out, line)
		out = append(out, changeLines(ch.Children, indent+"  ")...)
	}
	return out
}

func TestDiffFieldsNested(t *testing.T) {
	bp := pageBlueprint(t)
	older := canonicalPage()
	newer := content.CloneData(older)
	newer["address"].(map[string]any)["city"] = "Bergen"
	delete(newer["address"].(map[string]any), "street")
	newer["cast"] = append(newer["cast"].([]any), map[string]any{"actor": "Carrie Fisher"})
	blocks := newer["blocks"].([]any)
	blocks[0].(map[string]any)["body"] = "Let's talk about the show.\nAnd more."
	blocks[1] = map[string]any{"type": "text", "body": "Now text"}
	blocks[2].(map[string]any)["enabled"] = nil
	delete(blocks[2].(map[string]any), "enabled")
	var asked []string
	long := func(f content.Field, defPath string) bool {
		asked = append(asked, defPath)
		return f.Type == "markdown"
	}
	got := changeLines(content.DiffFields(older, newer, bp.Fields, long), "")
	want := []string{
		"address changed",
		"  address.street removed",
		"  address.city changed",
		"cast changed",
		"  cast.1 added",
		"blocks changed",
		"  blocks.0 changed",
		"    blocks.0.body changed lines=2",
		// The image (1) was replaced by a text, so it is gone and a text
		// is new; the sign-up (2) lost its "enabled".
		"  blocks.1 added",
		"  blocks.2 changed",
		"    blocks.2.enabled removed",
		"  blocks.1 removed",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DiffFields:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(strings.Join(asked, ","), "blocks.text.body") {
		t.Errorf("longText was asked about %v", asked)
	}
	// A single-line Markdown change gets lines because longText says so.
	newer2 := content.CloneData(older)
	newer2["blocks"].([]any)[0].(map[string]any)["body"] = "Short"
	changes := content.DiffFields(older, newer2, bp.Fields, long)
	if body := changes[0].Children[0].Children[0]; body.Field != "blocks.0.body" || body.Lines == nil {
		t.Errorf("body = %+v", body)
	}
	if changes := content.DiffFields(older, newer2, bp.Fields, nil); changes[0].Children[0].Children[0].Lines != nil {
		t.Error("lines without longText")
	}

	// Removing rows; a changed grid row lists its fields; string lists
	// inside a set have their added and removed items.
	newer3 := content.CloneData(older)
	newer3["cast"] = []any{map[string]any{"actor": "Mark Hamill", "character": "Luke"}}
	newer3["blocks"] = []any{older["blocks"].([]any)[0], map[string]any{"type": "image", "photo": []string{"other.jpg"}, "caption": "The Night Manager"}}
	got = changeLines(content.DiffFields(older, newer3, bp.Fields, nil), "")
	want = []string{
		"cast changed",
		"  cast.0 changed",
		"    cast.0.character changed",
		"blocks changed",
		"  blocks.1 changed",
		"    blocks.1.photo changed +[other.jpg] -[night-manager.jpg]",
		"  blocks.2 removed",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DiffFields:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Added and removed compound values carry no children; values are plain.
	changes = content.DiffFields(nil, older, bp.Fields, nil)
	if len(changes) != 4 || changes[1].Children != nil || changes[1].Change != content.ChangeAdded {
		t.Errorf("from nothing: %+v", changes)
	}
	if _, ok := changes[3].New.([]any)[1].(map[string]any)["photo"].([]string); !ok {
		t.Errorf("not plain: %#v", changes[3].New)
	}
	// From an empty list (as plain form writes one) to rows.
	changes = content.DiffFields(map[string]any{"cast": []string{}}, map[string]any{"cast": []any{map[string]any{"actor": "A"}}}, bp.Fields, nil)
	if got := changeLines(changes, ""); strings.Join(got, "|") != "cast changed|  cast.0 added" {
		t.Errorf("from empty: %v", got)
	}
	// No change, no output, even across value forms.
	if changes := content.DiffFields(older, content.PlainData(older), bp.Fields, nil); len(changes) != 0 {
		t.Errorf("plain vs canonical: %+v", changes)
	}
}

func TestDiffDataNestedWithoutDefinitions(t *testing.T) {
	older := canonicalPage()
	newer := content.CloneData(older)
	newer["address"].(map[string]any)["city"] = "Bergen"
	newer["blocks"].([]any)[1].(map[string]any)["caption"] = "New caption"
	newer["blocks"].([]any)[2] = map[string]any{"type": "text", "body": "x"}
	got := changeLines(content.DiffData(older, newer, []string{"title", "address", "cast", "blocks"}, func(string) bool { return true }), "")
	want := []string{
		"address changed",
		"  address.city changed",
		"blocks changed",
		"  blocks.1 changed",
		"    blocks.1.caption changed",
		// A text replaced the sign-up: they are not the same kind of set.
		"  blocks.2 added",
		"  blocks.2 removed",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DiffData:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// longText is asked only of top-level fields, as before.
	ch := content.DiffData(map[string]any{"a": map[string]any{"b": "x"}}, map[string]any{"a": map[string]any{"b": "y"}}, nil, func(string) bool { return true })
	if len(ch) != 1 || ch[0].Lines != nil || ch[0].Children[0].Lines != nil {
		t.Errorf("nested long: %+v", ch)
	}
}
