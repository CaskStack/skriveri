package skriveri_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database"
	"github.com/caskstack/skriveri/storage/flatfile"
)

// interruptedHistory rejects a single snapshot without touching earlier ones.
type interruptedHistory struct {
	storage.RevisionRepository
	failNext bool
}

func (r *interruptedHistory) Add(ctx context.Context, rev *content.Revision) error {
	if r.failNext {
		r.failNext = false
		return errors.New("temporary revision outage")
	}
	return r.RevisionRepository.Add(ctx, rev)
}

func TestRevisionRecordingResumesAfterAnInterruptedWrite(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeRevisionsOn(t, dir, nil)
		repo := &interruptedHistory{}
		if len(driver) == 0 {
			repo.RevisionRepository = flatfile.NewRevisions(t.TempDir())
		} else {
			repo.RevisionRepository = database.NewRevisions()
		}
		client, cms := newCMS(t, dir, func(cfg *skriveri.Config) {
			cfg.Revisions = repo
		}, append([]laraveltest.Option{local}, driver...)...)
		s := &site{Client: client, cms: cms, dir: dir}
		entry := s.post(t, "hello", "Original", content.StatusDraft)
		subject := content.EntrySubject("blog", entry.ID)
		before := s.revisions(t, subject)
		if len(before) != 1 {
			t.Fatalf("got %d initial revisions, want 1", len(before))
		}

		repo.failNext = true
		entry.Data["title"] = "During outage"
		s.save(t, entry)
		current, err := cms.Entry(s.ctx(), entry.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Data["title"] != "During outage" {
			t.Fatalf("saved content = %v", current.Data)
		}
		if !slices.ContainsFunc(cms.Problems(s.ctx()), func(p skriveri.Problem) bool {
			return strings.Contains(p.Message, entry.ID) && strings.Contains(p.Message, "temporary revision outage")
		}) {
			t.Fatal("missing diagnostic for the affected entry")
		}

		// A retry of the identical content must not fabricate a snapshot.
		s.save(t, current)
		if history := s.revisions(t, subject); len(history) != 1 || history[0].ID != before[0].ID {
			t.Fatalf("history after retry = %v", actions(history))
		}
		current.Data["title"] = "Recovered"
		s.save(t, current)
		result, err := cms.RestoreRevision(s.ctx(), before[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if result.Recorded == nil || result.Entry.Data["title"] != "Original" {
			t.Fatalf("restore = %+v", result)
		}
		history := s.revisions(t, subject)
		want := []content.RevisionAction{content.RevisionRestored, content.RevisionUpdated, content.RevisionCreated}
		if got := actions(history); !slices.Equal(got, want) {
			t.Fatalf("actions = %v, want %v", got, want)
		}
		if history[0].ID != result.Recorded.ID || history[1].Data["title"] != "Recovered" || history[2].ID != before[0].ID {
			t.Fatal("the restored, recovered and original snapshots did not survive the outage in order")
		}
	})
}
