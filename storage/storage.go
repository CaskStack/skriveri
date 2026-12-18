// Package storage defines the repository interfaces through which all of
// Skriveri reads and writes content and configuration, and the errors they
// return. Drivers live in subpackages (such as storage/flatfile) and must
// pass the contract tests in storage/storagetest.
//
// The package is plain Go with no dependency on Laravel Go.
package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/caskstack/skriveri/content"
)

// EntryRepository reads and writes entries. Save and Delete must check
// [WithExpectedVersion] against [EntryVersion] atomically with the write
// and return [ErrVersionConflict] on a mismatch, including a lost entry.
//
// Methods return copies: changing a returned entry does not change the
// store until it is passed to Save. All methods are safe for concurrent use.
type EntryRepository interface {
	// Find returns the entry with the given ID, or a *NotFoundError.
	Find(ctx context.Context, id string) (*content.Entry, error)
	// FindBySlug returns the entry with the given slug in a collection, in
	// the default site, or a *NotFoundError. It is FindBySlugInSite with
	// an empty site.
	FindBySlug(ctx context.Context, collection, slug string) (*content.Entry, error)
	// FindBySlugInSite returns the entry with the given slug in a
	// collection and site (empty for the default site), or a
	// *NotFoundError.
	FindBySlugInSite(ctx context.Context, collection, site, slug string) (*content.Entry, error)
	// Query returns the entries the query selects, with the semantics of
	// [content.EntryQuery.Apply]. An invalid query returns a
	// *content.QueryError; an unknown collection a *NotFoundError.
	Query(ctx context.Context, q content.EntryQuery) ([]*content.Entry, error)
	// Count returns how many entries the query matches, ignoring its Limit
	// and Offset.
	Count(ctx context.Context, q content.EntryQuery) (int, error)
	// Save creates or updates an entry.
	//
	// When e.ID is empty it creates the entry, assigning a new ID. When
	// e.ID is set and no entry has it, it creates the entry with that ID.
	// An empty status is saved as published. Save sets CreatedAt on create
	// (keeping a non-zero CreatedAt the caller set) and UpdatedAt on every
	// change, both in UTC truncated to the second; on update CreatedAt is
	// kept from the stored entry. Saving an entry whose slug, status, date,
	// and data are unchanged writes nothing and keeps UpdatedAt. Dates are
	// stored in UTC truncated to the second. Save writes the assigned ID,
	// status, dates, and timestamps back to e.
	//
	// The entry's Site is stored as it is: empty for the default site, so
	// a store never needs to know the default site's handle. Its Origin
	// is stored as it is too; that it names an entry is the caller's
	// rule. An entry can move between sites only through the caller.
	//
	// The collection must exist (else a *NotFoundError). The slug must be
	// unused by other entries of the collection in the same site (else a
	// *SlugTakenError).
	// The entry's attributes are checked with [content.Entry.Check] (a
	// *content.ValidationError); its data is not validated against the
	// blueprint: that is the caller's job, via [content.Blueprint.Validate].
	Save(ctx context.Context, e *content.Entry) error
	// Delete removes the entry with the given ID, or returns a
	// *NotFoundError.
	Delete(ctx context.Context, id string) error
	// CountItems returns, for each distinct string among the items of
	// field's list values in the entries q matches (ignoring its Orders,
	// Limit, and Offset), how many of those entries hold it, with the
	// semantics of [content.CountItems]: an entry counts once per string,
	// and values that are not lists, and items that are not strings, are
	// not counted. It is how a taxonomy's terms are counted without
	// reading every entry. field is a data field's handle.
	CountItems(ctx context.Context, q content.EntryQuery, field string) (map[string]int, error)
}

// EntryReindexer is implemented by entry repositories that keep a search
// index that can fall behind the entries it covers (the database driver's
// search column, after an upgrade or a blueprint change). Reaching it is
// optional: a repository without one, or without a stale index, has
// nothing to do.
type EntryReindexer interface {
	// Reindex brings the search index of a collection's entries, or of
	// every collection's when collection is empty, up to date with their
	// data and the collection's current blueprint, and returns how many
	// entries it changed. Searches are correct without it, only slower.
	// An unknown collection is a *NotFoundError.
	Reindex(ctx context.Context, collection string) (int, error)
}

// CollectionRepository reads and writes collection definitions.
type CollectionRepository interface {
	// All returns every collection, sorted by handle.
	All(ctx context.Context) ([]*content.Collection, error)
	// Find returns the collection with the given handle, or a
	// *NotFoundError.
	Find(ctx context.Context, handle string) (*content.Collection, error)
	// Save creates or replaces a collection definition. An invalid
	// definition returns a *content.ConfigError.
	Save(ctx context.Context, c *content.Collection) error
	// Delete removes a collection definition. It returns a *NotFoundError
	// when there is none, and an error wrapping [ErrCollectionNotEmpty]
	// while the collection still has entries.
	Delete(ctx context.Context, handle string) error
}

// BlueprintSources is the optional source-editing capability of a
// [BlueprintRepository]. Both built-in drivers provide it. The returned
// definitions are independent copies, sorted by handle.
type BlueprintSources interface {
	// Sources returns unexpanded definitions including their imports.
	Sources(ctx context.Context) ([]*content.Blueprint, error)
	// Fieldsets returns reusable groups of fields.
	Fieldsets(ctx context.Context) ([]*content.Blueprint, error)
	// SaveFieldset creates or replaces a fieldset and refreshes dependent blueprints.
	SaveFieldset(ctx context.Context, b *content.Blueprint) error
}

// BlueprintRepository reads and writes blueprint definitions. All and Find
// return expanded definitions. Use [BlueprintSources] for editable originals.
type BlueprintRepository interface {
	// All returns every blueprint, sorted by handle.
	All(ctx context.Context) ([]*content.Blueprint, error)
	// Find returns the blueprint with the given handle, or a
	// *NotFoundError.
	Find(ctx context.Context, handle string) (*content.Blueprint, error)
	// Save creates or replaces a blueprint definition. An invalid
	// definition, including an unknown field type, returns a
	// *content.ConfigError.
	Save(ctx context.Context, b *content.Blueprint) error
	// Delete removes a blueprint definition. It returns a *NotFoundError
	// when there is none, and an error wrapping [ErrBlueprintInUse] while
	// a collection uses it.
	Delete(ctx context.Context, handle string) error
}

// Store bundles the repositories a content driver provides.
type Store interface {
	// Entries returns the entry repository.
	Entries() EntryRepository
	// Collections returns the collection repository.
	Collections() CollectionRepository
	// Blueprints returns the blueprint repository.
	Blueprints() BlueprintRepository
	// Taxonomies returns the taxonomy repository.
	Taxonomies() TaxonomyRepository
	// Terms returns the term repository.
	Terms() TermRepository
	// GlobalSets returns the global set definition repository.
	GlobalSets() GlobalSetRepository
	// Globals returns the repository of global sets' values.
	Globals() GlobalRepository
	// Navigations returns the menu definitions across all sites.
	Navigations() NavigationRepository
	// PageTrees returns page trees across all collections and sites.
	PageTrees() PageTreeRepository
	// Forms returns the form definition repository.
	Forms() FormRepository
	// Close releases the store's resources, such as file watchers.
	Close() error
}

var (
	// ErrNotFound is matched by every *NotFoundError.
	ErrNotFound = errors.New("skriveri: not found")
	// ErrSlugTaken is matched by every *SlugTakenError.
	ErrSlugTaken = errors.New("skriveri: slug already taken")
	// ErrCollectionNotEmpty is returned when deleting a collection that
	// still has entries.
	ErrCollectionNotEmpty = errors.New("skriveri: collection is not empty")
	// ErrBlueprintInUse is returned when deleting a blueprint that a
	// collection still uses.
	ErrBlueprintInUse = errors.New("skriveri: blueprint is in use")
	// ErrTaxonomyNotEmpty is returned when deleting a taxonomy that still
	// has stored terms.
	ErrTaxonomyNotEmpty = errors.New("skriveri: taxonomy is not empty")
)

// NotFoundError reports that an entry, collection, or blueprint does not
// exist. It matches [ErrNotFound] with errors.Is.
type NotFoundError struct {
	// Kind is "entry", "collection", "blueprint", "taxonomy", "term", or
	// "global set".
	Kind string
	// Key identifies what was looked up: an ID, a handle,
	// "collection/slug" (or "collection/site/slug" in a site other than
	// the default), or for a term "taxonomy/slug".
	Key string
}

// Error implements error.
func (e *NotFoundError) Error() string {
	return fmt.Sprintf("skriveri: %s %q not found", e.Kind, e.Key)
}

// Is reports whether target is [ErrNotFound].
func (e *NotFoundError) Is(target error) bool { return target == ErrNotFound }

// SlugTakenError reports that another entry in the collection and site
// already uses the slug. It matches [ErrSlugTaken] with errors.Is.
type SlugTakenError struct {
	// Collection is the collection handle.
	Collection string
	// Site is the site's handle, or empty for the default site.
	Site string
	// Slug is the slug that is taken.
	Slug string
	// ID is the ID of the entry that has the slug, or empty when File is
	// set.
	ID string
	// File, when set, is a file that holds the slug but that the store
	// could not read as an entry (the flat-file driver reports why in its
	// problems), so no entry has the slug. Saving there would replace it.
	File string
}

// Error implements error.
func (e *SlugTakenError) Error() string {
	if e.File != "" {
		where := fmt.Sprintf("collection %q", e.Collection)
		if e.Site != "" {
			where += fmt.Sprintf(" in site %q", e.Site)
		}
		return fmt.Sprintf("skriveri: slug %q in %s is held by %s, a file that could not be read as an entry (skriveri:doctor says why); fix or remove that file, or choose another slug", e.Slug, where, e.File)
	}
	if e.Site != "" {
		return fmt.Sprintf("skriveri: slug %q is already used in collection %q in site %q by entry %s; choose another slug", e.Slug, e.Collection, e.Site, e.ID)
	}
	return fmt.Sprintf("skriveri: slug %q is already used in collection %q by entry %s; choose another slug", e.Slug, e.Collection, e.ID)
}

// SlugKey returns the key a *NotFoundError gives an entry looked up by
// slug: "collection/slug", or "collection/site/slug" in a site other than
// the default.
func SlugKey(collection, site, slug string) string {
	if site == "" {
		return collection + "/" + slug
	}
	return collection + "/" + site + "/" + slug
}

// Is reports whether target is [ErrSlugTaken].
func (e *SlugTakenError) Is(target error) bool { return target == ErrSlugTaken }

// NavigationRepository stores ordered menu definitions in configuration files.
// All returns copies sorted by handle, then site. Find and Delete distinguish
// an empty default site from a named site and return ErrNotFound when absent.
type NavigationRepository interface {
	All(context.Context) ([]*content.Navigation, error)
	Find(ctx context.Context, handle, site string) (*content.Navigation, error)
	Save(context.Context, *content.Navigation) error
	Delete(ctx context.Context, handle, site string) error
}

// PageTreeRepository stores page trees in configuration files. All returns
// copies sorted by collection, then site. Find and Delete match the exact
// site (empty for the default) and return ErrNotFound when absent.
type PageTreeRepository interface {
	All(context.Context) ([]*content.PageTree, error)
	Find(ctx context.Context, collection, site string) (*content.PageTree, error)
	Save(context.Context, *content.PageTree) error
	Delete(ctx context.Context, collection, site string) error
}
