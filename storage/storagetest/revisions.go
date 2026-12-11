package storagetest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// RunRevisions runs the contract suite of revision repositories.
// newRepo must return a new, empty repository each time it is called, with
// the context the suite passes to every call on it; the suite calls it
// once per subtest.
func RunRevisions(t *testing.T, newRepo func(t *testing.T) (storage.RevisionRepository, context.Context)) {
	t.Helper()
	h := func(test func(t *testing.T, r storage.RevisionRepository, ctx context.Context)) func(t *testing.T) {
		return func(t *testing.T) {
			r, ctx := newRepo(t)
			test(t, r, ctx)
		}
	}
	t.Run("AddAndFind", h(testRevisionAddAndFind))
	t.Run("RoundTrip", h(testRevisionRoundTrip))
	t.Run("Compound", h(testRevisionCompound))
	t.Run("KeepsIDAndTime", h(testRevisionKeepsIDAndTime))
	t.Run("Invalid", h(testRevisionInvalid))
	t.Run("NotFound", h(testRevisionNotFound))
	t.Run("Ordering", h(testRevisionOrdering))
	t.Run("Pagination", h(testRevisionPagination))
	t.Run("SubjectsIsolated", h(testRevisionSubjectsIsolated))
	t.Run("Prune", h(testRevisionPrune))
	t.Run("Deleted", h(testRevisionDeleted))
	t.Run("ReturnsCopies", h(testRevisionReturnsCopies))
	t.Run("ConcurrentAppends", h(testRevisionConcurrentAppends))
	t.Run("Sites", h(testRevisionSites))
}

// Fixed IDs the revision suite's entries use.
const (
	entryA = "01J0000000000000000000000A"
	entryB = "01J0000000000000000000000B"
	entryC = "01J0000000000000000000000C"
)

func addRevision(t *testing.T, r storage.RevisionRepository, ctx context.Context, rev *content.Revision) *content.Revision {
	t.Helper()
	if err := r.Add(ctx, rev); err != nil {
		t.Fatalf("Add(%s, %s): %v", rev.Subject, rev.Action, err)
	}
	return rev
}

func listRevisions(t *testing.T, r storage.RevisionRepository, ctx context.Context, s content.RevisionSubject, page storage.RevisionPage) []*content.Revision {
	t.Helper()
	list, err := r.List(ctx, s, page)
	if err != nil {
		t.Fatalf("List(%s, %+v): %v", s, page, err)
	}
	return list
}

func revisionIDs(list []*content.Revision) []string {
	ids := make([]string, len(list))
	for i, rev := range list {
		ids[i] = rev.ID
	}
	return ids
}

func entryRevision(collection, id string, action content.RevisionAction, title string) *content.Revision {
	return &content.Revision{
		Subject: content.EntrySubject(collection, id),
		Action:  action,
		Slug:    "post",
		Status:  content.StatusDraft,
		Data:    map[string]any{"title": title},
	}
}

func testRevisionAddAndFind(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	before := time.Now().UTC().Truncate(time.Second)
	rev := addRevision(t, r, ctx, entryRevision("blog", entryA, content.RevisionCreated, "Hello"))
	if !content.ValidID(rev.ID) {
		t.Fatalf("Add assigned ID %q, want a ULID", rev.ID)
	}
	if rev.CreatedAt.Before(before.Add(-time.Minute)) || rev.CreatedAt.After(time.Now().Add(time.Minute)) || rev.CreatedAt.Location() != time.UTC || rev.CreatedAt.Nanosecond() != 0 {
		t.Fatalf("Add set CreatedAt %v, want now in UTC to the second", rev.CreatedAt)
	}
	got, err := r.Find(ctx, rev.ID)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got.ID != rev.ID || got.Subject != rev.Subject || got.Action != content.RevisionCreated || !got.CreatedAt.Equal(rev.CreatedAt) {
		t.Fatalf("Find = %+v, want %+v", got, rev)
	}
	if got.Data["title"] != "Hello" || got.Slug != "post" || got.Status != content.StatusDraft {
		t.Fatalf("Find's snapshot = %+v", got)
	}
	n, err := r.Count(ctx, rev.Subject)
	if err != nil || n != 1 {
		t.Fatalf("Count = %d, %v; want 1", n, err)
	}
}

func testRevisionRoundTrip(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	date := time.Date(2024, 5, 1, 14, 30, 0, 0, time.FixedZone("CEST", 2*3600))
	data := map[string]any{
		"title":     "Ærlig talt — “quoted”: yes",
		"body":      "# Heading\n\nA paragraph.\n\n- one\n- two\n",
		"looks":     "2024-05-01",
		"number":    "0123",
		"truthy":    "yes",
		"empty":     "",
		"spaces":    "  padded  ",
		"published": true,
		"off":       false,
		"count":     int64(42),
		"big":       int64(1) << 52,
		"negative":  int64(-7),
		"ratio":     1.5,
		"when":      date,
		"tags":      []string{"go", "cms"},
		"nothing":   []string{},
		"mixed":     []any{"a", int64(1), true},
		"nested":    map[string]any{"b": "two", "a": []any{"x", "y"}},
	}
	rev := addRevision(t, r, ctx, &content.Revision{
		Subject:        content.EntrySubject("blog", entryA),
		Action:         content.RevisionPublished,
		ActorID:        "42",
		ActorName:      "Ada Lovelace",
		Message:        "Fixed the intro\nand the title",
		Slug:           "hello-world",
		Status:         content.StatusPublished,
		Date:           date,
		EntryCreatedAt: time.Date(2024, 4, 30, 9, 0, 0, 0, time.UTC),
		Data:           data,
	})
	got, err := r.Find(ctx, rev.ID)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	want := content.PlainData(data)
	if !reflect.DeepEqual(got.Data, want) {
		t.Errorf("data round trip:\n got %#v\nwant %#v", got.Data, want)
	}
	if got.ActorID != "42" || got.ActorName != "Ada Lovelace" || got.Message != "Fixed the intro\nand the title" {
		t.Errorf("actor and message = %q %q %q", got.ActorID, got.ActorName, got.Message)
	}
	if got.Slug != "hello-world" || got.Status != content.StatusPublished || !got.Date.Equal(date) || got.Date.Location() != time.UTC {
		t.Errorf("attributes = %q %q %v", got.Slug, got.Status, got.Date)
	}
	if !got.EntryCreatedAt.Equal(time.Date(2024, 4, 30, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("EntryCreatedAt = %v", got.EntryCreatedAt)
	}
	if got.Action != content.RevisionPublished {
		t.Errorf("Action = %q", got.Action)
	}

	// A global set's values, and an entry without a date or data.
	g := addRevision(t, r, ctx, &content.Revision{Subject: content.GlobalSubject("site"), Action: content.RevisionUpdated, Data: map[string]any{"site_name": "Mine"}})
	got, err = r.Find(ctx, g.ID)
	if err != nil {
		t.Fatalf("Find(global): %v", err)
	}
	if got.Subject != content.GlobalSubject("site") || got.Data["site_name"] != "Mine" || got.Slug != "" || !got.Date.IsZero() {
		t.Errorf("global revision = %+v", got)
	}
	e := addRevision(t, r, ctx, &content.Revision{Subject: content.EntrySubject("blog", entryB), Action: content.RevisionCreated, Slug: "bare", Status: content.StatusDraft})
	got, err = r.Find(ctx, e.ID)
	if err != nil {
		t.Fatalf("Find(bare): %v", err)
	}
	if !got.Date.IsZero() || len(got.Data) != 0 || got.ActorID != "" || got.Message != "" {
		t.Errorf("bare revision = %+v", got)
	}
}

func testRevisionKeepsIDAndTime(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	id := content.NewID()
	at := time.Date(2023, 1, 2, 3, 4, 5, 600, time.UTC)
	rev := entryRevision("blog", entryA, content.RevisionUpdated, "First")
	rev.ID, rev.CreatedAt = id, at
	addRevision(t, r, ctx, rev)
	if rev.ID != id || !rev.CreatedAt.Equal(at.Truncate(time.Second)) {
		t.Fatalf("Add changed the ID or time to %s %v", rev.ID, rev.CreatedAt)
	}
	// Revisions never change: adding the ID again keeps the first.
	again := entryRevision("blog", entryA, content.RevisionUpdated, "Second")
	again.ID = id
	addRevision(t, r, ctx, again)
	got, err := r.Find(ctx, id)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got.Data["title"] != "First" || !got.CreatedAt.Equal(at.Truncate(time.Second)) {
		t.Fatalf("after adding the ID again: %+v", got)
	}
	if n, _ := r.Count(ctx, rev.Subject); n != 1 {
		t.Fatalf("Count = %d, want 1", n)
	}
}

func testRevisionInvalid(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	for name, rev := range map[string]*content.Revision{
		"kind":       {Subject: content.RevisionSubject{Kind: "page", Handle: "blog"}, Action: content.RevisionCreated},
		"handle":     {Subject: content.EntrySubject("Blog Posts", entryA), Action: content.RevisionCreated},
		"entry id":   {Subject: content.EntrySubject("blog", "not-an-id"), Action: content.RevisionCreated},
		"global id":  {Subject: content.RevisionSubject{Kind: content.SubjectGlobal, Handle: "site", Entry: entryA}, Action: content.RevisionCreated},
		"action":     {Subject: content.EntrySubject("blog", entryA), Action: "archived"},
		"id":         {ID: "nope", Subject: content.EntrySubject("blog", entryA), Action: content.RevisionCreated},
		"data key":   {Subject: content.EntrySubject("blog", entryA), Action: content.RevisionCreated, Data: map[string]any{"Bad Key": 1}},
		"traversal":  {Subject: content.EntrySubject("..", entryA), Action: content.RevisionCreated},
		"status":     {Subject: content.EntrySubject("blog", entryA), Action: content.RevisionCreated, Status: "archived"},
		"no subject": {Action: content.RevisionCreated},
	} {
		if err := r.Add(ctx, rev); err == nil {
			t.Errorf("Add with an invalid %s: no error", name)
		}
	}
	subjects, err := r.Subjects(ctx)
	if err != nil || len(subjects) != 0 {
		t.Fatalf("after invalid adds, Subjects = %v, %v; want none", subjects, err)
	}
}

func testRevisionNotFound(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	for _, id := range []string{content.NewID(), "not-an-id", ""} {
		_, err := r.Find(ctx, id)
		var nf *storage.NotFoundError
		if !errors.As(err, &nf) || nf.Kind != content.KindRevision || !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Find(%q) = %v, want a *NotFoundError of kind revision", id, err)
		}
	}
	list, err := r.List(ctx, content.EntrySubject("blog", entryA), storage.RevisionPage{})
	if err != nil || list == nil || len(list) != 0 {
		t.Errorf("List of a subject without revisions = %v, %v; want empty", list, err)
	}
	if n, err := r.Count(ctx, content.GlobalSubject("site")); err != nil || n != 0 {
		t.Errorf("Count = %d, %v", n, err)
	}
	if deleted, err := r.Deleted(ctx, "blog"); err != nil || len(deleted) != 0 {
		t.Errorf("Deleted = %v, %v", deleted, err)
	}
	if _, err := r.List(ctx, content.EntrySubject("blog", "bad"), storage.RevisionPage{}); err == nil {
		t.Error("List of an invalid subject: no error")
	}
}

func testRevisionOrdering(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	s := content.EntrySubject("blog", entryA)
	var ids []string
	for i := range 7 {
		ids = append(ids, addRevision(t, r, ctx, entryRevision("blog", entryA, content.RevisionUpdated, fmt.Sprint("v", i))).ID)
	}
	slices.Reverse(ids)
	list := listRevisions(t, r, ctx, s, storage.RevisionPage{})
	if got := revisionIDs(list); !slices.Equal(got, ids) {
		t.Fatalf("List = %v, want newest first %v", got, ids)
	}
	if list[0].Data["title"] != "v6" || list[6].Data["title"] != "v0" {
		t.Fatalf("List's first and last = %v, %v", list[0].Data, list[6].Data)
	}
	// IDs added out of order (as a copy adds them) still list by ID.
	early := entryRevision("blog", entryA, content.RevisionCreated, "early")
	early.ID = "00000000000000000000000001"
	addRevision(t, r, ctx, early)
	list = listRevisions(t, r, ctx, s, storage.RevisionPage{})
	if list[len(list)-1].ID != early.ID {
		t.Fatalf("the earliest ID lists at %v", revisionIDs(list))
	}
}

func testRevisionPagination(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	s := content.GlobalSubject("site")
	var ids []string
	for i := range 5 {
		ids = append(ids, addRevision(t, r, ctx, &content.Revision{Subject: s, Action: content.RevisionUpdated, Data: map[string]any{"n": int64(i)}}).ID)
	}
	slices.Reverse(ids)
	for _, tc := range []struct {
		page storage.RevisionPage
		want []string
	}{
		{storage.RevisionPage{Limit: 2}, ids[:2]},
		{storage.RevisionPage{Limit: 2, Offset: 2}, ids[2:4]},
		{storage.RevisionPage{Limit: 2, Offset: 4}, ids[4:]},
		{storage.RevisionPage{Limit: 2, Offset: 5}, nil},
		{storage.RevisionPage{Offset: 3}, ids[3:]},
		{storage.RevisionPage{Limit: 10}, ids},
	} {
		got := revisionIDs(listRevisions(t, r, ctx, s, tc.page))
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("List(%+v) = %v, want %v", tc.page, got, tc.want)
		}
	}
	if n, err := r.Count(ctx, s); err != nil || n != 5 {
		t.Errorf("Count = %d, %v; want 5", n, err)
	}
}

func testRevisionSubjectsIsolated(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	subjects := []content.RevisionSubject{
		content.EntrySubject("blog", entryA),
		content.EntrySubject("blog", entryB),
		content.EntrySubject("pages", entryA),
		content.GlobalSubject("blog"),
		content.GlobalSubject("site"),
	}
	for i, s := range subjects {
		for range i + 1 {
			addRevision(t, r, ctx, &content.Revision{Subject: s, Action: content.RevisionUpdated, Slug: "x", Status: content.StatusDraft, Data: map[string]any{"subject": s.String()}})
		}
	}
	for i, s := range subjects {
		list := listRevisions(t, r, ctx, s, storage.RevisionPage{})
		if len(list) != i+1 {
			t.Errorf("%s has %d revisions, want %d", s, len(list), i+1)
		}
		for _, rev := range list {
			if rev.Subject != s || rev.Data["subject"] != s.String() {
				t.Errorf("%s lists a revision of %s", s, rev.Subject)
			}
		}
		if n, _ := r.Count(ctx, s); n != i+1 {
			t.Errorf("Count(%s) = %d, want %d", s, n, i+1)
		}
	}
	got, err := r.Subjects(ctx)
	if err != nil {
		t.Fatalf("Subjects: %v", err)
	}
	if !slices.Equal(got, subjects) {
		t.Errorf("Subjects = %v, want %v", got, subjects)
	}
}

func testRevisionPrune(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	s := content.EntrySubject("blog", entryA)
	other := content.EntrySubject("blog", entryB)
	var ids []string
	for i := range 10 {
		ids = append(ids, addRevision(t, r, ctx, entryRevision("blog", entryA, content.RevisionUpdated, fmt.Sprint(i))).ID)
		addRevision(t, r, ctx, entryRevision("blog", entryB, content.RevisionUpdated, fmt.Sprint(i)))
	}
	slices.Reverse(ids)
	if n, err := r.Prune(ctx, s, 0); err != nil || n != 0 {
		t.Fatalf("Prune(keep 0) = %d, %v; want nothing pruned", n, err)
	}
	if n, err := r.Prune(ctx, s, 20); err != nil || n != 0 {
		t.Fatalf("Prune(keep 20) = %d, %v; want nothing pruned", n, err)
	}
	n, err := r.Prune(ctx, s, 3)
	if err != nil || n != 7 {
		t.Fatalf("Prune(keep 3) = %d, %v; want 7", n, err)
	}
	if got := revisionIDs(listRevisions(t, r, ctx, s, storage.RevisionPage{})); !slices.Equal(got, ids[:3]) {
		t.Fatalf("after pruning, List = %v, want the newest 3 %v", got, ids[:3])
	}
	if _, err := r.Find(ctx, ids[5]); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Find(pruned) = %v, want not found", err)
	}
	if c, _ := r.Count(ctx, other); c != 10 {
		t.Fatalf("pruning one subject left %d revisions of another, want 10", c)
	}
	if n, err := r.Prune(ctx, s, 3); err != nil || n != 0 {
		t.Fatalf("pruning again = %d, %v; want 0", n, err)
	}
}

func testRevisionDeleted(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	add := func(collection, id string, action content.RevisionAction) *content.Revision {
		return addRevision(t, r, ctx, entryRevision(collection, id, action, string(action)))
	}
	add("blog", entryA, content.RevisionCreated)
	deletedA := add("blog", entryA, content.RevisionDeleted)
	add("blog", entryB, content.RevisionCreated)
	add("blog", entryB, content.RevisionDeleted)
	add("blog", entryB, content.RevisionRestored)
	add("blog", entryC, content.RevisionDeleted)
	add("blog", entryC, content.RevisionCreated)
	deletedC := add("blog", entryC, content.RevisionDeleted)
	add("pages", entryA, content.RevisionDeleted)
	addRevision(t, r, ctx, &content.Revision{Subject: content.GlobalSubject("blog"), Action: content.RevisionUpdated})
	got, err := r.Deleted(ctx, "blog")
	if err != nil {
		t.Fatalf("Deleted: %v", err)
	}
	if ids := revisionIDs(got); !slices.Equal(ids, []string{deletedC.ID, deletedA.ID}) {
		t.Fatalf("Deleted(blog) = %v, want %v (C, then A)", ids, []string{deletedC.ID, deletedA.ID})
	}
	if got[0].Subject != content.EntrySubject("blog", entryC) || got[0].Data["title"] != "deleted" {
		t.Fatalf("Deleted's revision = %+v", got[0])
	}
	if pages, _ := r.Deleted(ctx, "pages"); len(pages) != 1 {
		t.Fatalf("Deleted(pages) = %d revisions, want 1", len(pages))
	}
	if none, _ := r.Deleted(ctx, "news"); len(none) != 0 {
		t.Fatalf("Deleted(news) = %v", none)
	}
}

func testRevisionReturnsCopies(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	data := map[string]any{"title": "Hello", "tags": []string{"a"}}
	rev := addRevision(t, r, ctx, &content.Revision{Subject: content.GlobalSubject("site"), Action: content.RevisionUpdated, Data: data})
	data["title"] = "Changed after Add"
	got, _ := r.Find(ctx, rev.ID)
	got.Data["title"] = "Changed after Find"
	got.Data["tags"].([]string)[0] = "z"
	again, err := r.Find(ctx, rev.ID)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if again.Data["title"] != "Hello" || again.Data["tags"].([]string)[0] != "a" {
		t.Fatalf("the stored revision changed: %v", again.Data)
	}
}

func testRevisionConcurrentAppends(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	s := content.EntrySubject("blog", entryA)
	const workers, each = 8, 6
	var wg sync.WaitGroup
	errs := make(chan error, workers*each)
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				rev := entryRevision("blog", entryA, content.RevisionUpdated, fmt.Sprintf("w%d-%d", w, i))
				if err := r.Add(ctx, rev); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Add: %v", err)
	}
	list := listRevisions(t, r, ctx, s, storage.RevisionPage{})
	if len(list) != workers*each {
		t.Fatalf("after %d concurrent adds, %d revisions", workers*each, len(list))
	}
	seen := map[string]bool{}
	for i, rev := range list {
		if seen[rev.ID] {
			t.Fatalf("revision %s listed twice", rev.ID)
		}
		seen[rev.ID] = true
		if i > 0 && rev.ID >= list[i-1].ID {
			t.Fatalf("List is not newest first at %d: %s after %s", i, rev.ID, list[i-1].ID)
		}
	}
	// Pruning while adding keeps at least the newest.
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 5 {
			_ = r.Add(ctx, entryRevision("blog", entryA, content.RevisionUpdated, fmt.Sprint("late", i)))
		}
	}()
	go func() {
		defer wg.Done()
		for range 3 {
			if _, err := r.Prune(ctx, s, 4); err != nil {
				t.Errorf("concurrent Prune: %v", err)
			}
		}
	}()
	wg.Wait()
	if _, err := r.Prune(ctx, s, 4); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if n, _ := r.Count(ctx, s); n != 4 {
		t.Fatalf("after pruning to 4, Count = %d", n)
	}
	if list := listRevisions(t, r, ctx, s, storage.RevisionPage{}); list[0].Data["title"] != "late4" {
		t.Fatalf("the newest revision after pruning is %v, want late4", list[0].Data["title"])
	}
}

// testRevisionCompound stores the snapshot of an entry holding compound
// values: it comes back in plain form (nested dates as RFC 3339 strings),
// and normalising it through the blueprint, as restoring it does, gives
// the canonical values again.
func testRevisionCompound(t *testing.T, r storage.RevisionRepository, ctx context.Context) {
	types := content.NewFieldTypes()
	e := &content.Entry{ID: entryA, Collection: "structured", Slug: "page", Data: CompoundData()}
	rev := addRevision(t, r, ctx, content.RevisionOf(e, content.RevisionUpdated))
	got, err := r.Find(ctx, rev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d := sameValues(content.PlainData(CompoundData()), got.Data); d != "" {
		t.Errorf("snapshot read back:\n%s", d)
	}
	if !content.SameSnapshot(got, content.RevisionOf(e, content.RevisionUpdated)) {
		t.Errorf("SameSnapshot is false for the stored snapshot and the entry's")
	}
	restored, err := CompoundBlueprint().Validate(types, got.Data)
	if err != nil {
		t.Fatalf("the snapshot does not validate: %v", err)
	}
	if d := sameValues(CompoundData(), restored); d != "" {
		t.Errorf("the snapshot, normalised:\n%s", d)
	}
	got.Data["blocks"].([]any)[3].(map[string]any)["topics"].([]string)[0] = "changed"
	got.Data["address"].(map[string]any)["city"] = "changed"
	again, err := r.Find(ctx, rev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d := sameValues(content.PlainData(CompoundData()), again.Data); d != "" {
		t.Errorf("changing a returned snapshot changed the store:\n%s", d)
	}
}
