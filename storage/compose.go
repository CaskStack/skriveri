package storage

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/caskstack/skriveri/content"
)

// ComposeOption adds a repository of content other than entries to a store
// [Compose] builds.
type ComposeOption func(*composed)

// WithTerms makes the composed store's terms come from terms rather than
// from the configuration store. The database driver keeps terms in the
// database beside entries.
func WithTerms(terms TermRepository) ComposeOption {
	return func(s *composed) { s.terms = terms }
}

// Compose returns a [Store] whose collections, blueprints, and taxonomies
// come from config and whose entries come from entries. Terms come from
// config too, unless [WithTerms] gives another repository. It is how a
// content driver that stores only content, such as the database driver,
// joins the configuration that always lives in files:
//
//	config, err := flatfile.Open(dir, flatfile.WithoutEntries())
//	// ...
//	store := storage.Compose(config, entriesRepo, storage.WithTerms(termsRepo))
//
// The composed store keeps the rules that span both halves:
//
//   - Deleting a collection returns a *NotFoundError when it does not exist,
//     and an error wrapping [ErrCollectionNotEmpty] while entries holds
//     entries in it (counted with [EntryRepository.Count]). The check and
//     the delete are two steps, so an entry saved between them is left
//     without a collection; it reappears once the collection is defined
//     again.
//   - Deleting a taxonomy whose terms come from another repository returns
//     an error wrapping [ErrTaxonomyNotEmpty] while that repository holds
//     terms of it.
//   - Saving an entry into a collection that does not exist, or a term
//     into a taxonomy that does not exist, is the entry or term
//     repository's to refuse: give it config's repositories (the database
//     driver takes them for that reason).
//
// Global set and form definitions come from config too. Global set values come from the
// repository [WithGlobals] gives, or else from config.
//
// Close closes config, then entries and terms if they implement
// [io.Closer].
func Compose(config Store, entries EntryRepository, opts ...ComposeOption) Store {
	s := &composed{config: config, entries: entries}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// WithGlobals makes the composed store keep global sets' values in globals,
// such as the database driver's repository, rather than in config.
func WithGlobals(globals GlobalRepository) ComposeOption {
	return func(s *composed) { s.globals = globals }
}

type composed struct {
	config  Store
	entries EntryRepository
	// terms is nil when the terms are config's.
	terms TermRepository
	// globals is nil when the global values are config's.
	globals GlobalRepository
}

func (s *composed) Entries() EntryRepository { return s.entries }

func (s *composed) Collections() CollectionRepository {
	return composedCollections{CollectionRepository: s.config.Collections(), entries: s.entries}
}

func (s *composed) Blueprints() BlueprintRepository { return s.config.Blueprints() }

func (s *composed) Taxonomies() TaxonomyRepository {
	if s.terms == nil {
		return s.config.Taxonomies()
	}
	return composedTaxonomies{TaxonomyRepository: s.config.Taxonomies(), terms: s.terms}
}

func (s *composed) Terms() TermRepository {
	if s.terms == nil {
		return s.config.Terms()
	}
	return s.terms
}

func (s *composed) GlobalSets() GlobalSetRepository { return s.config.GlobalSets() }

func (s *composed) Globals() GlobalRepository {
	if s.globals != nil {
		return s.globals
	}

	return s.config.Globals()
}

func (s *composed) Navigations() NavigationRepository { return s.config.Navigations() }

func (s *composed) PageTrees() PageTreeRepository { return s.config.PageTrees() }

func (s *composed) Forms() FormRepository { return s.config.Forms() }

func (s *composed) Close() error {
	err := s.config.Close()
	if c, ok := s.entries.(io.Closer); ok {
		err = errors.Join(err, c.Close())
	}
	if c, ok := s.terms.(io.Closer); ok && any(s.terms) != any(s.entries) {
		err = errors.Join(err, c.Close())
	}
	return err
}

// composedCollections refuses to delete a collection that still has
// entries in the entry repository.
type composedCollections struct {
	CollectionRepository
	entries EntryRepository
}

func (r composedCollections) Delete(ctx context.Context, handle string) error {
	if _, err := r.CollectionRepository.Find(ctx, handle); err != nil {
		return err
	}
	n, err := r.entries.Count(ctx, content.NewQuery(handle).WithSite(content.AllSites))
	if err != nil {
		return fmt.Errorf("skriveri: cannot count the entries of collection %q before deleting it: %w", handle, err)
	}
	if n > 0 {
		return fmt.Errorf("skriveri: collection %q still has %d entries; delete them first: %w", handle, n, ErrCollectionNotEmpty)
	}
	return r.CollectionRepository.Delete(ctx, handle)
}

// composedTaxonomies refuses to delete a taxonomy that still has terms in
// the term repository.
type composedTaxonomies struct {
	TaxonomyRepository
	terms TermRepository
}

func (r composedTaxonomies) Delete(ctx context.Context, handle string) error {
	if _, err := r.TaxonomyRepository.Find(ctx, handle); err != nil {
		return err
	}
	terms, err := r.terms.All(ctx, handle)
	if err != nil {
		return fmt.Errorf("skriveri: cannot list the terms of taxonomy %q before deleting it: %w", handle, err)
	}
	if len(terms) > 0 {
		return fmt.Errorf("skriveri: taxonomy %q still has %d stored terms; delete them first: %w", handle, len(terms), ErrTaxonomyNotEmpty)
	}
	return r.TaxonomyRepository.Delete(ctx, handle)
}
