package skriveri_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// copyingEntries is the store's entry repository, working copies included.
type copyingEntries interface {
	storage.EntryRepository
	storage.WorkingCopyRepository
}

// editAfterRewrite starts another editor's SaveEntry of entry id right
// after the rewrite's save, and gives it a moment to land before the
// rewrite reads the entry back.
type editAfterRewrite struct {
	copyingEntries
	cms   *skriveri.CMS
	id    string
	fired atomic.Bool
	done  chan error
}

func (*editAfterRewrite) SupportsVersionedWrites() bool { return true }

func (r *editAfterRewrite) Save(ctx context.Context, e *content.Entry) error {
	if err := r.copyingEntries.Save(ctx, e); err != nil {
		return err
	}
	if e.ID != r.id || !r.fired.CompareAndSwap(false, true) {
		return nil
	}
	other := context.WithoutCancel(storage.WithoutExpectedVersion(ctx))
	go func() {
		cur, err := r.copyingEntries.Find(other, r.id)
		if err == nil {
			cur.Data["title"] = "Other editor"
			_, err = r.cms.SaveEntry(other, cur)
		}
		r.done <- err
	}()
	select {
	case err := <-r.done:
		r.done <- err
	case <-time.After(200 * time.Millisecond):
	}

	return nil
}

// A live edit saved while a term rewrite is between its save and its read
// back must not become the working copy's new base: the copy lacks that
// edit, so it is left stale and publishing it is refused, rather than
// silently overwriting the other editor's change.
func TestTermRewritesDoNotRebaseCopiesOnAnotherEdit(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := taxonomySite(t, driver...)
		c, ctx := s.cms, s.ctx()
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		e := s.tagged(t, "blog", "a", content.StatusPublished, day, "go")
		draft := e.Clone()
		draft.Data["title"] = "Draft"
		w, err := c.SaveWorkingCopy(ctx, draft, c.WorkingCopyBase(e), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		race := &editAfterRewrite{cms: c, id: e.ID, done: make(chan error, 1)}
		if err := skriveri.WrapStore(c, func(st storage.Store) storage.Store {
			race.copyingEntries = st.Entries().(copyingEntries)
			return storage.Compose(st, race)
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.RenameTerm(ctx, "tags", "go", "golang", false); err != nil {
			t.Fatal(err)
		}
		if err := <-race.done; err != nil {
			t.Fatalf("the other editor's save: %v", err)
		}
		if w, err = c.WorkingCopy(ctx, e.ID); err != nil || w == nil {
			t.Fatalf("working copy = %v, %v", w, err)
		}
		if _, err := c.PublishWorkingCopy(ctx, e.ID, w.Version); !errors.Is(err, storage.ErrWorkingCopyConflict) {
			t.Errorf("publishing a copy that lacks a later live edit: got %v, want a working copy conflict", err)
		}
		if got := s.dataAt(t, e.ID, "title"); got != "Other editor" {
			t.Errorf("live title = %v, want the other editor's", got)
		}
	})
}

// publishOnCheck publishes an entry the first time a rewrite asks whether
// its actor may edit blog entries: between the check of every entry and
// the rewrite of that one.
type publishOnCheck struct {
	cms   *skriveri.CMS
	entry *content.Entry
	done  atomic.Bool
}

func (*publishOnCheck) ExtensionName() string { return "publish-on-check" }

func (p *publishOnCheck) Authorize(ctx context.Context, a skriveri.Ability) error {
	if p.entry == nil || a.Action != string(content.ActionEdit) || a.Kind != skriveri.AbilityEntries || a.Handle != "blog" {
		return nil
	}
	if _, ok := ctx.Value(fakeRolesKey{}).([]string); !ok || !p.done.CompareAndSwap(false, true) {
		return nil
	}
	e := p.entry.Clone()
	e.Status = content.StatusPublished
	_, err := p.cms.SaveEntry(context.WithoutCancel(skriveri.WithActor(context.Background(), skriveri.Actor{})), e)

	return err
}

// An entry published by someone else after a rename or delete checked it,
// and before it rewrites it, is refused to an actor who may edit but not
// publish: the rewrite checks the fresh copy again, as MoveAsset does.
func TestTermRewritesCheckTheFreshEntryAgain(t *testing.T) {
	t.Parallel()
	for _, op := range []string{"rename", "delete"} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeConfig(t, dir)
			writeTaxonomyConfig(t, dir)
			roles := fakeRoles{"drafter": {"edit tags terms", "delete terms", "view entries", "edit blog entries"}}
			hook := &publishOnCheck{}
			client, cms := newExtendedCMS(t, dir, []skriveri.Extension{roles, hook}, nil, local)
			s := &site{Client: client, cms: cms, dir: dir}
			e := s.tagged(t, "blog", "a", content.StatusDraft, time.Time{}, "go")
			hook.cms, hook.entry = cms, e

			var err error
			if op == "rename" {
				_, err = cms.RenameTerm(s.as("drafter"), "tags", "go", "golang", false)
			} else {
				_, err = cms.DeleteTerm(s.as("drafter"), "tags", "go", true)
			}
			if !hook.done.Load() {
				t.Fatal("the entry was not published between the check and the rewrite")
			}
			wantForbidden(t, "rewriting an entry published since the check", err, "publish blog entries")
			live, ferr := cms.Entry(s.ctx(), e.ID)
			if ferr != nil {
				t.Fatal(ferr)
			}
			if live.Status != content.StatusPublished || !equalTopics(live.Data["topics"], "go") {
				t.Errorf("the refused rewrite changed the entry: %s %#v", live.Status, live.Data["topics"])
			}
		})
	}
}

func equalTopics(v any, want string) bool {
	switch l := v.(type) {
	case []string:
		return len(l) == 1 && l[0] == want
	case []any:
		return len(l) == 1 && l[0] == want
	}

	return false
}
