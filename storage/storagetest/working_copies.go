package storagetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

func testWorkingCopies(t *testing.T, s *suite) {
	entries, ctx := s.store.Entries(), s.ctx
	r := entries.(storage.WorkingCopyRepository)
	e := s.save(t, "blog", "working-copy", "", map[string]any{"title": "Live"})
	id := e.ID
	check := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got error %v, want %v", err, want)
		}
	}
	_, err := r.FindWorkingCopy(ctx, id)
	check(err, storage.ErrNotFound)
	w := &content.WorkingCopy{Entry: e.Clone(), Version: "A", Base: "fingerprint", ActorID: "42", ActorName: "Editor", ActorEmail: "author@example.test"}
	w.Entry.Data["title"] = "Proposal"
	check(r.SaveWorkingCopy(ctx, w, ""), nil)
	check(r.SaveWorkingCopy(ctx, w, ""), storage.ErrWorkingCopyConflict)
	w.Entry.Data["title"] = "Edited"
	saved, err := r.FindWorkingCopy(ctx, id)
	check(err, nil)
	if saved.Entry.Data["title"] != "Proposal" || saved.Base != w.Base || saved.ActorName != w.ActorName || saved.ActorEmail != w.ActorEmail || saved.ActorID != w.ActorID {
		t.Fatalf("snapshot read back as %+v", saved)
	}
	live, err := entries.Find(ctx, id)
	check(err, nil)
	if live.Data["title"] != "Live" {
		t.Fatal("a private edit reached the public entry")
	}
	now := time.Date(2040, 1, 5, 14, 0, 0, 123, time.FixedZone("west", -7*3600))
	due := func(at time.Time, ids ...string) {
		t.Helper()
		copies, err := r.DueWorkingCopies(ctx, at)
		check(err, nil)
		if len(copies) != len(ids) {
			t.Fatalf("due at %v: got %d copies, want %d", at, len(copies), len(ids))
		}
		for i, copy := range copies {
			if copy.Entry.ID != ids[i] || copy.PublishAt.Location() != time.UTC {
				t.Fatalf("due copy %d: %+v", i, copy)
			}
		}
	}
	due(now)
	w.Version = "B"
	w.PublishAt = now
	check(r.SaveWorkingCopy(ctx, w, "a"), storage.ErrWorkingCopyConflict)
	check(r.SaveWorkingCopy(ctx, w, "A"), nil)
	check(r.DeleteWorkingCopy(ctx, id, "A"), storage.ErrWorkingCopyConflict)
	due(now.Add(-time.Nanosecond))
	due(now, id)
	other := s.save(t, "blog", "earlier", "", map[string]any{"title": "Another"})
	check(r.SaveWorkingCopy(ctx, &content.WorkingCopy{Entry: other, Version: "C", Base: "base", PublishAt: now.Add(-time.Second)}, ""), nil)
	due(now, other.ID, id)
	check(r.DeleteWorkingCopy(ctx, other.ID, "C"), nil)
	check(r.CommitWorkingCopy(ctx, id, "A", func(context.Context) error {
		t.Fatal("stale publication ran")
		return nil
	}), storage.ErrWorkingCopyConflict)
	failure := errors.New("publication rejected")
	check(r.CommitWorkingCopy(ctx, id, "B", func(context.Context) error { return failure }), failure)
	due(now, id)
	check(r.CommitWorkingCopy(ctx, id, "B", func(tx context.Context) error { return entries.Save(tx, w.Entry) }), nil)
	due(now)
	_, err = r.FindWorkingCopy(ctx, id)
	check(err, storage.ErrNotFound)
	live, err = entries.Find(ctx, id)
	check(err, nil)
	if live.Data["title"] != "Edited" {
		t.Fatal("the accepted edit was not published")
	}
	check(r.CommitWorkingCopy(ctx, id, "B", func(context.Context) error {
		t.Fatal("publication ran twice")
		return nil
	}), storage.ErrWorkingCopyConflict)
}
