package storagetest

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// TopicBlueprint returns the blueprint of the suite's "topics" taxonomy:
// the fields a term may have besides its title.
func TopicBlueprint() *content.Blueprint {
	return &content.Blueprint{
		Handle: "topic",
		Fields: []content.Field{
			{Handle: "summary", Type: "textarea"},
			{Handle: "content", Type: "markdown"},
			{Handle: "featured", Type: "toggle"},
			{Handle: "since", Type: "date"},
		},
	}
}

func testTaxonomies(t *testing.T, store storage.Store, ctx context.Context) {
	repo := store.Taxonomies()
	list, err := repo.All(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("All on an empty store = %v, %v; want none", list, err)
	}
	_, err = repo.Find(ctx, "tags")
	wantNotFound(t, err, "Find unknown taxonomy")
	var nf *storage.NotFoundError
	if errors.As(err, &nf) && (nf.Kind != "taxonomy" || nf.Key != "tags") {
		t.Errorf("NotFoundError = %+v, want Kind taxonomy, Key tags", nf)
	}

	for _, tax := range []*content.Taxonomy{
		{Handle: "tags", Title: "Tags", Route: "/tags/{slug}"},
		{Handle: "categories", Blueprint: "topic"},
	} {
		if err := repo.Save(ctx, tax); err != nil {
			t.Fatalf("Save(%s): %v", tax.Handle, err)
		}
	}
	list, err = repo.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var handles []string
	for _, tax := range list {
		handles = append(handles, tax.Handle)
	}
	if !slices.Equal(handles, []string{"categories", "tags"}) {
		t.Errorf("All = %v, want [categories tags] sorted by handle", handles)
	}
	got, err := repo.Find(ctx, "tags")
	if err != nil {
		t.Fatal(err)
	}
	if want := (&content.Taxonomy{Handle: "tags", Title: "Tags", Route: "/tags/{slug}"}); !reflect.DeepEqual(got, want) {
		t.Errorf("Find = %+v, want %+v", got, want)
	}
	got.Title = "Mutated"
	if again, _ := repo.Find(ctx, "tags"); again.Title != "Tags" {
		t.Errorf("changing a returned taxonomy changed the store")
	}

	// Replacing a definition.
	if err := repo.Save(ctx, &content.Taxonomy{Handle: "tags", Title: "Labels"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.Find(ctx, "tags"); got.Title != "Labels" || got.Route != "" {
		t.Errorf("after replacing, Find = %+v", got)
	}

	var cerr *content.ConfigError
	if err := repo.Save(ctx, &content.Taxonomy{Handle: "Bad Handle"}); !errors.As(err, &cerr) {
		t.Errorf("Save with an invalid handle: got %v, want a *content.ConfigError", err)
	}
	if err := repo.Save(ctx, &content.Taxonomy{Handle: "x", Route: "tags/{slug}"}); !errors.As(err, &cerr) {
		t.Errorf("Save with a relative route: got %v, want a *content.ConfigError", err)
	}

	if err := repo.Delete(ctx, "categories"); err != nil {
		t.Fatal(err)
	}
	wantNotFound(t, repo.Delete(ctx, "categories"), "Delete unknown taxonomy")
	if list, _ := repo.All(ctx); len(list) != 1 {
		t.Errorf("All after Delete = %v, want one taxonomy", list)
	}
}

// setupTerms creates the "tags" taxonomy, without a blueprint, and the
// "topics" taxonomy, with TopicBlueprint.
func (s *suite) setupTerms(t *testing.T) {
	t.Helper()
	if err := s.store.Blueprints().Save(s.ctx, TopicBlueprint()); err != nil {
		t.Fatal(err)
	}
	for _, tax := range []*content.Taxonomy{
		{Handle: "tags", Title: "Tags", Route: "/tags/{slug}"},
		{Handle: "topics", Title: "Topics", Blueprint: "topic"},
	} {
		if err := s.store.Taxonomies().Save(s.ctx, tax); err != nil {
			t.Fatalf("saving taxonomy %q: %v", tax.Handle, err)
		}
	}
}

func (s *suite) findTerm(t *testing.T, taxonomy, slug string) *content.Term {
	t.Helper()
	term, err := s.store.Terms().Find(s.ctx, taxonomy, slug)
	if err != nil {
		t.Fatalf("Find(%s, %s): %v", taxonomy, slug, err)
	}
	return term
}

func testTerms(t *testing.T, s *suite) {
	s.setupTerms(t)
	ctx, terms := s.ctx, s.store.Terms()

	list, err := terms.All(ctx, "tags")
	if err != nil || len(list) != 0 {
		t.Fatalf("All with no stored terms = %v, %v; want none", list, err)
	}
	_, err = terms.Find(ctx, "tags", "go")
	wantNotFound(t, err, "Find a term without stored data")
	var nf *storage.NotFoundError
	if errors.As(err, &nf) && (nf.Kind != "term" || nf.Key != "tags/go") {
		t.Errorf("NotFoundError = %+v, want Kind term, Key tags/go", nf)
	}
	_, err = terms.All(ctx, "nope")
	wantNotFound(t, err, "All of an unknown taxonomy")
	wantNotFound(t, terms.Save(ctx, &content.Term{Taxonomy: "nope", Slug: "go"}), "Save into an unknown taxonomy")
	wantNotFound(t, terms.Delete(ctx, "tags", "go"), "Delete a term without stored data")

	since := time.Date(2009, 11, 10, 0, 0, 0, 0, time.UTC)
	data := map[string]any{"summary": "A language.\nFrom Google.", "content": "# Go\n\nSimple, *reliable*.", "featured": true, "since": since}
	before := time.Now().Add(-time.Second)
	topic := &content.Term{Taxonomy: "topics", Slug: "go", Title: "Go: the language", Data: data}
	if err := terms.Save(ctx, topic); err != nil {
		t.Fatal(err)
	}
	if topic.CreatedAt.Before(before.Truncate(time.Second)) || !topic.UpdatedAt.Equal(topic.CreatedAt) {
		t.Errorf("Save wrote back CreatedAt %v, UpdatedAt %v; want now, twice", topic.CreatedAt, topic.UpdatedAt)
	}
	for _, slug := range []string{"zig", "c", "laravel-go"} {
		if err := terms.Save(ctx, &content.Term{Taxonomy: "tags", Slug: slug}); err != nil {
			t.Fatalf("Save(tags/%s): %v", slug, err)
		}
	}
	if err := terms.Save(ctx, &content.Term{Taxonomy: "tags", Slug: "go", Title: "Go"}); err != nil {
		t.Fatal(err)
	}

	got := s.findTerm(t, "topics", "go")
	if got.Taxonomy != "topics" || got.Slug != "go" || got.Title != "Go: the language" {
		t.Errorf("Find = %+v", got)
	}
	if d := diffData(data, got.Data); d != "" {
		t.Errorf("term data did not round-trip:\n%s", d)
	}
	if !got.CreatedAt.Equal(topic.CreatedAt) || !got.UpdatedAt.Equal(topic.UpdatedAt) {
		t.Errorf("stored timestamps %v, %v differ from those written back, %v, %v", got.CreatedAt, got.UpdatedAt, topic.CreatedAt, topic.UpdatedAt)
	}
	if got := s.findTerm(t, "tags", "zig"); got.Title != "" || len(got.Data) != 0 {
		t.Errorf("a term saved with only its slug came back as %+v", got)
	}

	list, err = terms.All(ctx, "tags")
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, term := range list {
		slugs = append(slugs, term.Slug)
	}
	if !slices.Equal(slugs, []string{"c", "go", "laravel-go", "zig"}) {
		t.Errorf("All = %v, want [c go laravel-go zig] sorted by slug", slugs)
	}
	if list, _ := terms.All(ctx, "topics"); len(list) != 1 || list[0].Slug != "go" {
		t.Errorf("All(topics) = %v, want the one term: terms are per taxonomy", list)
	}

	// Copies.
	got.Data["summary"] = "Mutated"
	got.Title = "Mutated"
	topic.Data["summary"] = "Mutated after save"
	if again := s.findTerm(t, "topics", "go"); again.Title != "Go: the language" || again.Data["summary"] != "A language.\nFrom Google." {
		t.Errorf("changing a saved or returned term changed the store: %+v", again)
	}

	// An unchanged save writes nothing.
	time.Sleep(1100 * time.Millisecond)
	first := s.findTerm(t, "topics", "go")
	same := first.Clone()
	if err := terms.Save(ctx, same); err != nil {
		t.Fatal(err)
	}
	if again := s.findTerm(t, "topics", "go"); !again.UpdatedAt.Equal(first.UpdatedAt) || !same.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("saving an unchanged term changed UpdatedAt from %v to %v", first.UpdatedAt, again.UpdatedAt)
	}

	// An update keeps CreatedAt and advances UpdatedAt.
	upd := first.Clone()
	upd.Title = ""
	delete(upd.Data, "featured")
	upd.CreatedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) // Ignored on update.
	if err := terms.Save(ctx, upd); err != nil {
		t.Fatal(err)
	}
	again := s.findTerm(t, "topics", "go")
	if again.Title != "" || again.DisplayTitle() != "Go" {
		t.Errorf("after clearing the title, Title %q, DisplayTitle %q; want \"\" and \"Go\"", again.Title, again.DisplayTitle())
	}
	if _, ok := again.Data["featured"]; ok {
		t.Errorf("removed field is still stored")
	}
	if !again.CreatedAt.Equal(first.CreatedAt) || !again.UpdatedAt.After(first.UpdatedAt) {
		t.Errorf("update: CreatedAt %v -> %v, UpdatedAt %v -> %v; want CreatedAt kept and UpdatedAt later", first.CreatedAt, again.CreatedAt, first.UpdatedAt, again.UpdatedAt)
	}

	// A new term keeps the CreatedAt the caller set.
	created := time.Date(2020, 3, 4, 5, 6, 7, 0, time.FixedZone("x", 3600))
	old := &content.Term{Taxonomy: "tags", Slug: "old", CreatedAt: created}
	if err := terms.Save(ctx, old); err != nil {
		t.Fatal(err)
	}
	if got := s.findTerm(t, "tags", "old"); !got.CreatedAt.Equal(created) {
		t.Errorf("CreatedAt = %v, want the caller's %v", got.CreatedAt, created)
	}

	// Invalid terms.
	var verr *content.ValidationError
	for _, bad := range []*content.Term{
		{Taxonomy: "tags", Slug: "Not A Slug"},
		{Taxonomy: "tags", Slug: ""},
		{Taxonomy: "tags", Slug: "two", Title: "two\nlines"},
		{Taxonomy: "tags", Slug: "two", Data: map[string]any{"slug": "x"}},
	} {
		if err := terms.Save(ctx, bad); !errors.As(err, &verr) {
			t.Errorf("Save(%+v): got %v, want a *content.ValidationError", bad, err)
		}
	}

	// A taxonomy with stored terms cannot be deleted.
	if err := s.store.Taxonomies().Delete(ctx, "topics"); !errors.Is(err, storage.ErrTaxonomyNotEmpty) {
		t.Errorf("deleting a taxonomy with stored terms: got %v, want ErrTaxonomyNotEmpty", err)
	}
	if err := terms.Delete(ctx, "topics", "go"); err != nil {
		t.Fatal(err)
	}
	_, err = terms.Find(ctx, "topics", "go")
	wantNotFound(t, err, "Find a deleted term")
	if _, err := terms.Find(ctx, "tags", "go"); err != nil {
		t.Errorf("deleting topics/go deleted tags/go: %v", err)
	}
	if err := s.store.Taxonomies().Delete(ctx, "topics"); err != nil {
		t.Errorf("deleting a taxonomy without stored terms: %v", err)
	}
}

// testCountItems checks CountItems against content.CountItems on the
// entries each query matches, for list fields of every kind, with values
// as Skriveri writes them and as it does not.
func testCountItems(t *testing.T, s *suite) {
	s.saveMatrix(t)
	for _, c := range []string{"matrix", "odd"} {
		t.Run(c, func(t *testing.T) {
			all, err := s.entries().Query(s.ctx, content.NewQuery(c))
			if err != nil {
				t.Fatal(err)
			}
			base := content.NewQuery(c)
			for _, q := range []content.EntryQuery{
				base,
				base.WithStatus(content.StatusPublished),
				base.Where("topics", content.Contains, "go"),
				base.Where("count", content.Gte, 5),
				base.Where("title", content.Ne, "beta").WithSearch("a"),
				base.OrderBy("title", content.Desc).WithLimit(2).WithOffset(1), // Order and page are ignored.
				base.Where("slug", content.Eq, "nope"),
			} {
				for _, field := range []string{"topics", "tags", "refs", "files", "extra", "other", "title", "missing"} {
					got, err := s.entries().CountItems(s.ctx, q, field)
					if err != nil {
						t.Errorf("%s: CountItems(%s): %v", describeQuery(q), field, err)
						continue
					}
					unpaged := q
					unpaged.Orders, unpaged.Limit, unpaged.Offset = nil, 0, 0
					want := content.CountItems(unpaged.Apply(all), field)
					if !reflect.DeepEqual(got, want) {
						t.Errorf("%s: CountItems(%s) = %v, want %v", describeQuery(q), field, got, want)
					}
				}
			}
		})
	}
	got, err := s.entries().CountItems(s.ctx, content.NewQuery("matrix"), "topics")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{"go": 3, "laravel-go": 1, "cms": 1}; !reflect.DeepEqual(got, want) {
		t.Errorf("CountItems(matrix, topics) = %v, want %v", got, want)
	}
	_, err = s.entries().CountItems(s.ctx, content.NewQuery("nope"), "topics")
	wantNotFound(t, err, "CountItems in an unknown collection")
}
