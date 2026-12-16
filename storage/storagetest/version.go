package storagetest

import (
	"errors"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// raceVersions starts two writes against the same version and returns
// the winning index and the version reported to the other writer.
func raceVersions(t *testing.T, expected string, write func(int) error) (int, string) {
	t.Helper()
	if expected == "" {
		t.Fatal("missing version for stored content")
	}
	start := make(chan struct{})
	type result struct {
		index int
		err   error
	}
	results := make(chan result, 2)
	for i := range 2 {
		go func() {
			<-start
			results <- result{i, write(i)}
		}()
	}
	close(start)
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	var conflict *storage.VersionConflictError
	if winner.err != nil || !errors.Is(loser.err, storage.ErrVersionConflict) || !errors.As(loser.err, &conflict) {
		t.Fatalf("expected one successful write and one conflict, got %v and %v", winner.err, loser.err)
	}
	if conflict.Expected != expected || conflict.Actual == expected || conflict.Code() != "version_conflict" {
		t.Fatalf("incorrect conflict: %#v", conflict)
	}
	return winner.index, conflict.Actual
}

func testEntryVersions(t *testing.T, s *suite) {
	saved := s.save(t, "blog", "versions", content.StatusPublished, map[string]any{"title": "Initial"})
	e := s.find(t, saved.ID)
	for _, fields := range [][2]string{{"title", "title"}, {"summary", "content"}} {
		base := storage.EntryVersion(e)
		ctx := storage.WithExpectedVersion(s.ctx, base)
		if err := s.entries().Save(ctx, e.Clone()); err != nil {
			t.Fatalf("unchanged protected save: %v", err)
		}
		writes := [2]*content.Entry{e.Clone(), e.Clone()}
		writes[0].Data[fields[0]] = "First"
		writes[1].Data[fields[1]] = "Second"
		winner, actual := raceVersions(t, base, func(i int) error {
			return s.entries().Save(ctx, writes[i])
		})
		e = s.find(t, saved.ID)
		if e.Data[fields[winner]] != writes[winner].Data[fields[winner]] || storage.EntryVersion(e) != actual {
			t.Fatalf("unexpected stored entry or conflict version after race: %#v, %s", e, actual)
		}
		if err := s.entries().Delete(ctx, e.ID); !errors.Is(err, storage.ErrVersionConflict) {
			t.Fatalf("stale deletion: %v", err)
		}
	}
	ctx := storage.WithExpectedVersion(s.ctx, storage.EntryVersion(e))
	if err := s.entries().Delete(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"", storage.EntryVersion(e)} {
		if err := s.entries().Save(storage.WithExpectedVersion(s.ctx, version), e.Clone()); !errors.Is(err, storage.ErrVersionConflict) {
			t.Fatalf("save after delete: %v", err)
		}
	}
	_, err := s.entries().Find(s.ctx, e.ID)
	wantNotFound(t, err, "after stale save")
}

func testGlobalVersions(t *testing.T, s *suite) {
	s.setupGlobals(t)
	g := s.findGlobals(t, "site")
	if err := s.store.Globals().Save(storage.WithExpectedVersion(s.ctx, ""), g.Clone()); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("empty precondition: %v", err)
	}
	// Exercise both initial creation and replacement of an existing row.
	for _, fields := range [][2]string{{"site_name", "site_name"}, {"tagline", "footer"}} {
		base := storage.GlobalVersion(g)
		ctx := storage.WithExpectedVersion(s.ctx, base)
		writes := [2]*content.GlobalValues{g.Clone(), g.Clone()}
		writes[0].Data[fields[0]] = "First"
		writes[1].Data[fields[1]] = "Second"
		winner, actual := raceVersions(t, base, func(i int) error {
			return s.store.Globals().Save(ctx, writes[i])
		})
		g = s.findGlobals(t, "site")
		if g.Data[fields[winner]] != writes[winner].Data[fields[winner]] || storage.GlobalVersion(g) != actual {
			t.Fatalf("unexpected stored values or conflict version after race: %#v, %s", g, actual)
		}
		other := g.Clone()
		other.Site = "other"
		if err := s.store.Globals().Save(ctx, other); !errors.Is(err, storage.ErrVersionConflict) {
			t.Fatalf("using another site's version: %v", err)
		}
	}
}

func testTermVersions(t *testing.T, s *suite) {
	s.setupTerms(t)
	repo := s.store.Terms()
	var current *content.Term
	for _, stage := range []string{"create", "update"} {
		base := storage.TermVersion(current)
		ctx := storage.WithExpectedVersion(s.ctx, base)
		titles := []string{"First " + stage, "Second " + stage}
		winner, actual := raceVersions(t, base, func(i int) error {
			return repo.Save(ctx, &content.Term{Taxonomy: "topics", Slug: "go", Title: titles[i], Data: map[string]any{"summary": "Same content"}})
		})
		current = s.findTerm(t, "topics", "go")
		if current.Title != titles[winner] || storage.TermVersion(current) != actual {
			t.Fatalf("unexpected stored term or conflict version: %#v, %s", current, actual)
		}
		if err := repo.Delete(ctx, "topics", "go"); !errors.Is(err, storage.ErrVersionConflict) {
			t.Fatalf("stale term deletion: %v", err)
		}
	}
	ctx := storage.WithExpectedVersion(s.ctx, storage.TermVersion(current))
	if err := repo.Delete(ctx, "topics", "go"); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, current); !errors.Is(err, storage.ErrVersionConflict) {
		t.Fatalf("stale term recreated: %v", err)
	}
}
