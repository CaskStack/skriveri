package skriveri_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// keptProblems returns the problems that mention the set type "video",
// and fails the test on any problem that is not a warning about it but
// names the set or its rule.
func keptProblems(t *testing.T, s *site) []skriveri.Problem {
	t.Helper()
	var out []skriveri.Problem
	for _, p := range s.cms.Problems(s.ctx()) {
		if strings.Contains(p.Message, "set_type") || strings.Contains(p.Message, "names no set") {
			t.Errorf("a kept set is reported as %s: %+v", p.Kind, p)
		}
		if strings.Contains(p.Message, `"video"`) {
			out = append(out, p)
		}
	}

	return out
}

func TestAGlobalSetHoldingAKeptSetIsOnlyWarnedAbout(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		bp := &content.Blueprint{Handle: "settings", Fields: []content.Field{
			{Handle: "blocks", Type: content.ReplicatorFieldType, Sets: []content.FieldSet{{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "text"}}}}},
		}}
		if err := st.Blueprints().Save(s.ctx(), bp); err != nil {
			t.Fatal(err)
		}
		values := map[string]any{"blocks": []any{map[string]any{"type": "text", "body": "x"}, videoSet()}}
		if err := st.Globals().Save(s.ctx(), &content.GlobalValues{Handle: "settings", Data: values}); err != nil {
			t.Fatal(err)
		}
		got := keptProblems(t, s)
		if len(got) != 1 || got[0].Kind != skriveri.ProblemWarning || !strings.Contains(got[0].Message, `global set "settings"`) || !strings.Contains(got[0].Message, `"blocks.1"`) {
			t.Errorf("problems = %+v", got)
		}
		for _, p := range s.cms.Problems(s.ctx()) {
			if p.Kind == skriveri.ProblemInvalid {
				t.Errorf("an invalid problem: %+v", p)
			}
		}
		// skriveri:doctor prints the warning and succeeds.
		s.Command("skriveri:doctor").AssertSuccessful().AssertOutputContains(`"video"`)
	})
}

func TestAGlobalSetInheritingAKeptSetIsOnlyWarnedAbout(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := shelvesSite(t, driver...)
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		bp := &content.Blueprint{Handle: "site", Fields: []content.Field{
			{Handle: "site_name", Type: "text"},
			{Handle: "tagline", Type: "text"},
			{Handle: "blocks", Type: content.ReplicatorFieldType, Sets: []content.FieldSet{{Handle: "text", Fields: []content.Field{{Handle: "body", Type: "text"}}}}},
		}}
		if err := st.Blueprints().Save(s.ctx(), bp); err != nil {
			t.Fatal(err)
		}
		main := map[string]any{"site_name": "Acme", "blocks": []any{videoSet(), map[string]any{"type": "text", "body": "x"}}}
		if err := st.Globals().Save(s.ctx(), &content.GlobalValues{Handle: "site", Data: main}); err != nil {
			t.Fatal(err)
		}
		onB := map[string]any{"tagline": "Hei"}
		if err := st.Globals().Save(s.ctx(), &content.GlobalValues{Handle: "site", Site: "b", Data: onB}); err != nil {
			t.Fatal(err)
		}
		b := context.WithValue(s.ctx(), fakeShelfKey{}, "b")
		if got := keptProblems(t, s); len(got) != 1 || got[0].Kind != skriveri.ProblemWarning {
			t.Errorf("with shelf b inheriting the set: problems = %+v", got)
		}

		// Shelf b saves its own values, inheriting the set: accepted.
		if _, err := s.cms.SaveGlobal(b, "site", map[string]any{"tagline": "Hallo"}); err != nil {
			t.Fatalf("saving values that inherit a kept set: %v", err)
		}
		// Shelf b holds a kept set of its own: a warning for each.
		g, err := s.cms.Global(b, "site")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(g.Data["blocks"].([]any)[0], videoRead()) {
			t.Errorf("shelf b's inherited blocks = %#v", g.Data["blocks"])
		}
		own := map[string]any{"tagline": "Hei", "blocks": []any{videoSet()}}
		if err := st.Globals().Save(s.ctx(), &content.GlobalValues{Handle: "site", Site: "b", Data: own}); err != nil {
			t.Fatal(err)
		}
		if got := keptProblems(t, s); len(got) != 2 || got[0].Kind != skriveri.ProblemWarning || got[1].Kind != skriveri.ProblemWarning {
			t.Errorf("with a kept set in each shelf: problems = %+v", got)
		}
		g, err = s.cms.Global(b, "site")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.cms.SaveGlobal(b, "site", g.Own()); err != nil {
			t.Errorf("saving shelf b's own kept set as read: %v", err)
		}
		for _, p := range s.cms.Problems(s.ctx()) {
			// The fake extension reports a problem of its own.
			if p.Kind == skriveri.ProblemInvalid && p.Path != "shelves.yaml" {
				t.Errorf("an invalid problem: %+v", p)
			}
		}
	})
}

// keptPriced is a set of an unknown type with a date and a decimal, as
// both drivers read one from a file that has "alpha: 2026-03-01" and
// "price: 1.50" (see content.KeptNumber).
func keptPriced() map[string]any {
	return map[string]any{"type": "video", "alpha": "2026-03-01", "price": json.Number("1.50"), "nested": map[string]any{"at": "2026-03-01T10:00:00Z", "n": json.Number("2.0")}}
}

// isKeptPriced reports whether got is keptPriced exactly. On MySQL it
// compares the values instead: MySQL's JSON column rewrites a number's
// text ("1.50" as 1.5), so there the number keeps its value but not its
// text (see Storage in docs/architecture.md).
func isKeptPriced(got any) bool {
	if strings.HasPrefix(os.Getenv("SKRIVERI_TEST_DATABASE_URL"), "mysql://") {
		set, ok := got.(map[string]any)
		return ok && content.SameData(set, keptPriced())
	}
	return reflect.DeepEqual(got, keptPriced())
}

func TestAKeptSetKeepsItsValuesThroughThePanel(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		e := s.save(t, &content.Entry{Collection: "docs", Slug: "priced", Data: map[string]any{"title": "Priced"}})
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		if s.cms.Config().Driver == skriveri.DriverDatabase {
			e.Data["blocks"] = []any{map[string]any{"type": "text", "body": "Before"}, keptPriced()}
			if err := st.Entries().Save(s.ctx(), e); err != nil {
				t.Fatal(err)
			}
		} else {
			// As a person, or an older blueprint, wrote the file.
			path := filepath.Join(s.dir, "collections", "docs", "priced.md")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text := strings.TrimSuffix(string(raw), "---\n") + "blocks:\n  - type: text\n    body: Before\n  - type: video\n    alpha: 2026-03-01\n    price: 1.50\n    nested:\n      at: 2026-03-01T10:00:00Z\n      n: 2.0\n---\n"
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := st.(interface{ Reload() error }).Reload(); err != nil {
				t.Fatal(err)
			}
		}
		before, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := before.Data["blocks"].([]any)[1]; !isKeptPriced(got) {
			t.Fatalf("the kept set reads as %#v, want %#v", got, keptPriced())
		}

		edit := "/cp/collections/docs/" + e.ID
		page := asInertia(s.with("all")).Get(edit).AssertOK().
			AssertProp("kept_sets.0.path", "blocks.1").
			AssertProp("entry.data.blocks.1.alpha", "2026-03-01").
			AssertProp("entry.data.blocks.1.nested.at", "2026-03-01T10:00:00Z")
		data := page.Prop[map[string]any]("entry.data")
		data["blocks"].([]any)[0].(map[string]any)["body"] = "Before, changed"
		s.Travel(time.Hour)
		asInertia(s.with("all")).WithoutRedirects().From(edit).
			PutBody(edit, "application/json", jsonBody(t, versioned(page.Prop[string]("live_version"), payload("priced", "published", nil, data)))).
			AssertRedirect(edit)

		after, err := st.Entries().Find(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		blocks := after.Data["blocks"].([]any)
		if blocks[0].(map[string]any)["body"] != "Before, changed" {
			t.Errorf("the neighbouring block was not saved: %#v", blocks[0])
		}
		if !isKeptPriced(blocks[1]) {
			t.Errorf("the kept set changed in storage:\ngot  %#v\nwant %#v", blocks[1], keptPriced())
		}
		if s.cms.Config().Driver != skriveri.DriverDatabase {
			raw, err := os.ReadFile(filepath.Join(s.dir, "collections", "docs", "priced.md"))
			if err != nil {
				t.Fatal(err)
			}
			if want := "  - type: video\n    alpha: 2026-03-01\n    price: 1.50\n    nested:\n      at: 2026-03-01T10:00:00Z\n      n: 2.0\n"; !strings.Contains(string(raw), want) {
				t.Errorf("the file after the save:\n%s\nwant it to hold, unchanged:\n%s", raw, want)
			}
		}
	})
}

// A revision holds a kept set's values in plain form; restoring it keeps
// the set as the entry stores it, text of its numbers included.
func TestRestoringARevisionKeepsAKeptSetAsStored(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := structuredSite(t, driver...)
		e := s.save(t, &content.Entry{Collection: "docs", Slug: "priced", Data: map[string]any{"title": "Priced"}})
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		e.Data["blocks"] = []any{keptPriced()}
		if err := st.Entries().Save(s.ctx(), e); err != nil {
			t.Fatal(err)
		}
		s.Travel(time.Minute)
		cur, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		cur.Data["title"] = "Second"
		s.save(t, cur)
		rev := s.revisions(t, content.EntrySubject("docs", e.ID))[0]
		if got := rev.Data["blocks"].([]any)[0].(map[string]any); got["alpha"] != "2026-03-01" || got["price"] != 1.5 {
			t.Errorf("the revision holds %#v", got)
		}
		s.Travel(time.Minute)
		cur.Data["title"] = "Third"
		s.save(t, cur)
		res, err := s.cms.RestoreRevision(s.ctx(), rev.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Dropped) != 0 || res.Entry.Data["title"] != "Second" {
			t.Errorf("restore: dropped %v, data %#v", res.Dropped, res.Entry.Data)
		}
		stored, err := st.Entries().Find(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !isKeptPriced(stored.Data["blocks"].([]any)[0]) {
			t.Errorf("after the restore the kept set is %#v", stored.Data["blocks"])
		}
	})
}
