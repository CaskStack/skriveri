package storagetest

import (
	"context"
	"slices"
	"testing"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// testRevisionSites checks that an entry's snapshot keeps its site and
// origin, and that each site's values of a global set have a history of
// their own.
func testRevisionSites(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	loc := addRevision(t, r, ctx, &content.Revision{
		Subject: content.EntrySubject("blog", entryB), Action: content.RevisionCreated,
		Site: "no", Origin: entryA, Slug: "hei", Status: content.StatusDraft, Data: map[string]any{"title": "Hei"},
	})
	got, err := r.Find(ctx, loc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Site != "no" || got.Origin != entryA || got.Subject != content.EntrySubject("blog", entryB) {
		t.Errorf("localisation's revision read back with site %q, origin %q, subject %v", got.Site, got.Origin, got.Subject)
	}
	orig := addRevision(t, r, ctx, &content.Revision{Subject: content.EntrySubject("blog", entryA), Action: content.RevisionCreated, Slug: "hello", Status: content.StatusDraft})
	if got, _ := r.Find(ctx, orig.ID); got.Site != "" || got.Origin != "" {
		t.Errorf("original's revision read back with site %q, origin %q", got.Site, got.Origin)
	}

	def := content.GlobalSubject("site")
	no := content.GlobalSiteSubject("site", "no")
	addRevision(t, r, ctx, &content.Revision{Subject: def, Action: content.RevisionUpdated, Data: map[string]any{"tagline": "Hello"}})
	for range 2 {
		addRevision(t, r, ctx, &content.Revision{Subject: no, Action: content.RevisionUpdated, Data: map[string]any{"tagline": "Hei"}})
	}
	if list := listRevisions(t, r, ctx, def, storage.RevisionPage{}); len(list) != 1 || list[0].Subject != def {
		t.Errorf("the default site's history has %d revisions (%v), want 1", len(list), list)
	}
	list := listRevisions(t, r, ctx, no, storage.RevisionPage{})
	if len(list) != 2 || list[0].Subject != no || list[0].Data["tagline"] != "Hei" {
		t.Errorf("site no's history = %v, want 2 revisions of %v", list, no)
	}
	if n, err := r.Count(ctx, no); err != nil || n != 2 {
		t.Errorf("Count(%v) = %d, %v", no, n, err)
	}
	if n, err := r.Prune(ctx, no, 1); err != nil || n != 1 {
		t.Errorf("Prune(%v, 1) = %d, %v; want 1", no, n, err)
	}
	if n, _ := r.Count(ctx, def); n != 1 {
		t.Errorf("pruning site no's history changed the default site's: %d", n)
	}
	subjects, err := r.Subjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []content.RevisionSubject{content.EntrySubject("blog", entryA), content.EntrySubject("blog", entryB), def, no}
	if !slices.Equal(subjects, want) {
		t.Errorf("Subjects = %v, want %v", subjects, want)
	}
	if err := r.Add(ctx, &content.Revision{Subject: content.RevisionSubject{Kind: content.SubjectEntry, Handle: "blog", Entry: entryA, Site: "no"}, Action: content.RevisionUpdated}); err == nil {
		t.Error("an entry subject with a site was accepted; an entry's site is in its snapshot")
	}
}
