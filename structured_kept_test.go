package skriveri_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// videoSet is a set of a type the docs blueprint does not have, as a
// developer's renamed or removed set leaves one behind.
func videoSet() map[string]any {
	return map[string]any{"type": "video", "enabled": false, "url": "https://example.com/v", "length": int64(90), "tags": []any{"a", "b"}, "meta": map[string]any{"k": "v"}}
}

// videoRead is videoSet as both drivers return it: a list of strings is a
// []string.
func videoRead() map[string]any {
	v := videoSet()
	v["tags"] = []string{"a", "b"}

	return v
}

// keptDoc saves a doc with a text, a video (stored behind the service's
// back, as an older blueprint left it), and another text.
func keptDoc(t *testing.T, s *site) *content.Entry {
	t.Helper()
	e := s.save(t, &content.Entry{Collection: "docs", Slug: "kept", Data: map[string]any{"title": "Kept", "blocks": []any{
		map[string]any{"type": "text", "body": "Before"},
		map[string]any{"type": "text", "body": "After"},
	}}})
	st, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	e.Data["blocks"] = []any{
		map[string]any{"type": "text", "body": "Before"},
		videoSet(),
		map[string]any{"type": "text", "body": "After"},
	}
	if err := st.Entries().Save(s.ctx(), e); err != nil {
		t.Fatal(err)
	}
	found, err := s.cms.Entry(s.ctx(), e.ID)
	if err != nil {
		t.Fatal(err)
	}

	return found
}

func validation(t *testing.T, err error) *content.ValidationError {
	t.Helper()
	var verr *content.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("got %v, want a validation error", err)
	}

	return verr
}

func TestASetWhoseTypeLeftTheBlueprintDoesNotBlockSaving(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc := keptDoc(t, s)

		// Saving the entry as it is, with another title: kept as it is.
		doc.Data["title"] = "Retitled"
		saved, err := s.cms.SaveEntry(s.ctx(), doc)
		if err != nil {
			t.Fatalf("saving an entry that holds a set of an unknown type: %v", err)
		}
		blocks := saved.Data["blocks"].([]any)
		if len(blocks) != 3 || !reflect.DeepEqual(blocks[1], videoRead()) {
			t.Errorf("blocks = %#v", blocks)
		}
		// So is saving with the set among others that change.
		blocks[0].(map[string]any)["body"] = "Changed"
		saved.Data["blocks"] = slices.Concat(blocks[:1], []any{map[string]any{"type": "text", "body": "New"}}, blocks[1:])
		saved, err = s.cms.SaveEntry(s.ctx(), saved)
		if err != nil {
			t.Fatal(err)
		}
		if got := saved.Data["blocks"].([]any); len(got) != 4 || !reflect.DeepEqual(got[2], videoRead()) {
			t.Errorf("blocks = %#v", got)
		}
		// ValidateEntry agrees.
		if err := s.cms.ValidateEntry(s.ctx(), saved); err != nil {
			t.Errorf("ValidateEntry: %v", err)
		}
	})
}

func TestASetOfAnUnknownTypeIsRefusedUnlessTheStoredEntryHoldsItUnchanged(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc := keptDoc(t, s)
		// A new entry with the set: refused, naming the types that exist.
		_, err := s.cms.SaveEntry(s.ctx(), &content.Entry{Collection: "docs", Slug: "new", Data: map[string]any{"title": "New", "blocks": []any{videoSet()}}})
		verr := validation(t, err)
		if len(verr.Errors) != 1 || verr.Errors[0].Field != "blocks.0.type" || verr.Errors[0].Rule != "set_type" ||
			!strings.Contains(verr.Errors[0].Message, `"text", "image", "quote"`) {
			t.Errorf("errors = %+v", verr.Errors)
		}
		// A changed set, a new one, and a typo, on the stored entry.
		for name, mutate := range map[string]func(blocks []any) []any{
			"changed": func(b []any) []any { b[1].(map[string]any)["url"] = "https://example.com/other"; return b },
			"typo":    func(b []any) []any { b[1].(map[string]any)["type"] = "vidoe"; return b },
			"new":     func(b []any) []any { return append(b, map[string]any{"type": "video", "url": "new"}) },
			"extra":   func(b []any) []any { b[1].(map[string]any)["more"] = true; return b },
		} {
			e := doc.Clone()
			e.Data["blocks"] = mutate(content.CloneData(map[string]any{"b": e.Data["blocks"]})["b"].([]any))
			_, err := s.cms.SaveEntry(s.ctx(), e)
			verr := validation(t, err)
			if len(verr.Errors) != 1 || verr.Errors[0].Rule != "set_type" {
				t.Errorf("%s: errors = %+v", name, verr.Errors)
			}
		}
		// The stored entry is unchanged by all of that.
		again, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil || !reflect.DeepEqual(again.Data, doc.Data) {
			t.Errorf("stored entry changed: %v\n%#v", err, again.Data)
		}
		// A set whose type is missing, empty, or not a string is refused
		// even where a stored set looks the same.
		for name, set := range map[string]map[string]any{
			"missing": {"url": "https://example.com/v"},
			"empty":   {"type": "", "url": "https://example.com/v"},
			"number":  {"type": 5},
		} {
			e := doc.Clone()
			e.Data["blocks"] = []any{set}
			if err := validation(t, errOf(s.cms.SaveEntry(s.ctx(), e))); len(err.Errors) != 1 || !strings.HasPrefix(err.Errors[0].Field, "blocks.0.type") {
				t.Errorf("%s: %+v", name, err.Errors)
			}
		}
	})
}

func TestAGlobalSetAndATermKeepASetOfAnUnknownType(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		// settings has no replicator: use a term's blueprint? Neither has
		// one, so swap the blueprint of the settings global set.
		bp := &content.Blueprint{Handle: "settings", Fields: []content.Field{
			{Handle: "blocks", Type: content.ReplicatorFieldType, Sets: []content.FieldSet{{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "text"}}}}},
		}}
		if err := st.Blueprints().Save(s.ctx(), bp); err != nil {
			t.Fatal(err)
		}
		values := map[string]any{"blocks": []any{videoSet(), map[string]any{"type": "text", "body": "x"}}}
		if err := st.Globals().Save(s.ctx(), &content.GlobalValues{Handle: "settings", Data: values}); err != nil {
			t.Fatal(err)
		}
		g, err := s.cms.Global(s.ctx(), "settings")
		if err != nil {
			t.Fatal(err)
		}
		data := g.Own()
		data["blocks"].([]any)[1].(map[string]any)["body"] = "y"
		if _, err := s.cms.SaveGlobal(s.ctx(), "settings", data); err != nil {
			t.Fatalf("a global set holding an unknown set: %v", err)
		}
		for _, p := range s.cms.Problems(s.ctx()) {
			if p.Kind != skriveri.ProblemWarning && strings.Contains(p.Path, "settings") {
				t.Errorf("a global set holding a kept set is a problem: %+v", p)
			}
		}
		g, _ = s.cms.Global(s.ctx(), "settings")
		if got := g.Own()["blocks"].([]any); !reflect.DeepEqual(got[0], videoRead()) || got[1].(map[string]any)["body"] != "y" {
			t.Errorf("blocks = %#v", got)
		}
		data = g.Own()
		data["blocks"] = append(data["blocks"].([]any), map[string]any{"type": "video", "url": "new"})
		if err := validation(t, errOf(s.cms.SaveGlobal(s.ctx(), "settings", data))); len(err.Errors) != 1 || err.Errors[0].Rule != "set_type" {
			t.Errorf("a new unknown set in a global set: %+v", err.Errors)
		}
	})
}

func TestThePanelSaysWhichSetsAreKeptAndSavesThemBackUnchanged(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc := keptDoc(t, s)
		edit := "/cp/collections/docs/" + doc.ID
		page := asInertia(s.with("all")).Get(edit).AssertOK().
			AssertProp("kept_sets.0.path", "blocks.1").
			AssertProp("kept_sets.0.field", "blocks").
			AssertProp("kept_sets.0.type", "video").
			AssertProp("entry.data.blocks.1.url", "https://example.com/v").
			AssertProp("entry.data.blocks.1.type", "video")
		if msg := page.Prop[string]("kept_sets.0.message"); !strings.Contains(msg, "no longer in the blueprint") {
			t.Errorf("message = %q", msg)
		}
		// A page without any has an empty list.
		other := s.save(t, &content.Entry{Collection: "docs", Slug: "plain", Data: map[string]any{"title": "Plain"}})
		asInertia(s.with("all")).Get("/cp/collections/docs/"+other.ID).AssertOK().AssertProp("kept_sets", []any{})
		asInertia(s.with("all")).Get("/cp/collections/docs/create").AssertOK().AssertProp("kept_sets", []any{})

		// Sending the page's data back, with a new title, saves.
		s.Travel(time.Hour)
		data := page.Prop[map[string]any]("entry.data")
		data["title"] = "Retitled"
		asInertia(s.with("all")).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("kept", "published", nil, data)))).
			AssertRedirect(edit)
		again, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil {
			t.Fatal(err)
		}
		if again.Data["title"] != "Retitled" || !reflect.DeepEqual(again.Data["blocks"], doc.Data["blocks"]) {
			t.Errorf("after the panel's save:\n%#v", again.Data)
		}
		page = asInertia(s.with("all")).Get(edit).AssertOK()
		// Changing the set in the browser is refused, with the error on its
		// type.
		data = page.Prop[map[string]any]("entry.data")
		data["blocks"].([]any)[1].(map[string]any)["url"] = "https://example.com/hacked"
		asInertia(s.with("all")).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("kept", "published", nil, data)))).
			AssertRedirectBackWithErrors("data.blocks.1.type")
	})
}

func TestProblemsWarnAboutASetWhoseTypeLeftTheBlueprint(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc := keptDoc(t, s)
		var got []skriveri.Problem
		for _, p := range s.cms.Problems(s.ctx()) {
			if strings.Contains(p.Message, `"video"`) {
				got = append(got, p)
			}
		}
		if len(got) != 1 {
			t.Fatalf("problems = %+v", s.cms.Problems(s.ctx()))
		}
		p := got[0]
		if p.Kind != skriveri.ProblemWarning || !strings.Contains(p.Path, "kept") && !strings.Contains(p.Path, doc.ID) ||
			!strings.Contains(p.Message, `"blocks.1"`) || !strings.Contains(p.Message, `entry "kept" of collection "docs"`) {
			t.Errorf("problem = %+v", p)
		}
	})
}

func TestRestoringARevisionKeepsASetTheCurrentEntryStillHolds(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc := keptDoc(t, s)
		// The revision that holds the set: a save of the entry as it is.
		s.Travel(time.Minute)
		doc.Data["title"] = "Second"
		doc = s.save(t, doc)
		withSet := s.revisions(t, content.EntrySubject("docs", doc.ID))[0]
		s.Travel(time.Minute)
		doc.Data["title"] = "Third"
		s.save(t, doc)

		// The current entry holds the set: the restore keeps it.
		res, err := s.cms.RestoreRevision(s.ctx(), withSet.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Dropped) != 0 || !reflect.DeepEqual(res.Entry.Data["blocks"].([]any)[1], videoRead()) || res.Entry.Data["title"] != "Second" {
			t.Errorf("restore: dropped %v, data %#v", res.Dropped, res.Entry.Data)
		}

		// An editor removes the set; restoring the revision that has it
		// drops it, as before, and says so.
		s.Travel(time.Minute)
		cur := res.Entry
		cur.Data["blocks"] = []any{cur.Data["blocks"].([]any)[0], cur.Data["blocks"].([]any)[2]}
		s.save(t, cur)
		res, err = s.cms.RestoreRevision(s.ctx(), withSet.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(res.Dropped, []string{"blocks.1"}) || len(res.Entry.Data["blocks"].([]any)) != 2 {
			t.Errorf("restore without the set: dropped %v, data %#v", res.Dropped, res.Entry.Data)
		}
	})
}

func TestAKeptSetWithDatesSurvivesAPanelRoundTrip(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		e := s.save(t, &content.Entry{Collection: "docs", Slug: "dated", Data: map[string]any{"title": "Dated"}})
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		e.Data["blocks"] = []any{map[string]any{
			"type": "event", "on": time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC), "at": time.Date(2024, 5, 1, 10, 30, 0, 0, time.UTC),
			"nested": []any{map[string]any{"when": time.Date(2023, 1, 2, 3, 4, 5, 0, time.UTC)}},
		}}
		if err := st.Entries().Save(s.ctx(), e); err != nil {
			t.Fatal(err)
		}
		before, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		edit := "/cp/collections/docs/" + e.ID
		page := asInertia(s.with("all")).Get(edit).AssertOK().AssertProp("kept_sets.0.type", "event")
		data := page.Prop[map[string]any]("entry.data")
		data["title"] = "Retitled"
		asInertia(s.with("all")).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("dated", "published", nil, data)))).
			AssertRedirect(edit)
		after, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Data["title"] != "Retitled" || !reflect.DeepEqual(after.Data["blocks"], before.Data["blocks"]) {
			t.Errorf("the dates did not survive:\nbefore %#v\nafter  %#v", before.Data["blocks"], after.Data["blocks"])
		}
	})
}

func TestTheHistoryComparesBlocksByContent(t *testing.T) {
	t.Parallel()
	s := structuredSite(t)
	text := func(body string) any { return map[string]any{"type": "text", "body": body} }
	doc := s.save(t, &content.Entry{Collection: "docs", Slug: "history", Data: map[string]any{"title": "H", "blocks": []any{text("a"), text("b"), text("c"), text("d")}}})
	s.Travel(time.Minute)
	// Block 2 (index 1) removed, and the last two swapped places.
	doc.Data["blocks"] = []any{text("a"), text("d"), text("c")}
	s.save(t, doc)
	list := s.revisions(t, content.EntrySubject("docs", doc.ID))
	res := asJSON(s.with("all")).Get("/cp/revisions/" + list[1].ID + "?against=current").AssertOK()
	var diff struct {
		Diff struct {
			Changes []map[string]any `json:"changes"`
		} `json:"diff"`
	}
	if err := json.Unmarshal([]byte(res.Body), &diff); err != nil {
		t.Fatal(err)
	}
	if len(diff.Diff.Changes) != 1 {
		t.Fatalf("changes = %v", diff.Diff.Changes)
	}
	kids := diff.Diff.Changes[0]["children"].([]any)
	var got []string
	for _, k := range kids {
		m := k.(map[string]any)
		pos := func(key string) string {
			if m[key] == nil {
				return "-"
			}
			return fmt.Sprint(m[key])
		}
		got = append(got, fmt.Sprintf("%s %s %s->%s", m["change"], m["label"], pos("old_position"), pos("new_position")))
	}
	// b is gone; of c and d, one stayed and the other moved.
	if len(got) != 2 || !strings.HasPrefix(got[0], "moved ") && !strings.HasPrefix(got[1], "moved ") ||
		!slices.Contains(got, "removed 2nd set (Text) 1->-") {
		t.Errorf("children = %v", got)
	}
}

func TestPatchingAnEntryThatHoldsAKeptSetKeepsTheSet(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		doc := keptDoc(t, s)

		// Patches that touch known values, around the kept set: it is
		// saved back exactly as stored, in its place.
		got, err := s.patchEntry(t, doc.ID, `[
			{"op": "set", "path": "title", "value": "Patched"},
			{"op": "set", "path": "blocks.2.body", "value": "Changed after"},
			{"op": "insert", "path": "blocks", "index": 0, "value": {"type": "text", "body": "First of all"}}
		]`)
		if err != nil {
			t.Fatalf("PatchEntry: %v", err)
		}
		want := []any{
			map[string]any{"type": "text", "body": "First of all"},
			map[string]any{"type": "text", "body": "Before"},
			videoRead(),
			map[string]any{"type": "text", "body": "Changed after"},
		}
		if got.Data["title"] != "Patched" || !reflect.DeepEqual(got.Data["blocks"], want) {
			t.Errorf("after the patch:\n%#v", got.Data)
		}
		stored, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil || !reflect.DeepEqual(stored.Data["blocks"], want) {
			t.Errorf("stored after the patch: %v\n%#v", err, stored.Data)
		}

		// The kept set stays in the entry's history and in the problems.
		if n := len(s.cms.Problems(s.ctx())); n != 1 {
			t.Errorf("Problems = %v, want the one warning for the kept set", s.cms.Problems(s.ctx()))
		}

		// Removing a neighbour, or moving the kept set, keeps it too; a
		// patch cannot change inside it (nothing describes its values) or
		// make a set of that type.
		got, err = s.patchEntry(t, doc.ID, `[{"op": "remove", "path": "blocks.0"}, {"op": "move", "path": "blocks", "from": 1, "to": 0}]`)
		if err != nil {
			t.Fatalf("PatchEntry: %v", err)
		}
		blocks := got.Data["blocks"].([]any)
		if len(blocks) != 3 || !reflect.DeepEqual(blocks[0], videoRead()) {
			t.Errorf("after moving it: %#v", blocks)
		}
		if _, err := s.patchEntry(t, doc.ID, `[{"op": "set", "path": "blocks.0.url", "value": "https://example.com/hacked"}]`); err == nil {
			t.Error("a patch changed a value inside a kept set")
		}
		if _, err := s.patchEntry(t, doc.ID, `[{"op": "insert", "path": "blocks", "value": {"type": "video", "url": "new"}}]`); err == nil {
			t.Error("a patch added a set of a type the blueprint lacks")
		}
		again, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil || !reflect.DeepEqual(again.Data["blocks"], blocks) {
			t.Errorf("a refused patch changed the entry: %v\n%#v", err, again.Data["blocks"])
		}
	})
}

// A save may hold a kept set as often as the stored entry holds it, no
// more: tripling it through the service, an agent, or the control panel
// is refused, saying how many are held, as a patch's insert is refused.
func TestASaveCannotCopyAKeptSet(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := patchSite(t, "", driver...)
		doc := keptDoc(t, s)
		video := doc.Data["blocks"].([]any)[1]
		tripled := func() map[string]any {
			data := content.CloneData(doc.Data)
			data["blocks"] = []any{video, map[string]any{"type": "text", "body": "x"}, video, video}
			return data
		}

		e := doc.Clone()
		e.Data = tripled()
		_, err := s.cms.SaveEntry(s.ctx(), e)
		verr := validation(t, err)
		if len(verr.Errors) != 2 || verr.Errors[0].Field != "blocks.2.type" || verr.Errors[1].Field != "blocks.3.type" || verr.Errors[0].Rule != "set_copy" {
			t.Fatalf("errors = %+v", verr.Errors)
		}
		if msg := verr.Errors[0].Message; !strings.Contains(msg, `the stored entry holds 1 set of type "video" equal to this one here (in "blocks"); this save has 3`) {
			t.Errorf("message = %q", msg)
		}

		// Moving it is still a save of what is stored.
		e = doc.Clone()
		e.Data["blocks"] = []any{video, map[string]any{"type": "text", "body": "x"}}
		if _, err := s.cms.SaveEntry(s.ctx(), e); err != nil {
			t.Fatalf("moving the kept set: %v", err)
		}
		doc, err = s.cms.Entry(s.ctx(), doc.ID)
		if err != nil {
			t.Fatal(err)
		}

		// An agent's update_entry.
		raw, err := json.Marshal(tripled())
		if err != nil {
			t.Fatal(err)
		}
		var data map[string]any
		_ = json.Unmarshal(raw, &data)
		out, isErr := mcpCall(t, s, "update_entry", map[string]any{"if_version": skriveri.EntryVersion(doc), "id": doc.ID, "data": data})
		if !isErr || !strings.Contains(fmt.Sprint(out), "set_copy") || !strings.Contains(fmt.Sprint(out), "this save has 3") {
			t.Errorf("update_entry tripling a kept set = %v, %v", isErr, out)
		}

		// The control panel.
		edit := "/cp/collections/docs/" + doc.ID
		asInertia(s.with("all")).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(skriveri.EntryVersion(doc), payload("kept", "published", nil, data)))).
			AssertRedirectBackWithErrors("data.blocks.2.type", "data.blocks.3.type")

		after, err := s.cms.Entry(s.ctx(), doc.ID)
		if err != nil || !reflect.DeepEqual(after.Data["blocks"], doc.Data["blocks"]) {
			t.Errorf("a refused save changed the entry: %v\n%#v", err, after.Data["blocks"])
		}
	})
}
