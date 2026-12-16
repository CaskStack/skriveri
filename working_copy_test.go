package skriveri_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func TestWorkingCopySchedule(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := rolesSite(t, driver...)
		now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
		s.TravelTo(now)
		ctx := s.ctx()
		s.Command("schedule:list").AssertSuccessful().AssertOutputContains("skriveri.publish-due")
		c := s.cms
		e := s.post(t, "live", "Live", content.StatusPublished)
		draft := e.Clone()
		draft.Data["title"] = "Private"
		draft.Slug = "new"
		editor, publisher := s.as("editor"), s.as("publisher")
		w, err := c.SaveWorkingCopy(editor, draft, c.WorkingCopyBase(e), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.PublishWorkingCopy(editor, e.ID, w.Version); err == nil {
			t.Fatal("editor published")
		}
		due := now.Add(time.Hour)
		if _, err = c.SaveWorkingCopy(editor, draft, w.Version, due); err == nil {
			t.Fatal("editor scheduled")
		}
		scheduled, err := c.SaveWorkingCopy(publisher, draft, w.Version, due)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.DiscardWorkingCopy(editor, e.ID, scheduled.Version); err == nil {
			t.Fatal("editor discarded approved update")
		}
		if _, err = c.SaveWorkingCopy(editor, draft, scheduled.Version, time.Time{}); err == nil {
			t.Fatal("editor changed approved update")
		}
		if _, err = c.PublishWorkingCopy(publisher, e.ID, w.Version); !errors.Is(err, storage.ErrWorkingCopyConflict) {
			t.Fatalf("old version: %v", err)
		}
		if n, err := c.PublishDue(ctx); n != 0 || err != nil {
			t.Fatalf("early: %d %v", n, err)
		}
		if live, err := c.PublishedBySlug(ctx, "blog", "live"); err != nil || live.Data["title"] != "Live" {
			t.Fatalf("live: %v %v", live, err)
		}
		if _, err = c.PublishedBySlug(ctx, "blog", "new"); !errors.Is(err, storage.ErrNotFound) {
			t.Fatal("draft leaked")
		}
		s.TravelTo(due)
		for _, want := range []int{1, 0} {
			got := decode[map[string]int](t, s.Command("skriveri:publish-due --json").AssertSuccessful())
			if got["published"] != want {
				t.Fatalf("due: %v", got)
			}
		}
		if live, err := c.PublishedBySlug(ctx, "blog", "new"); err != nil || live.Data["title"] != "Private" {
			t.Fatalf("promoted: %v %v", live, err)
		}
		if w, err := c.WorkingCopy(ctx, e.ID); err != nil || w != nil {
			t.Fatalf("leftover %v %v", w, err)
		}
	})
}

func TestWorkingCopyConflicts(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		c, ctx := s.cms, s.ctx()
		now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
		s.TravelTo(now)
		e := s.post(t, "original", "Original", content.StatusPublished)
		s.post(t, "taken", "Taken", content.StatusPublished)
		draft := e.Clone()
		draft.Slug = "taken"
		w, err := c.SaveWorkingCopy(ctx, draft, "", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.PublishWorkingCopy(ctx, e.ID, w.Version); err == nil {
			t.Fatal("published duplicate slug")
		}
		if current, err := c.WorkingCopy(ctx, e.ID); err != nil || current == nil || current.Version != w.Version {
			t.Fatalf("lost failed draft %v %v", current, err)
		}
		draft.Slug = "changed"
		results := make(chan error, 2)
		for range 2 {
			go func() { _, err := c.SaveWorkingCopy(ctx, draft, w.Version, now.Add(time.Hour)); results <- err }()
		}
		a, b := <-results, <-results
		if a == nil {
			a, b = b, a
		}
		if b != nil || !errors.Is(a, storage.ErrWorkingCopyConflict) {
			t.Fatalf("competing updates %v %v", a, b)
		}
		w, err = c.WorkingCopy(ctx, e.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.DeleteEntry(ctx, e.ID); !errors.Is(err, storage.ErrWorkingCopyConflict) {
			t.Fatalf("deleted with copy %v", err)
		}
		e.Data["title"] = "Newer"
		s.save(t, e)
		other := s.post(t, "other", "Other", content.StatusPublished)
		other.Data["title"] = "Updated"
		if _, err = c.SaveWorkingCopy(ctx, other, "", now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		s.TravelTo(now.Add(time.Hour))
		if n, err := c.PublishDue(ctx); n != 1 || !errors.Is(err, storage.ErrWorkingCopyConflict) {
			t.Fatalf("due %d %v", n, err)
		}
		if live, err := c.Entry(ctx, e.ID); err != nil || live.Data["title"] != "Newer" {
			t.Fatalf("overwritten %v %v", live, err)
		}
		if err = c.DiscardWorkingCopy(ctx, e.ID, w.Version); err != nil {
			t.Fatal(err)
		}
		if err = c.DeleteEntry(ctx, e.ID); err != nil {
			t.Fatal(err)
		}
	})
}

// Storage damage can leave one or more snapshots unreadable. Recoverable
// failures must identify the entries without exposing private draft values.
func TestPublishDueIsolatesDamagedWorkingCopies(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
		s.TravelTo(now)
		ctx := s.ctx()
		schedule := func(slug string, when time.Time) string {
			t.Helper()
			e := s.post(t, slug, "Live", content.StatusPublished)
			e.Data["title"] = "Updated"
			if _, err := s.cms.SaveWorkingCopy(ctx, e, "", when); err != nil {
				t.Fatal(err)
			}
			return e.ID
		}
		at := now.Add(time.Hour)
		first := schedule("first", at)
		good := schedule("good", at)
		last := schedule("last", at)
		later := schedule("later", at.Add(time.Hour))
		for _, id := range []string{first, last} {
			// A valid JSON object also exercises JSONB drivers.
			data := `{"PublishAt":"private draft"}`
			if driver != nil {
				if _, err := db.Exec(ctx, "update skriveri_working_copies set snapshot = ? where entry_id = ?", data, id); err != nil {
					t.Fatal(err)
				}
			} else {
				if id == first {
					data = "{"
				}
				dir := filepath.Join(filepath.Dir(s.dir), "."+filepath.Base(s.dir)+"-working-copies")
				if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
		s.TravelTo(at)
		check := func(message string) {
			t.Helper()
			if !strings.Contains(message, first) || !strings.Contains(message, last) || strings.Contains(message, "private draft") {
				t.Fatalf("damaged copy diagnostics: %s", message)
			}
		}
		s.Command("skriveri:doctor --json").AssertExitCode(1).AssertOutputContains(first).AssertOutputContains(last)
		report := decode[failure](t, s.Command("skriveri:publish-due --json").AssertExitCode(1)).Error
		if report["published"] != float64(1) || report["code"] != "failed" {
			t.Fatalf("partial publication: %v", report)
		}
		check(report["message"].(string))
		n, err := s.cms.PublishDue(ctx)
		if n != 0 || err == nil {
			t.Fatalf("retry: %d %v", n, err)
		}
		check(err.Error())
		for id, want := range map[string]string{first: "Live", good: "Updated", last: "Live", later: "Live"} {
			if e, err := s.cms.Entry(ctx, id); err != nil || e.Data["title"] != want {
				t.Fatalf("entry %s: %v %v", id, e, err)
			}
		}
	})
}
