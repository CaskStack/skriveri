package skriveri

import (
	"context"

	"github.com/caskstack/skriveri/storage"
)

// ReindexSearch brings the store's search index up to date with the
// entries of a collection, or of every collection when collection is
// empty, and returns how many entries it changed. Searches are correct
// without it, only slower, for entries indexed before an upgrade or
// before their blueprint changed a group, grid, or replicator field. The
// flat-file driver keeps no index and always reports zero, as does an
// entry repository that does not implement [storage.EntryReindexer]. An
// unknown collection is a *[storage.NotFoundError]. An actor in ctx needs
// to "reindex" the "search" kind (see [Ability]).
func (c *CMS) ReindexSearch(ctx context.Context, collection string) (int, error) {
	if err := c.Authorize(ctx, Ability{Action: "reindex", Kind: AbilitySearch}); err != nil {
		return 0, err
	}
	s, err := c.Store()
	if err != nil {
		return 0, err
	}
	if collection != "" {
		if _, err := s.Collections().Find(ctx, collection); err != nil {
			return 0, err
		}
	}
	re, ok := s.Entries().(storage.EntryReindexer)
	if !ok {
		return 0, nil
	}

	return re.Reindex(ctx, collection)
}
