package storage

import (
	"context"

	"github.com/caskstack/skriveri/content"
)

// TaxonomyRepository reads and writes taxonomy definitions, which are
// configuration, like collections.
type TaxonomyRepository interface {
	// All returns every taxonomy, sorted by handle.
	All(ctx context.Context) ([]*content.Taxonomy, error)
	// Find returns the taxonomy with the given handle, or a
	// *NotFoundError.
	Find(ctx context.Context, handle string) (*content.Taxonomy, error)
	// Save creates or replaces a taxonomy definition. An invalid
	// definition returns a *content.ConfigError.
	Save(ctx context.Context, t *content.Taxonomy) error
	// Delete removes a taxonomy definition. It returns a *NotFoundError
	// when there is none, and an error wrapping [ErrTaxonomyNotEmpty]
	// while the taxonomy still has stored terms. Entries that use its
	// terms keep them.
	Delete(ctx context.Context, handle string) error
}

// TermRepository reads and writes the stored data of terms: a term's
// title and the values of its taxonomy's blueprint. A term that entries
// use needs no stored data, so the repository knows only some of a
// taxonomy's terms; the entry repository's CountItems counts the terms
// entries use.
//
// Methods return copies. All methods are safe for concurrent use.
type TermRepository interface {
	// Find returns the stored term with a slug in a taxonomy, or a
	// *NotFoundError (Kind "term", Key "taxonomy/slug").
	Find(ctx context.Context, taxonomy, slug string) (*content.Term, error)
	// All returns a taxonomy's stored terms, sorted by slug. An unknown
	// taxonomy returns a *NotFoundError.
	All(ctx context.Context, taxonomy string) ([]*content.Term, error)
	// Save creates or updates a term's data, identified by its taxonomy
	// and slug. It sets CreatedAt on create (keeping a non-zero CreatedAt
	// the caller set) and UpdatedAt on every change, both in UTC
	// truncated to the second; saving a term whose title and data are
	// unchanged writes nothing and keeps UpdatedAt. It writes the
	// timestamps back to t.
	//
	// The taxonomy must exist (else a *NotFoundError). The term's
	// attributes are checked with [content.Term.Check] (a
	// *content.ValidationError); its data is not validated against the
	// blueprint: that is the caller's job.
	Save(ctx context.Context, t *content.Term) error
	// Delete removes a term's stored data, or returns a *NotFoundError.
	// Entries that use the term keep it.
	Delete(ctx context.Context, taxonomy, slug string) error
}
