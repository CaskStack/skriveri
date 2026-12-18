package skriveri

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The service layer for taxonomies and their terms. A taxonomy is
// configuration (taxonomies/{handle}.yaml). Its terms are the slugs that
// entries hold in fields of type "terms" naming it, and a term exists as
// soon as one entry uses it; a term may also have stored data, its title
// and the values of the taxonomy's blueprint, which [CMS.SaveTerm] writes.
//
// Term permissions ("view tags terms", "edit terms", ...) govern the
// taxonomy and its terms' data. Typing a new term into an entry's terms
// field needs only the entry permissions. Renaming, merging, and deleting
// a term change every entry that uses it, whatever collection it is in:
// the term permission covers those changes, and no entry permission is
// checked for them.

// Taxonomies returns every taxonomy, sorted by handle. With an actor in
// ctx, it returns only those whose terms the actor may view.
func (c *CMS) Taxonomies(ctx context.Context) ([]*content.Taxonomy, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	all, err := s.Taxonomies().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*content.Taxonomy, 0, len(all))
	for _, t := range all {
		ok, err := c.allowed(ctx, TermAbility(content.TermView, t.Handle))
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, t)
		}
	}

	return out, nil
}

// Taxonomy returns the taxonomy with the given handle, or an error
// matching [storage.ErrNotFound]. An actor in ctx needs view on its terms.
func (c *CMS) Taxonomy(ctx context.Context, handle string) (*content.Taxonomy, error) {
	if err := c.allowTerms(ctx, content.TermView, handle); err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return s.Taxonomies().Find(ctx, handle)
}

// TaxonomyBlueprint returns the blueprint of a taxonomy's terms: the
// fields a term may have besides its title. A taxonomy without one, or
// whose blueprint does not exist, gets an empty blueprint, so its terms
// hold only a title; [CMS.Problems] reports a missing one. An actor in ctx
// needs view on the taxonomy's terms.
func (c *CMS) TaxonomyBlueprint(ctx context.Context, taxonomy string) (*content.Blueprint, error) {
	tax, err := c.Taxonomy(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return termBlueprintOf(ctx, s, tax)
}

func termBlueprintOf(ctx context.Context, s storage.Store, tax *content.Taxonomy) (*content.Blueprint, error) {
	if tax.Blueprint == "" {
		return &content.Blueprint{}, nil
	}
	bp, err := s.Blueprints().Find(ctx, tax.Blueprint)
	if errors.Is(err, storage.ErrNotFound) {
		return &content.Blueprint{Handle: tax.Blueprint}, nil
	}

	return bp, err
}

// TermSchema returns the JSON Schema (draft 2020-12) of a term's data in a
// taxonomy, with its title as the property "title", so an agent can learn
// what a term may hold before it saves one.
func (c *CMS) TermSchema(ctx context.Context, taxonomy string) (map[string]any, error) {
	tax, err := c.Taxonomy(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	bp, err := c.TaxonomyBlueprint(ctx, taxonomy)
	if err != nil {
		return nil, err
	}
	schema := bp.JSONSchema(c.types)
	props, _ := schema["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
		schema["properties"] = props
	}
	props[content.TermAttrTitle] = map[string]any{
		"type":        "string",
		"maxLength":   200,
		"description": "The term's name for people, one line. Leave it out to show the slug made readable (\"laravel-go\" shows as \"Laravel Go\").",
	}
	schema["title"] = tax.TaxonomyTitle() + " term"

	return schema, nil
}

// CreateTaxonomy creates a taxonomy. It refuses, with an error matching
// [ErrExists], when one with the handle exists, and refuses a blueprint
// that does not exist. An invalid definition returns a
// *content.ConfigError. An actor in ctx needs the super permission.
func (c *CMS) CreateTaxonomy(ctx context.Context, tax *content.Taxonomy) error {
	if err := c.Authorize(ctx, Ability{Action: "create", Kind: AbilityTaxonomies}); err != nil {
		return err
	}
	if tax == nil {
		return errors.New("skriveri: CreateTaxonomy needs a taxonomy")
	}
	if err := tax.Check(); err != nil {
		return err
	}
	if tax.Route != "" && !strings.Contains(tax.Route, "{slug}") {
		return &content.ConfigError{Kind: "taxonomy", Handle: tax.Handle, Problems: []string{fmt.Sprintf("route %q must contain {slug}, the term's slug, such as \"/tags/{slug}\"", tax.Route)}}
	}
	s, err := c.Store()
	if err != nil {
		return err
	}
	if _, err := s.Taxonomies().Find(ctx, tax.Handle); err == nil {
		return &existsError{fmt.Sprintf("skriveri: taxonomy %q already exists: choose another handle", tax.Handle)}
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if tax.Blueprint != "" {
		if _, err := s.Blueprints().Find(ctx, tax.Blueprint); errors.Is(err, storage.ErrNotFound) {
			return &content.ConfigError{Kind: "taxonomy", Handle: tax.Handle, Problems: []string{fmt.Sprintf("blueprint %q does not exist: create it first, or leave the blueprint out for terms with only a title", tax.Blueprint)}}
		} else if err != nil {
			return err
		}
	}

	return s.Taxonomies().Save(ctx, tax)
}

// termRef is a collection whose blueprint has terms fields that hold a
// taxonomy's terms, at the top level or inside compound fields.
type termRef struct {
	collection string
	bp         *content.Blueprint
	// taxonomy is the taxonomy the fields hold.
	taxonomy string
	// fields are the handles of the top-level terms fields, in blueprint
	// order.
	fields []string
	// nests is true when a terms field of the taxonomy sits inside a
	// compound field, so the collection is scanned rather than queried.
	nests bool
	// tree is true when the collection is a page tree.
	tree bool
}

// isTermsOf accepts the terms fields of a taxonomy.
func isTermsOf(taxonomy string) func(content.Field) bool {
	return func(f content.Field) bool {
		return f.Type == content.TermsFieldType && content.TermsTaxonomy(f) == taxonomy
	}
}

// spec returns what to look for to find slug in the collection.
func (t termRef) spec(slug string) refSpec {
	return refSpec{match: isTermsOf(t.taxonomy), op: content.Contains, value: slug}
}

// termFields returns the collections that have a terms field holding a
// taxonomy's terms, at any depth, by collection handle.
func termFields(ctx context.Context, s storage.Store, taxonomy string) ([]termRef, error) {
	cols, err := s.Collections().All(ctx)
	if err != nil {
		return nil, err
	}
	match := isTermsOf(taxonomy)
	var out []termRef
	for _, col := range cols {
		bp, err := blueprintOf(ctx, s, col)
		if err != nil {
			return nil, err
		}
		nests := nestsMatch(bp.Fields, match)
		fields := topFields(bp.Fields, match)
		if len(fields) > 0 || nests {
			out = append(out, termRef{collection: col.Handle, bp: bp, taxonomy: taxonomy, fields: fields, nests: nests, tree: col.Tree})
		}
	}

	return out, nil
}

// termScope says which entries a term count counts.
type termScope int

const (
	// everyEntry counts entries of every status.
	everyEntry termScope = iota
	// publicEntries counts what the public site shows: published entries
	// not dated in the future.
	publicEntries
	// publishedEntries counts published entries, the future-dated too, as
	// the site's IncludeFuture option shows them.
	publishedEntries
)

// termCounts counts, for each slug, the entries in scope that hold it in
// the taxonomy's terms fields. An entry with two terms fields naming the
// taxonomy counts once in each that holds the slug. The public scopes do
// not count a term held only inside a disabled set. Values that are not
// valid slugs are left out. Terms are shared by every site: every entry
// counts every site's entries, and the public scopes only the entries of
// the site ctx works in, as the public site shows them.
func (c *CMS) termCounts(ctx context.Context, s storage.Store, taxonomy string, scope termScope) (map[string]int, error) {
	fields, err := termFields(ctx, s, taxonomy)
	if err != nil {
		return nil, err
	}
	now := clockNow(ctx)
	out := map[string]int{}
	site := content.AllSites
	if scope != everyEntry {
		if site, err = c.scopeSite(ctx, ""); err != nil {
			site = ""
		}
	}
	for _, ref := range fields {
		q := content.NewQuery(ref.collection).WithSite(site)
		if scope != everyEntry {
			q = q.WithStatus(content.StatusPublished)
		}
		// A page tree hides a branch under a hidden page, which the store
		// cannot tell: the public scopes scan its entries and keep those
		// the tree shows.
		tree := ref.tree && scope != everyEntry
		if ref.nests || tree {
			// Compound values cannot be counted by the store: scan, and
			// count each entry once in each terms field, at any depth,
			// that holds the slug.
			// The public scopes leave out terms in disabled sets, which
			// the public site does not show.
			match := isTermsOf(taxonomy)
			var shown []*content.Entry
			count := func(e *content.Entry) error {
				if scope == publicEntries && e.Date.After(now) {
					expireStaticAt(ctx, e.Date)
					return nil
				}
				perField := map[string]map[string]bool{}
				for _, n := range content.FindValues(c.types, ref.bp.Fields, e.Data, match) {
					if scope != everyEntry && n.Disabled {
						continue
					}
					if perField[n.DefinitionPath] == nil {
						perField[n.DefinitionPath] = map[string]bool{}
					}
					for _, slug := range stringList(n.Value) {
						perField[n.DefinitionPath][slug] = true
					}
				}
				for _, slugs := range perField {
					for slug := range slugs {
						if content.ValidSlug(slug) {
							out[slug]++
						}
					}
				}
				return nil
			}
			err := scanEntries(ctx, q, s.Entries().Query, func(e *content.Entry) error {
				if tree {
					shown = append(shown, e)
					return nil
				}
				return count(e)
			})
			if err != nil {
				return nil, err
			}
			if tree {
				if shown, err = c.visiblePages(ctx, shown, scope == publishedEntries); err != nil {
					return nil, err
				}
				for _, e := range shown {
					if err := count(e); err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		for _, field := range ref.fields {
			counts, err := s.Entries().CountItems(ctx, q, field)
			if err != nil {
				return nil, err
			}
			if scope == publicEntries {
				future, err := s.Entries().CountItems(ctx, q.Where(content.AttrDate, content.Gt, now), field)
				if err != nil {
					return nil, err
				}
				// The grouped count gives no publication dates to expire at.
				if len(future) > 0 {
					markStaticDynamic(ctx)
				}
				for slug, n := range future {
					counts[slug] -= n
				}
			}
			for slug, n := range counts {
				if n > 0 && content.ValidSlug(slug) {
					out[slug] += n
				}
			}
		}
	}

	return out, nil
}

// TermsOptions selects and orders the terms [CMS.Terms] lists.
type TermsOptions struct {
	// Search keeps the terms whose title or slug contains the text,
	// ignoring case.
	Search string
	// Sort is "title" (the default), "slug", or "count", the number of
	// entries that use the term.
	Sort string
	// Desc reverses the order. Terms with equal titles or counts are
	// ordered by slug.
	Desc bool
	// Limit and Offset select a page; a Limit of 0 is no limit.
	Limit  int
	Offset int
}

// The orders [TermsOptions] takes.
const (
	TermSortTitle = "title"
	TermSortSlug  = "slug"
	TermSortCount = "count"
)

// TermSummary is one term of a taxonomy as [CMS.Terms] lists it.
type TermSummary struct {
	// Slug identifies the term.
	Slug string `json:"slug"`
	// Title is the term's title, or its slug made readable when it has
	// none.
	Title string `json:"title"`
	// Count is how many entries use the term.
	Count int `json:"count"`
	// Stored is true when the term has stored data, so it exists even
	// when no entry uses it.
	Stored bool `json:"stored"`
	// UpdatedAt is when the term's stored data last changed; zero when it
	// has none.
	UpdatedAt time.Time `json:"updated_at,omitzero"`
	// Version is the term's version for [WithExpectedVersion]: of its
	// stored data, or of none when it has none.
	Version string `json:"version"`
}

// Terms lists a taxonomy's terms: those with stored data and those that
// entries use, each with the number of entries that use it, searched,
// sorted, and paged as opts says. It returns the page and the number of
// terms in all. Counts include entries of every status and collection,
// whatever collections an actor in ctx may view; an actor needs view on
// the taxonomy's terms.
//
// Counting reads no entries: it is the entry repository's CountItems,
// which the database driver runs as one grouped query per terms field.
func (c *CMS) Terms(ctx context.Context, taxonomy string, opts TermsOptions) ([]TermSummary, int, error) {
	if err := c.allowTerms(ctx, content.TermView, taxonomy); err != nil {
		return nil, 0, err
	}

	return c.terms(ctx, taxonomy, opts, everyEntry)
}

// terms is Terms without the permission check, counting the entries in
// scope. Unless scope is everyEntry, the listing is the public site's: it
// leaves out terms no counted entry uses.
func (c *CMS) terms(ctx context.Context, taxonomy string, opts TermsOptions, scope termScope) ([]TermSummary, int, error) {
	switch opts.Sort {
	case "", TermSortTitle, TermSortSlug, TermSortCount:
	default:
		return nil, 0, fmt.Errorf("skriveri: cannot sort terms by %q: use %q, %q, or %q", opts.Sort, TermSortTitle, TermSortSlug, TermSortCount)
	}
	if opts.Limit < 0 || opts.Offset < 0 {
		return nil, 0, fmt.Errorf("skriveri: the limit and offset of a list of terms must not be negative; got %d and %d", opts.Limit, opts.Offset)
	}
	s, err := c.Store()
	if err != nil {
		return nil, 0, err
	}
	if _, err := s.Taxonomies().Find(ctx, taxonomy); err != nil {
		return nil, 0, err
	}
	stored, err := s.Terms().All(ctx, taxonomy)
	if err != nil {
		return nil, 0, err
	}
	counts, err := c.termCounts(ctx, s, taxonomy, scope)
	if err != nil {
		return nil, 0, err
	}
	bySlug := map[string]*TermSummary{}
	for _, t := range stored {
		bySlug[t.Slug] = &TermSummary{Slug: t.Slug, Title: t.DisplayTitle(), Stored: true, UpdatedAt: t.UpdatedAt, Version: storage.TermVersion(t)}
	}
	for slug, n := range counts {
		sum := bySlug[slug]
		if sum == nil {
			sum = &TermSummary{Slug: slug, Title: content.TermTitle(slug), Version: storage.TermVersion(nil)}
			bySlug[slug] = sum
		}
		sum.Count = n
	}
	search := strings.ToLower(strings.TrimSpace(opts.Search))
	list := make([]TermSummary, 0, len(bySlug))
	for _, sum := range bySlug {
		if scope != everyEntry && sum.Count == 0 {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(sum.Title), search) && !strings.Contains(sum.Slug, search) {
			continue
		}
		list = append(list, *sum)
	}
	slices.SortFunc(list, func(a, b TermSummary) int {
		var r int
		switch opts.Sort {
		case TermSortCount:
			r = cmp.Compare(a.Count, b.Count)
		case TermSortSlug:
		default:
			r = cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		}
		if opts.Desc {
			r = -r
		}

		return cmp.Or(r, cmp.Compare(a.Slug, b.Slug))
	})
	total := len(list)
	if opts.Offset >= len(list) {
		list = list[:0]
	} else {
		list = list[opts.Offset:]
	}
	if opts.Limit > 0 && opts.Limit < len(list) {
		list = list[:opts.Limit]
	}

	return list, total, nil
}

// entriesUsing returns every entry, of every site, that holds slug in one
// of the terms fields of refs, at any depth, once each. Collections whose
// terms fields are all at the top level are queried; those that nest them
// are scanned (see the comment of references.go).
func (c *CMS) entriesUsing(ctx context.Context, s storage.Store, refs []termRef, slug string) ([]*content.Entry, error) {
	var out []*content.Entry
	for _, ref := range refs {
		found, err := c.entriesReferencing(ctx, s.Entries().Query, ref.collection, content.AllSites, ref.bp, ref.spec(slug))
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}

	return out, nil
}

// termUsage returns how many entries, of every site, hold slug in the
// taxonomy's terms fields.
func (c *CMS) termUsage(ctx context.Context, s storage.Store, refs []termRef, slug string) (int, error) {
	n := 0
	for _, ref := range refs {
		if !ref.nests && len(ref.fields) == 1 {
			k, err := s.Entries().Count(ctx, content.NewQuery(ref.collection).WithSite(content.AllSites).Where(ref.fields[0], content.Contains, slug))
			if err != nil {
				return 0, err
			}
			n += k
			continue
		}
		found, err := c.entriesUsing(ctx, s, []termRef{ref}, slug)
		if err != nil {
			return 0, err
		}
		n += len(found)
	}

	return n, nil
}

// allowEntryRewrites checks, before anything changes, that ctx may save
// every entry a term rename or delete rewrites, as editing each would
// need: the term permission alone does not reach other collections.
func (c *CMS) allowEntryRewrites(ctx context.Context, using []*content.Entry) error {
	for _, e := range using {
		if err := c.allowEntryRewrite(ctx, e); err != nil {
			return err
		}
	}

	return nil
}

// refFor returns the reference of refs for a collection.
func refFor(refs []termRef, collection string) termRef {
	for _, r := range refs {
		if r.collection == collection {
			return r
		}
	}

	return termRef{}
}

// rewriteEntryTerm returns an entry's data with term from replaced by to,
// or removed when to is "", in every terms field of the taxonomy at any
// depth, and whether it changed. A term held at the top level and inside a
// compound field changes in both.
func (c *CMS) rewriteEntryTerm(bp *content.Blueprint, data map[string]any, taxonomy, from, to string) (map[string]any, bool) {
	return c.rewriteReferences(bp.Fields, data, isTermsOf(taxonomy), func(n content.ValueNode) (any, bool) {
		if !slices.Contains(stringList(n.Value), from) {
			return nil, false
		}
		out, _ := replaceTerm(n.Value, from, to).([]string)
		if len(out) == 0 {
			return nil, true
		}

		return out, true
	})
}

// Term returns a term of a taxonomy: its stored data, or, for a term that
// entries use but that has none, a term with only its taxonomy and slug
// (whose DisplayTitle is the slug made readable, and whose timestamps are
// zero). A term that has neither is an error matching
// [storage.ErrNotFound]. An actor in ctx needs view on the taxonomy's
// terms.
func (c *CMS) Term(ctx context.Context, taxonomy, slug string) (*content.Term, error) {
	if err := c.allowTerms(ctx, content.TermView, taxonomy); err != nil {
		return nil, err
	}
	s, err := c.Store()
	if err != nil {
		return nil, err
	}

	return c.findTerm(ctx, s, taxonomy, slug)
}

func (c *CMS) findTerm(ctx context.Context, s storage.Store, taxonomy, slug string) (*content.Term, error) {
	if _, err := s.Taxonomies().Find(ctx, taxonomy); err != nil {
		return nil, err
	}
	t, err := s.Terms().Find(ctx, taxonomy, slug)
	if err == nil || !errors.Is(err, storage.ErrNotFound) {
		return t, err
	}
	fields, err := termFields(ctx, s, taxonomy)
	if err != nil {
		return nil, err
	}
	n := 0
	if content.ValidSlug(slug) {
		if n, err = c.termUsage(ctx, s, fields, slug); err != nil {
			return nil, err
		}
	}
	if n == 0 {
		return nil, &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + slug}
	}

	return &content.Term{Taxonomy: taxonomy, Slug: slug, Data: map[string]any{}}, nil
}

// TermUsage returns how many entries use a term, in every collection and
// of every status. An actor in ctx needs view on the taxonomy's terms.
func (c *CMS) TermUsage(ctx context.Context, taxonomy, slug string) (int, error) {
	if err := c.allowTerms(ctx, content.TermView, taxonomy); err != nil {
		return 0, err
	}
	s, err := c.Store()
	if err != nil {
		return 0, err
	}
	if _, err := s.Taxonomies().Find(ctx, taxonomy); err != nil {
		return 0, err
	}
	fields, err := termFields(ctx, s, taxonomy)
	if err != nil {
		return 0, err
	}

	return c.termUsage(ctx, s, fields, slug)
}

// SaveTerm validates a term against its taxonomy's blueprint and stores its
// data, creating the term when it has none, and returns it as stored. Its
// slug must be a valid slug, its title one line of at most 200 characters,
// and its data the blueprint's fields; problems are returned together as a
// *content.ValidationError naming the taxonomy, the term, and the
// blueprint. A term needs no stored data to exist, and an entry may use a
// term SaveTerm never saw. An actor in ctx needs edit on the taxonomy's
// terms; the check comes before validation. A version from
// [WithExpectedVersion] (a [TermSummary]'s) limits the save to the term
// as it was read, atomically; otherwise it fails with a
// *VersionConflictError.
func (c *CMS) SaveTerm(ctx context.Context, t *content.Term) (*content.Term, error) {
	if t == nil {
		return nil, errors.New("skriveri: cannot save a nil term")
	}
	if err := c.allowTerms(ctx, content.TermEdit, t.Taxonomy); err != nil {
		return nil, err
	}
	s, term, err := c.checkTerm(ctx, t)
	if err != nil {
		return nil, err
	}
	if err := requireVersioning(ctx, s.Terms()); err != nil {
		return nil, err
	}
	if err := s.Terms().Save(ctx, term); err != nil {
		return nil, err
	}

	return s.Terms().Find(ctx, term.Taxonomy, term.Slug)
}

// ValidateTerm checks a term exactly as [CMS.SaveTerm] does, without
// storing it.
func (c *CMS) ValidateTerm(ctx context.Context, t *content.Term) error {
	if t == nil {
		return errors.New("skriveri: cannot save a nil term")
	}
	if err := c.allowTerms(ctx, content.TermEdit, t.Taxonomy); err != nil {
		return err
	}
	_, _, err := c.checkTerm(ctx, t)

	return err
}

func (c *CMS) checkTerm(ctx context.Context, t *content.Term) (storage.Store, *content.Term, error) {
	s, err := c.Store()
	if err != nil {
		return nil, nil, err
	}
	tax, err := s.Taxonomies().Find(ctx, t.Taxonomy)
	if err != nil {
		return nil, nil, err
	}
	bp, err := termBlueprintOf(ctx, s, tax)
	if err != nil {
		return nil, nil, err
	}
	term := t.Clone()
	term.Title = strings.TrimSpace(term.Title)
	verr := &content.ValidationError{Taxonomy: tax.Handle, Term: term.Slug, Blueprint: bp.Handle}
	attrs := term.Clone()
	attrs.Data = nil
	if err := attrs.Check(); err != nil {
		var attrErr *content.ValidationError
		if !errors.As(err, &attrErr) {
			return nil, nil, err
		}
		verr.Errors = append(verr.Errors, attrErr.Errors...)
	}
	// A set of a type the blueprint dropped that the stored term already
	// holds unchanged does not block the save.
	var held *content.HeldSets
	if stored, err := s.Terms().Find(ctx, tax.Handle, term.Slug); err == nil {
		held = content.HeldSetsOf(c.types, bp.Fields, stored.Data)
	}
	data, err := bp.ValidateKeeping(c.types, withoutEmpty(term.Data), held)
	if err != nil {
		var dataErr *content.ValidationError
		if !errors.As(err, &dataErr) {
			return nil, nil, err
		}
		verr.Errors = append(verr.Errors, dataErr.Errors...)
	}
	if len(verr.Errors) > 0 {
		return nil, nil, verr
	}
	term.Data = withoutEmpty(data)

	return s, term, nil
}

// DeleteTerm deletes a term's stored data and, with removeFromEntries,
// removes the term from every entry that uses it, and returns how many
// entries it changed. Without removeFromEntries, a term that entries use
// keeps existing, without its data. A term that has neither stored data
// nor entries is an error matching [storage.ErrNotFound]. An actor in ctx
// needs delete on the taxonomy's terms and, with removeFromEntries, the
// right to save every entry that uses the term, as [CMS.RenameTerm]
// checks it; a working copy current with an entry it changes gets the
// same change and stays current.
//
// The entries, then the global sets whose values hold the term, then the
// data of the terms that hold it in a terms field of their own taxonomy's
// blueprint, are changed one by one, before the data is deleted; each is
// read again just before it is changed, so an edit saved since is kept. If
// one fails, the error says so and calling DeleteTerm again finishes the
// job. The count is of entries only. A version from [WithExpectedVersion]
// must match the term's stored data when it is read; otherwise nothing
// changes and it fails with a *VersionConflictError.
func (c *CMS) DeleteTerm(ctx context.Context, taxonomy, slug string, removeFromEntries bool) (int, error) {
	if err := c.allowTerms(ctx, content.TermDelete, taxonomy); err != nil {
		return 0, err
	}
	s, err := c.Store()
	if err != nil {
		return 0, err
	}
	if _, err := s.Taxonomies().Find(ctx, taxonomy); err != nil {
		return 0, err
	}
	terms := s.Terms()
	old, err := terms.Find(ctx, taxonomy, slug)
	stored := err == nil
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return 0, err
	}
	if !stored {
		old = nil
	}
	if err := storage.CheckVersion(ctx, storage.TermVersion(old)); err != nil {
		return 0, err
	}
	ctx = storage.WithoutExpectedVersion(ctx)
	deleteCtx := WithExpectedVersion(ctx, storage.TermVersion(old))
	if stored {
		if err := requireVersioning(deleteCtx, terms); err != nil {
			return 0, err
		}
	}
	fields, err := termFields(ctx, s, taxonomy)
	if err != nil {
		return 0, err
	}
	var using []*content.Entry
	if content.ValidSlug(slug) {
		if using, err = c.entriesUsing(ctx, s, fields, slug); err != nil {
			return 0, err
		}
	}
	if !stored && len(using) == 0 {
		return 0, &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + slug}
	}
	if removeFromEntries {
		if err := c.allowEntryRewrites(ctx, using); err != nil {
			return 0, err
		}
	}
	changed := 0
	if removeFromEntries {
		rctx := termChange(ctx, slug, "")
		for _, e := range using {
			ref := refFor(fields, e.Collection)
			var denied error
			did, err := c.saveTermRewrite(rctx, s, e.ID, func(fresh *content.Entry) bool {
				// The entry may have changed since the check above, such as
				// being published, so the right to save it is checked again.
				if denied = c.allowEntryRewrite(rctx, fresh); denied != nil {
					return false
				}
				data, dirty := c.rewriteEntryTerm(ref.bp, fresh.Data, taxonomy, slug, "")
				if dirty {
					fresh.Data = withoutEmpty(data)
				}

				return dirty
			})
			if err = errors.Join(err, denied); err != nil {
				return changed, fmt.Errorf("skriveri: removed term %q of taxonomy %q from %d entries, but could not save entry %q in collection %q: %w; delete the term again to finish", slug, taxonomy, changed, e.Slug, e.Collection, err)
			}
			if did {
				changed++
			}
		}
		if _, err := c.rewriteGlobalTerms(rctx, s, taxonomy, slug, ""); err != nil {
			return changed, fmt.Errorf("%w; delete the term again to finish", err)
		}
		if _, err := c.rewriteTermData(rctx, s, taxonomy, slug, ""); err != nil {
			return changed, fmt.Errorf("%w; delete the term again to finish", err)
		}
	}
	if stored {
		if err := terms.Delete(deleteCtx, taxonomy, slug); err != nil && !errors.Is(err, storage.ErrNotFound) {
			return changed, err
		}
	}

	return changed, nil
}

// RenameTerm gives a term a new slug: it moves the term's stored data to
// the new slug and replaces the old slug with the new one in every entry
// that uses it, and returns how many entries it changed. The new slug must
// be a valid slug (a *content.ValidationError otherwise).
//
// When a term with the new slug exists already (it has stored data, or an
// entry uses it), RenameTerm refuses with an error matching [ErrExists],
// unless merge is set: then the two terms become one, which keeps the
// existing term's data, and an entry holding both keeps the slug once. An
// old slug no entry uses and without data is an error matching
// [storage.ErrNotFound]. An actor in ctx needs edit on the taxonomy's
// terms, and the right to save every entry that uses the old slug (view
// and edit on its collection, publish where it is published, and its
// site), checked before anything changes. A working copy current with an
// entry it changes gets the same change and stays current.
//
// The destination data is written first, then entries change one by one, then the
// global sets whose values hold the term, then the data of the terms that
// hold it in a terms field of their own taxonomy's blueprint; each is read
// again just before it is changed. The source data is deleted last. If
// a save fails, reconcile both terms before resuming with merge set.
// The count is of entries only. A version from [WithExpectedVersion] must
// match the old term's, as DeleteTerm checks it.
func (c *CMS) RenameTerm(ctx context.Context, taxonomy, from, to string, merge bool) (int, error) {
	if err := c.allowTerms(ctx, content.TermEdit, taxonomy); err != nil {
		return 0, err
	}
	if !content.ValidSlug(to) {
		verr := &content.ValidationError{Taxonomy: taxonomy, Term: from}
		verr.Errors = append(verr.Errors, content.FieldError{Field: content.TermAttrSlug, Rule: "slug", Message: fmt.Sprintf("new slug %q is invalid: %s; such as %q", to, content.SlugRule, cmp.Or(content.Slugify(to), "laravel-go"))})
		return 0, verr
	}
	s, err := c.Store()
	if err != nil {
		return 0, err
	}
	if _, err := s.Taxonomies().Find(ctx, taxonomy); err != nil {
		return 0, err
	}
	if from == to {
		if _, err := c.findTerm(ctx, s, taxonomy, from); err != nil {
			return 0, err
		}
		return 0, nil
	}
	fields, err := termFields(ctx, s, taxonomy)
	if err != nil {
		return 0, err
	}
	terms := s.Terms()
	old, err := terms.Find(ctx, taxonomy, from)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return 0, err
	}
	if err != nil {
		old = nil
	}
	if err := storage.CheckVersion(ctx, storage.TermVersion(old)); err != nil {
		return 0, err
	}
	ctx = storage.WithoutExpectedVersion(ctx)
	var using []*content.Entry
	if content.ValidSlug(from) {
		if using, err = c.entriesUsing(ctx, s, fields, from); err != nil {
			return 0, err
		}
	}
	if old == nil && len(using) == 0 {
		return 0, &storage.NotFoundError{Kind: "term", Key: taxonomy + "/" + from}
	}
	if err := c.allowEntryRewrites(ctx, using); err != nil {
		return 0, err
	}
	target, err := terms.Find(ctx, taxonomy, to)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		return 0, err
	}
	if !merge {
		n := 0
		if target == nil {
			if n, err = c.termUsage(ctx, s, fields, to); err != nil {
				return 0, err
			}
		}
		if target != nil || n > 0 {
			return 0, &existsError{fmt.Sprintf("skriveri: term %q already exists in taxonomy %q: rename %q to another slug, or merge it into %q", to, taxonomy, from, to)}
		}
	}
	deleteCtx := WithExpectedVersion(ctx, storage.TermVersion(old))
	if old != nil {
		if err := requireVersioning(deleteCtx, terms); err != nil {
			return 0, err
		}
		if target == nil {
			moved := old.Clone()
			moved.Slug = to
			if err := terms.Save(WithExpectedVersion(ctx, storage.TermVersion(nil)), moved); err != nil {
				return 0, err
			}
		}
	}
	changed := 0
	rctx := termChange(ctx, from, to)
	for _, e := range using {
		ref := refFor(fields, e.Collection)
		var denied error
		did, err := c.saveTermRewrite(rctx, s, e.ID, func(fresh *content.Entry) bool {
			// As in DeleteTerm, the fresh copy's rights are checked again.
			if denied = c.allowEntryRewrite(rctx, fresh); denied != nil {
				return false
			}
			data, dirty := c.rewriteEntryTerm(ref.bp, fresh.Data, taxonomy, from, to)
			if dirty {
				fresh.Data = data
			}

			return dirty
		})
		if err = errors.Join(err, denied); err != nil {
			return changed, fmt.Errorf("skriveri: renamed term %q of taxonomy %q to %q in %d entries, but could not save entry %q in collection %q: %w; compare both terms before resuming with merge (keeps destination data)", from, taxonomy, to, changed, e.Slug, e.Collection, err)
		}
		if did {
			changed++
		}
	}
	if _, err := c.rewriteGlobalTerms(rctx, s, taxonomy, from, to); err != nil {
		return changed, fmt.Errorf("%w; compare both terms before resuming with merge (keeps destination data)", err)
	}
	if _, err := c.rewriteTermData(rctx, s, taxonomy, from, to); err != nil {
		return changed, fmt.Errorf("%w; compare both terms before resuming with merge (keeps destination data)", err)
	}

	// Retain a stored source until all rewrites succeed. A late conflict
	// can otherwise leave only global or term references, which cannot
	// identify the source for a retry.
	if old != nil {
		if err := terms.Delete(deleteCtx, taxonomy, from); err != nil && !errors.Is(err, storage.ErrNotFound) {
			return changed, fmt.Errorf("skriveri: could not remove source term %q after rewriting references to %q in taxonomy %q: %w; compare both terms before resuming with merge (keeps destination data)", from, to, taxonomy, err)
		}
	}
	return changed, nil
}

// replaceTerm returns a terms value with every from replaced by to, or
// removed when to is "", keeping the first of any duplicates.
func replaceTerm(v any, from, to string) any {
	items := stringList(v)
	out := make([]string, 0, len(items))
	for _, s := range items {
		if s == from {
			s = to
		}
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}

	return out
}

// TermEntries returns the entries that use a term, from every collection
// whose blueprint has a terms field naming the taxonomy, and how many
// there are in all. q selects and orders them: its status, conditions,
// search, orders, limit, and offset apply to every collection; its
// collection, when set, limits them to that collection. Without orders,
// the newest come first (by date, then by creation). An actor in ctx needs
// view on the taxonomy's terms, and gets entries only from the
// collections whose entries it may view.
func (c *CMS) TermEntries(ctx context.Context, taxonomy, slug string, q content.EntryQuery) ([]*content.Entry, int, error) {
	if err := c.allowTerms(ctx, content.TermView, taxonomy); err != nil {
		return nil, 0, err
	}

	return c.termEntries(ctx, taxonomy, slug, q, false, func(ctx context.Context, q content.EntryQuery) ([]*content.Entry, int, error) {
		ok, err := c.allowed(ctx, EntryAbility(content.ActionView, q.Collection))
		if err != nil || !ok {
			return nil, 0, err
		}
		n, err := c.CountEntries(ctx, q.WithLimit(0).WithOffset(0))
		if err != nil {
			return nil, 0, err
		}
		entries, err := c.Entries(ctx, q)

		return entries, n, err
	}, nil)
}

// termEntries is TermEntries with the query of one collection's entries
// run by find, which returns a page and the total. public leaves out
// entries that hold the term only inside a disabled set, as the public
// site does not show it there. all, when set, returns every entry a query
// selects in one read; it replaces the page-by-page scan of a collection
// that nests its terms field, whose pages would each cost a full read where
// find has to filter in memory (the public site's, with a scheduled entry).
func (c *CMS) termEntries(ctx context.Context, taxonomy, slug string, q content.EntryQuery, public bool, find func(context.Context, content.EntryQuery) ([]*content.Entry, int, error), all entryFinder) ([]*content.Entry, int, error) {
	s, err := c.Store()
	if err != nil {
		return nil, 0, err
	}
	if _, err := s.Taxonomies().Find(ctx, taxonomy); err != nil {
		return nil, 0, err
	}
	if q.Limit < 0 || q.Offset < 0 {
		return nil, 0, fmt.Errorf("skriveri: the limit and offset must not be negative; got %d and %d", q.Limit, q.Offset)
	}
	fields, err := termFields(ctx, s, taxonomy)
	if err != nil {
		return nil, 0, err
	}
	if len(q.Orders) == 0 {
		q.Orders = []content.Order{{Field: content.AttrDate, Dir: content.Desc}, {Field: content.AttrCreatedAt, Dir: content.Desc}}
	}
	var list []*content.Entry
	total := 0
	for _, ref := range fields {
		if q.Collection != "" && ref.collection != q.Collection {
			continue
		}
		cq := q
		cq.Collection = ref.collection
		cq.Conditions = slices.Clone(q.Conditions)
		if !ref.nests && len(ref.fields) == 1 {
			// The page can only come from each collection's first
			// offset+limit entries.
			cq = cq.Where(ref.fields[0], content.Contains, slug).WithOffset(0)
			if q.Limit > 0 {
				cq = cq.WithLimit(q.Offset + q.Limit)
			}
			found, n, err := find(ctx, cq)
			if err != nil {
				return nil, 0, err
			}
			list = append(list, found...)
			total += n
			continue
		}
		seen := map[string]bool{}
		if ref.nests {
			// Compound values are not queryable: page through the
			// collection's entries that q selects, and keep those that
			// hold the term at any depth.
			spec := ref.spec(slug)
			spec.public = public
			keep := func(e *content.Entry) error {
				if len(spec.nodes(c.types, ref.bp.Fields, e.Data)) > 0 && !seen[e.ID] {
					seen[e.ID] = true
					list = append(list, e)
					total++
				}
				return nil
			}
			var err error
			if all != nil {
				var entries []*content.Entry
				if entries, err = all(ctx, cq.WithOffset(0).WithLimit(0)); err == nil {
					for _, e := range entries {
						_ = keep(e)
					}
				}
			} else {
				err = scanEntries(ctx, cq.WithOffset(0).WithLimit(0), func(ctx context.Context, pq content.EntryQuery) ([]*content.Entry, error) {
					page, _, err := find(ctx, pq)
					return page, err
				}, keep)
			}
			if err != nil {
				return nil, 0, err
			}
			continue
		}
		// Two terms fields of one taxonomy: query each, once per entry.
		for _, field := range ref.fields {
			found, _, err := find(ctx, cq.Where(field, content.Contains, slug).WithOffset(0).WithLimit(0))
			if err != nil {
				return nil, 0, err
			}
			for _, e := range found {
				if !seen[e.ID] {
					seen[e.ID] = true
					list = append(list, e)
					total++
				}
			}
		}
	}
	q.Sort(list)

	return q.Paginate(list), total, nil
}
