package skriveri_test

import (
	"errors"
	"testing"
	"time"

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
