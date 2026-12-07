package storage

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/caskstack/skriveri/content"
)

// Compose returns a [Store] whose collections and blueprints come from
// config and whose entries come from entries. It is how a content driver
// that stores only entries, such as the database driver, joins the
// configuration that always lives in files:
//
//	config, err := flatfile.Open(dir, flatfile.WithoutEntries())
//	// ...
//	store := storage.Compose(config, entriesRepo)
//
// The composed store keeps the rules that span both halves:
//
//   - Deleting a collection returns a *NotFoundError when it does not exist,
//     and an error wrapping [ErrCollectionNotEmpty] while entries holds
//     entries in it (counted with [EntryRepository.Count]). The check and
//     the delete are two steps, so an entry saved between them is left
//     without a collection; it reappears once the collection is defined
//     again.
//   - Saving an entry into a collection that does not exist is the entry
//     repository's to refuse: give it config's collection repository (the
//     database driver takes one for that reason).
//
// Global set definitions come from config too. Their values come from the
// repository [WithGlobals] gives, or else from config.
//
// Close closes config, then entries if it implements [io.Closer].
func Compose(config Store, entries EntryRepository, opts ...ComposeOption) Store {
	s := &composed{config: config, entries: entries}
	for _, opt := range opts {
		opt(s)
	}

	return s
}

// ComposeOption configures a store [Compose] returns.
type ComposeOption func(*composed)

// WithGlobals makes the composed store keep global sets' values in globals,
// such as the database driver's repository, rather than in config.
func WithGlobals(globals GlobalRepository) ComposeOption {
	return func(s *composed) { s.globals = globals }
}

type composed struct {
	config  Store
	entries EntryRepository
	globals GlobalRepository
}

func (s *composed) Entries() EntryRepository { return s.entries }

func (s *composed) Collections() CollectionRepository {
	return composedCollections{CollectionRepository: s.config.Collections(), entries: s.entries}
}

func (s *composed) Blueprints() BlueprintRepository { return s.config.Blueprints() }

func (s *composed) GlobalSets() GlobalSetRepository { return s.config.GlobalSets() }

func (s *composed) Globals() GlobalRepository {
	if s.globals != nil {
		return s.globals
	}

	return s.config.Globals()
}

func (s *composed) Close() error {
	err := s.config.Close()
	if c, ok := s.entries.(io.Closer); ok {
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
	n, err := r.entries.Count(ctx, content.NewQuery(handle))
	if err != nil {
		return fmt.Errorf("skriveri: cannot count the entries of collection %q before deleting it: %w", handle, err)
	}
	if n > 0 {
		return fmt.Errorf("skriveri: collection %q still has %d entries; delete them first: %w", handle, n, ErrCollectionNotEmpty)
	}
	return r.CollectionRepository.Delete(ctx, handle)
}
