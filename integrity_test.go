package skriveri_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func checkConflict(t *testing.T, err error, expected, actual string) {
	t.Helper()
	var conflict *skriveri.VersionConflictError
	if !errors.Is(err, skriveri.ErrVersionConflict) || !errors.As(err, &conflict) ||
		conflict.Code() != "version_conflict" || conflict.Expected != expected || conflict.Actual != actual {
		t.Fatalf("want conflict from %q to %q, got %#v", expected, actual, err)
	}
}

func TestIntegrityProtectedEntryEdits(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := rolesSite(t, driver...)
		s.TravelTo(time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC))
		e := s.post(t, "first", "Original", content.StatusPublished)
		before := skriveri.EntryVersion(e)
		if before == "" || before != s.cms.WorkingCopyBase(e) {
			t.Fatal("entry version must preserve the working copy base")
		}

		// The edits start from the same snapshot in one clock tick. The
		// second client must review even a change to a different field.
		ctx := skriveri.WithExpectedVersion(s.ctx(), before)
		first := e.Clone()
		first.Data["title"] = "Winner"
		current, err := s.cms.SaveEntry(ctx, first)
		if err != nil {
			t.Fatal(err)
		}
		after := skriveri.EntryVersion(current)
		if after == before {
			t.Fatal("edit did not change the token")
		}
		e.Data["title"] = "Other"
		_, err = s.cms.SaveEntry(ctx, e)
		checkConflict(t, err, before, after)
		_, err = s.cms.SaveEntry(skriveri.WithExpectedVersion(s.ctx(), ""), e)
		checkConflict(t, err, "", after)
		checkConflict(t, s.cms.DeleteEntry(ctx, e.ID), before, after)
		patch := skriveri.Patch{Operations: ops(t, `[{"op":"set","path":"summary","value":"Reviewed"}]`)}
		_, err = s.cms.PatchEntry(ctx, e.ID, patch)
		checkConflict(t, err, before, after)
		_, err = s.cms.PatchEntry(skriveri.WithExpectedVersion(s.as("editor"), before), e.ID, patch)
		wantForbidden(t, "stale unauthorized edit", err, "publish blog entries")
		reapplied, err := s.cms.PatchEntry(skriveri.WithExpectedVersion(s.ctx(), after), e.ID, patch)
		if err != nil || reapplied.Data["title"] != "Winner" || reapplied.Data["summary"] != "Reviewed" {
			t.Fatalf("reapply: %v %v", reapplied, err)
		}
	})
}

func TestIntegrityGlobalEdits(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := globalSite(t, driver...)
		initial, err := s.cms.Global(s.ctx(), "site")
		if err != nil {
			t.Fatal(err)
		}
		before := skriveri.GlobalVersion(initial)
		ctx := skriveri.WithExpectedVersion(s.ctx(), before)
		first, err := s.cms.UpdateGlobal(ctx, "site", map[string]any{"site_name": "First"})
		if err != nil {
			t.Fatal(err)
		}
		after := skriveri.GlobalVersion(first)
		_, err = s.cms.UpdateGlobal(ctx, "site", map[string]any{"tagline": "New"})
		checkConflict(t, err, before, after)
		_, err = s.cms.SaveGlobal(ctx, "site", map[string]any{"site_name": "Overwritten"})
		checkConflict(t, err, before, after)
		_, err = s.cms.UpdateGlobal(skriveri.WithExpectedVersion(s.as("viewer"), before), "site", nil)
		wantForbidden(t, "stale unauthorized global edit", err, "edit site globals")
		current, err := s.cms.UpdateGlobal(skriveri.WithExpectedVersion(s.ctx(), after), "site", map[string]any{"tagline": "New"})
		if err != nil || current.Data["site_name"] != "First" || current.Data["tagline"] != "New" {
			t.Fatalf("reapply: %v %v", current, err)
		}
	})
}

func TestIntegrityRedirectRowMoved(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := redirectSite(t, true, driver...)
		first, err := s.cms.SaveGlobal(s.ctx(), "redirects", map[string]any{"rules": []any{
			redirectRow("/first", "/about", "302"), redirectRow("/second", "/contact", "302"),
		}})
		if err != nil {
			t.Fatal(err)
		}
		before := skriveri.GlobalVersion(first)
		ctx := skriveri.WithExpectedVersion(s.ctx(), before)
		next, err := s.cms.PatchGlobal(ctx, "redirects", skriveri.Patch{Operations: ops(t, `[{"op":"remove","path":"rules.0"}]`)})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.cms.PatchGlobal(ctx, "redirects", skriveri.Patch{Operations: ops(t, `[{"op":"set","path":"rules.0.to","value":"/wrong"}]`)})
		checkConflict(t, err, before, skriveri.GlobalVersion(next))
		rules, err := s.cms.Redirects(s.ctx())
		if err != nil || len(rules) != 1 || rules[0].From != "/second" || rules[0].To != "/contact" {
			t.Fatalf("stale redirect changed another row: %+v %v", rules, err)
		}
	})
}

func TestIntegrityCustomStoreMustSupportVersions(t *testing.T) {
	s := newSite(t)
	e := s.post(t, "first", "Original", content.StatusPublished)
	// This wrapper advertises only the old repository interface.
	if err := skriveri.WrapStore(s.cms, func(st storage.Store) storage.Store {
		return storage.Compose(st, struct{ storage.EntryRepository }{st.Entries()})
	}); err != nil {
		t.Fatal(err)
	}
	ctx := skriveri.WithExpectedVersion(s.ctx(), skriveri.EntryVersion(e))
	e.Data["title"] = "Replacement"
	if _, err := s.cms.SaveEntry(ctx, e); !errors.Is(err, skriveri.ErrVersioningUnavailable) {
		t.Fatalf("unsupported custom repository: %v", err)
	}
	if got := s.dataAt(t, e.ID, "title"); got != "Original" {
		t.Fatalf("unconditional write: %v", got)
	}
}

func TestIntegrityScheduledPublishPreservesStaleCopy(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
		s.TravelTo(now)
		e := s.post(t, "now", "Live", content.StatusPublished)
		token := skriveri.EntryVersion(e)
		draft := e.Clone()
		draft.Data["title"] = "Scheduled"
		w, err := s.cms.SaveWorkingCopy(s.ctx(), draft, token, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		e.Data["title"] = "New live"
		if _, err = s.cms.SaveEntry(skriveri.WithExpectedVersion(s.ctx(), token), e); err != nil {
			t.Fatal(err)
		}
		s.TravelTo(now.Add(time.Hour))
		if n, err := s.cms.PublishDue(s.ctx()); n != 0 || !errors.Is(err, storage.ErrWorkingCopyConflict) {
			t.Fatalf("published %d: %v", n, err)
		}
		kept, err := s.cms.WorkingCopy(s.ctx(), e.ID)
		if err != nil || kept == nil || kept.Version != w.Version || kept.Entry.Data["title"] != "Scheduled" || s.dataAt(t, e.ID, "title") != "New live" {
			t.Fatalf("scheduled copy or live content changed: %+v %v", kept, err)
		}
	})
}

// racingEntries injects an independent repository write after the patch
// has validated its snapshot but before the real conditional save.
type racingEntries struct {
	storage.EntryRepository
	other *content.Entry
}

func (*racingEntries) SupportsVersionedWrites() bool { return true }

func (r *racingEntries) Save(ctx context.Context, e *content.Entry) error {
	if err := r.EntryRepository.Save(storage.WithoutExpectedVersion(ctx), r.other); err != nil {
		return err
	}
	return r.EntryRepository.Save(ctx, e)
}

func TestIntegrityPatchProtectsReadEvenWithoutCallerToken(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := newSite(t, driver...)
		e := s.post(t, "article", "Original", content.StatusPublished)
		other := e.Clone()
		other.Data["title"] = "Changed during patch"
		if err := skriveri.WrapStore(s.cms, func(st storage.Store) storage.Store {
			return storage.Compose(st, &racingEntries{EntryRepository: st.Entries(), other: other})
		}); err != nil {
			t.Fatal(err)
		}
		_, err := s.patchEntry(t, e.ID, `[{"op":"set","path":"summary","value":"Stale edit"}]`)
		if !errors.Is(err, skriveri.ErrVersionConflict) {
			t.Fatalf("late update did not prevent the patch: %v", err)
		}
		current, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil || current.Data["title"] != "Changed during patch" || current.Data["summary"] != nil {
			t.Fatalf("late update lost: %+v %v", current, err)
		}
	})
}
