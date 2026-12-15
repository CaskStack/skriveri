package storage

import (
	"context"

	"github.com/caskstack/skriveri/content"
)

// GlobalSetRepository reads and writes global set definitions, which are
// configuration, as collection definitions are.
type GlobalSetRepository interface {
	// All returns every global set, sorted by handle.
	All(ctx context.Context) ([]*content.GlobalSet, error)
	// Find returns the global set with the given handle, or a
	// *NotFoundError with Kind content.KindGlobalSet.
	Find(ctx context.Context, handle string) (*content.GlobalSet, error)
	// Save creates or replaces a global set definition. An invalid
	// definition returns a *content.ConfigError.
	Save(ctx context.Context, g *content.GlobalSet) error
}

// GlobalRepository reads and writes the values of global sets, which are
// content, as entries are. Save must check [WithExpectedVersion] against
// [GlobalVersion] atomically with the write, returning [ErrVersionConflict]
// on a mismatch, including a concurrent first save.
//
// Methods return copies: changing returned values does not change the
// store until they are passed to Save. All methods are safe for
// concurrent use.
type GlobalRepository interface {
	// Find returns the values of a global set in the default site. A set
	// that is defined but has no stored values yet has empty values: empty
	// Data and a zero UpdatedAt, not an error. A set that is not defined
	// is a *NotFoundError with Kind content.KindGlobalSet. It is
	// FindInSite with an empty site.
	//
	// Values of the fields the set's blueprint defines are normalised by
	// their field types, as an entry's data is; a value its field type
	// refuses, and keys the blueprint does not define, are kept as stored.
	Find(ctx context.Context, handle string) (*content.GlobalValues, error)
	// FindInSite returns the values a global set has in a site (empty for
	// the default site), as Find does: the values stored for that site
	// alone, with no fallback to another site's, which is the service
	// layer's work.
	FindInSite(ctx context.Context, handle, site string) (*content.GlobalValues, error)
	// All returns the stored values of every defined global set that has
	// any, in every site, sorted by handle and then site, the default
	// site (empty) first.
	All(ctx context.Context) ([]*content.GlobalValues, error)
	// Save stores a global set's values in g.Site, replacing what was
	// stored there, and sets UpdatedAt (in UTC, truncated to the second)
	// on g. Saving values that are unchanged writes nothing and keeps
	// UpdatedAt.
	//
	// The set must be defined (else a *NotFoundError). The values' handle
	// and keys are checked with [content.GlobalValues.Check] (a
	// *content.ValidationError); they are not validated against the
	// blueprint: that is the caller's job, via
	// [content.Blueprint.Validate].
	Save(ctx context.Context, g *content.GlobalValues) error
}
