package flatfile_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/flatfile"
	"github.com/caskstack/skriveri/storage/storagetest"
)

func TestRevisionContract(t *testing.T) {
	storagetest.RunRevisions(t, func(t *testing.T) (storage.RevisionRepository, context.Context) {
		return flatfile.NewRevisions(filepath.Join(t.TempDir(), "storage", "revisions")), t.Context()
	})
}

// TestRevisionContractShared runs the suite with every call on a new
// repository over the same directory, as separate processes see it.
func TestRevisionContractShared(t *testing.T) {
	storagetest.RunRevisions(t, func(t *testing.T) (storage.RevisionRepository, context.Context) {
		return sharedRevisions{dir: t.TempDir()}, t.Context()
	})
}

type sharedRevisions struct{ dir string }

func (s sharedRevisions) r() *flatfile.Revisions { return flatfile.NewRevisions(s.dir) }

func (s sharedRevisions) Add(ctx context.Context, r *content.Revision) error {
	return s.r().Add(ctx, r)
}

func (s sharedRevisions) Find(ctx context.Context, id string) (*content.Revision, error) {
	return s.r().Find(ctx, id)
}

func (s sharedRevisions) List(ctx context.Context, sub content.RevisionSubject, p storage.RevisionPage) ([]*content.Revision, error) {
	return s.r().List(ctx, sub, p)
}

func (s sharedRevisions) Count(ctx context.Context, sub content.RevisionSubject) (int, error) {
	return s.r().Count(ctx, sub)
}

func (s sharedRevisions) Prune(ctx context.Context, sub content.RevisionSubject, keep int) (int, error) {
	return s.r().Prune(ctx, sub, keep)
}

func (s sharedRevisions) Deleted(ctx context.Context, collection string) ([]*content.Revision, error) {
	return s.r().Deleted(ctx, collection)
}

func (s sharedRevisions) Subjects(ctx context.Context) ([]content.RevisionSubject, error) {
	return s.r().Subjects(ctx)
}

// TestRevisionFile checks the file a revision is written to: where it
// lives, and its plain, ordered YAML.
func TestRevisionFile(t *testing.T) {
	dir := t.TempDir()
	r := flatfile.NewRevisions(dir)
	rev := &content.Revision{
		ID:             "01JEZ0000000000000000000R1",
		Subject:        content.EntrySubject("blog", "01JEZ0000000000000000000E1"),
		Action:         content.RevisionUpdated,
		CreatedAt:      time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC),
		ActorID:        "7",
		ActorName:      "Ada",
		Message:        "Fixed a typo",
		Slug:           "hello",
		Status:         content.StatusPublished,
		Date:           time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EntryCreatedAt: time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC),
		Data:           map[string]any{"title": "Hello", "body": "Line one\nLine two\n", "tags": []string{"a", "b"}, "on": "2026-12-01"},
	}
	if err := r.Add(t.Context(), rev); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "entries", "blog", "01JEZ0000000000000000000E1", "01JEZ0000000000000000000R1.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `id: 01JEZ0000000000000000000R1
subject: entry
collection: blog
entry: 01JEZ0000000000000000000E1
action: updated
created_at: 2026-12-07T10:00:00Z
actor_id: "7"
actor_name: Ada
message: Fixed a typo
slug: hello
status: published
date: 2026-12-01T00:00:00Z
entry_created_at: 2026-11-30T08:00:00Z
data:
  body: |
    Line one
    Line two
  on: "2026-12-01"
  tags:
    - a
    - b
  title: Hello
`
	if string(raw) != want {
		t.Errorf("revision file:\n%s\nwant:\n%s", raw, want)
	}
	g := &content.Revision{Subject: content.GlobalSubject("site"), Action: content.RevisionCreated}
	if err := r.Add(t.Context(), g); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "globals", "site", g.ID+".yaml")); err != nil {
		t.Errorf("a global set's revision: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "entries", "blog", "01JEZ0000000000000000000E1"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("a temporary file was left behind: %s", e.Name())
		}
	}
}

// TestRevisionCheck checks that unreadable and misplaced files are
// reported, and skipped when listing, and that a directory that can't be
// written is reported.
func TestRevisionCheck(t *testing.T) {
	dir := t.TempDir()
	r := flatfile.NewRevisions(dir)
	ctx := t.Context()
	s := content.EntrySubject("blog", "01JEZ0000000000000000000E1")
	good := &content.Revision{Subject: s, Action: content.RevisionCreated, Slug: "a", Status: content.StatusDraft}
	if err := r.Add(ctx, good); err != nil {
		t.Fatal(err)
	}
	if problems, err := r.CheckRevisions(ctx); err != nil || len(problems) != 0 {
		t.Fatalf("CheckRevisions = %v, %v; want none", problems, err)
	}
	subjectDir := filepath.Join(dir, "entries", "blog", "01JEZ0000000000000000000E1")
	broken := filepath.Join(subjectDir, "01JEZ0000000000000000000R9.yaml")
	if err := os.WriteFile(broken, []byte("id: [not\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	misplaced := filepath.Join(dir, "entries", "pages", "01JEZ0000000000000000000E1", good.ID+".yaml")
	raw, _ := os.ReadFile(filepath.Join(subjectDir, good.ID+".yaml"))
	if err := content.WriteFileAtomic(misplaced, raw); err != nil {
		t.Fatal(err)
	}
	problems, err := r.CheckRevisions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 2 {
		t.Fatalf("CheckRevisions = %v, want the broken and the misplaced file", problems)
	}
	for _, p := range problems {
		if p.Path != broken && p.Path != misplaced || p.Unwritable {
			t.Errorf("problem %+v", p)
		}
	}
	list, err := r.List(ctx, s, storage.RevisionPage{})
	if err != nil || len(list) != 1 || list[0].ID != good.ID {
		t.Fatalf("List skips the broken file: %v, %v", list, err)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	if problems, _ := r.CheckRevisions(ctx); len(problems) != 1 {
		t.Fatalf("after removing the broken file, CheckRevisions = %v", problems)
	}

	// A path under a file can't be written.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	problems, err = flatfile.NewRevisions(filepath.Join(file, "revisions")).CheckRevisions(ctx)
	if err != nil || len(problems) != 1 || !problems[0].Unwritable {
		t.Fatalf("CheckRevisions under a file = %+v, %v; want it unwritable", problems, err)
	}
	if err := flatfile.NewRevisions(filepath.Join(file, "revisions")).Add(ctx, &content.Revision{Subject: s, Action: content.RevisionCreated}); err == nil {
		t.Fatal("Add under a file: no error")
	}
}

// TestCopyRevisionsPastUnreadableFile checks that one unreadable file in a
// page, which List skips and so returns short, does not end the copy of
// the older revisions.
func TestCopyRevisionsPastUnreadableFile(t *testing.T) {
	ctx := t.Context()
	srcDir := filepath.Join(t.TempDir(), "src")
	src := flatfile.NewRevisions(srcDir)
	subject := content.EntrySubject("blog", "01JABCDEFGHJKMNPQRSTVWXYZ0")
	const total = 700
	for i := range total {
		rev := &content.Revision{
			Subject: subject,
			Action:  content.RevisionUpdated,
			Slug:    "post",
			Status:  content.StatusDraft,
			Data:    map[string]any{"title": "v" + strings.Repeat("x", i%3)},
		}
		if err := src.Add(ctx, rev); err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
	}
	var newest string
	err := filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".yaml") && p > newest {
			newest = p
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newest, []byte("id: [not\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dst := flatfile.NewRevisions(filepath.Join(t.TempDir(), "dst"))
	n, err := storage.CopyRevisions(ctx, dst, src)
	if err != nil {
		t.Fatalf("CopyRevisions: %v", err)
	}
	if n != total-1 {
		t.Fatalf("CopyRevisions copied %d revisions, want %d", n, total-1)
	}
}

// addingRevisions wraps a repository and saves one more revision to the
// subject after the first page is listed, as an editor would mid-export.
type addingRevisions struct {
	storage.RevisionRepository
	subject content.RevisionSubject
	done    bool
}

func (a *addingRevisions) List(ctx context.Context, s content.RevisionSubject, p storage.RevisionPage) ([]*content.Revision, error) {
	page, err := a.RevisionRepository.List(ctx, s, p)
	if err == nil && !a.done {
		a.done = true
		err = a.RevisionRepository.Add(ctx, &content.Revision{Subject: a.subject, Action: content.RevisionUpdated, Slug: "post", Status: content.StatusDraft})
	}
	return page, err
}

// TestCopyRevisionsDuringAdd checks that a revision saved while the copy
// runs does not push the oldest revisions out of it.
func TestCopyRevisionsDuringAdd(t *testing.T) {
	ctx := t.Context()
	src := flatfile.NewRevisions(filepath.Join(t.TempDir(), "src"))
	subject := content.EntrySubject("blog", "01JABCDEFGHJKMNPQRSTVWXYZ0")
	const total = 700
	for i := range total {
		if err := src.Add(ctx, &content.Revision{Subject: subject, Action: content.RevisionUpdated, Slug: "post", Status: content.StatusDraft, Data: map[string]any{"n": i}}); err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
	}
	all, err := src.List(ctx, subject, storage.RevisionPage{Limit: 1000})
	if err != nil || len(all) != total {
		t.Fatalf("List = %d, %v", len(all), err)
	}
	oldest := all[len(all)-1].ID

	dst := flatfile.NewRevisions(filepath.Join(t.TempDir(), "dst"))
	n, err := storage.CopyRevisions(ctx, dst, &addingRevisions{RevisionRepository: src, subject: subject})
	if err != nil {
		t.Fatalf("CopyRevisions: %v", err)
	}
	// The revision saved mid-copy is newer than the first page, so a later
	// copy picks it up; every revision that existed at the start is copied
	// once.
	if n != total {
		t.Fatalf("copied %d revisions, want %d", n, total)
	}
	got, err := dst.Count(ctx, subject)
	if err != nil || got != total {
		t.Fatalf("dst Count = %d, %v; want %d", got, err, total)
	}
	list, _ := dst.List(ctx, subject, storage.RevisionPage{Limit: 1000})
	if list[len(list)-1].ID != oldest {
		t.Fatal("the oldest revision was not copied")
	}
}
