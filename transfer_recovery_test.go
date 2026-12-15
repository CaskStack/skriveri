package skriveri_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
)

type interruptedStore struct {
	storage.Store
	entries *interruptedEntries
}

func (s interruptedStore) Entries() storage.EntryRepository { return s.entries }

type interruptedEntries struct {
	storage.EntryRepository
	left int
}

func (s *interruptedEntries) Save(ctx context.Context, e *content.Entry) error {
	if s.left == 0 {
		return errors.New("interrupted write")
	}
	s.left--
	return s.EntryRepository.Save(ctx, e)
}

func TestImportResumesAfterDefinitionsAndDuringEntries(t *testing.T) {
	for _, completed := range []int{0, 1} {
		t.Run(fmt.Sprint(completed), func(t *testing.T) {
			t.Parallel()
			files := revisionSite(t, nil)
			files.post(t, "one", "First", content.StatusDraft)
			files.post(t, "two", "Second", content.StatusPublished)
			snapshot := t.TempDir()
			files.Command("skriveri:export " + snapshot + " --with-revisions").AssertSuccessful()
			target := t.TempDir()
			dst, err := flatfile.Open(target, flatfile.WithoutWatching())
			if err != nil {
				t.Fatal(err)
			}
			defer dst.Close()
			entries := &interruptedEntries{dst.Entries(), completed}
			history := flatfile.NewRevisions(t.TempDir())
			client, _ := newCMS(t, target, func(cfg *skriveri.Config) {
				cfg.Store = interruptedStore{dst, entries}
				cfg.Revisions = history
			})
			command := "skriveri:import " + snapshot + " --with-revisions --json"
			result := decode[map[string]map[string]any](t, client.Command(command).AssertExitCode(1))["error"]
			if result["code"] != "import_interrupted" || result["phase"] != "entries" || result["entries_completed"] != float64(completed) || result["entries_remaining"] != float64(2-completed) || result["revisions_remaining"] != float64(2) {
				t.Fatalf("interrupted import: %v", result)
			}
			if n, err := dst.Entries().Count(t.Context(), content.NewQuery("blog")); err != nil || n != completed {
				t.Fatalf("committed entries %d: %v", n, err)
			}
			entries.left = 4
			client.Command(command).AssertSuccessful()
			again := decode[importReport](t, client.Command(command).AssertSuccessful())
			if again.Entries.Unchanged != 2 {
				t.Fatalf("retry: %+v", again)
			}
			if n, err := dst.Entries().Count(t.Context(), content.NewQuery("blog")); err != nil || n != 2 {
				t.Fatalf("entries %d: %v", n, err)
			}
			subjects, err := history.Subjects(t.Context())
			if err != nil || len(subjects) != 2 {
				t.Fatalf("history: %v, %v", subjects, err)
			}
			for _, subject := range subjects {
				if n, err := history.Count(t.Context(), subject); err != nil || n != 1 {
					t.Fatalf("revisions %d: %v", n, err)
				}
			}
		})
	}
}

func TestImportInvalidValuesLeaveDestinationEmpty(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		source := t.TempDir()
		writeFile(t, source, "collections/news.yaml", "title: News\n")
		writeFile(t, source, "blueprints/news.yaml", "fields: [{handle: title, type: text, required: true}]\n")
		writeFile(t, source, "collections/news/story.md", "---\nid: "+content.NewID()+"\n---\n")
		target := t.TempDir()
		client, _ := newCMS(t, target, nil, driver...)
		for _, flags := range []string{" --dry-run", ""} {
			result := decode[map[string]map[string]any](t, client.Command("skriveri:import "+source+flags+" --json").AssertExitCode(1))["error"]
			if result["code"] != "invalid_import" {
				t.Fatalf("report %v", result)
			}
			if _, err := os.Stat(filepath.Join(target, "collections", "news.yaml")); !os.IsNotExist(err) {
				t.Fatalf("wrote definitions: %v", err)
			}
		}
	})
}

func TestImportConflictingRevisionPrecedesContentWrites(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		source := revisionSite(t, nil)
		e := source.post(t, "example", "Original", content.StatusDraft)
		snapshot := t.TempDir()
		source.Command("skriveri:export " + snapshot + " --with-revisions").AssertSuccessful()
		destination := revisionSite(t, nil, driver...)
		history, err := destination.cms.RevisionStore()
		if err != nil {
			t.Fatal(err)
		}
		revision := source.revisions(t, content.EntrySubject("blog", e.ID))[0].Clone()
		revision.Message = "Different history"
		if err := history.Add(destination.ctx(), revision); err != nil {
			t.Fatal(err)
		}
		destination.Command("skriveri:import " + snapshot + " --with-revisions").AssertExitCode(1).AssertErrorOutputContains(revision.ID)
		if n, err := destination.cms.CountEntries(destination.ctx(), content.NewQuery("blog")); err != nil || n != 0 {
			t.Fatalf("entries %d: %v", n, err)
		}
	})
}

func TestImportRefusesSlugSwapBeforeWriting(t *testing.T) {
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dst := newSite(t, driver...)
		a := dst.post(t, "first", "One", content.StatusDraft)
		b := dst.post(t, "second", "Two", content.StatusDraft)
		src := newSite(t)
		st, err := src.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		a.Slug, b.Slug = b.Slug, a.Slug
		for _, e := range []*content.Entry{a, b} {
			if err := st.Entries().Save(src.ctx(), e); err != nil {
				t.Fatal(err)
			}
		}
		plan := decode[importReport](t, dst.Command("skriveri:import "+src.dir+" --json").AssertExitCode(1))
		if len(plan.Conflicts) != 2 {
			t.Fatalf("conflicts: %v", plan.Conflicts)
		}
		if got, err := dst.cms.Entry(dst.ctx(), a.ID); err != nil || got.Slug != "first" {
			t.Fatalf("changed destination: %v, %v", got, err)
		}
	})
}
