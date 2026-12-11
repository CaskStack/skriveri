package skriveri

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"time"

	"go.laravel.com/cache"
)

// What bounds live previews. A preview holds an editor's unsaved values in
// the application's cache, which is no place to keep an unbounded amount of
// them: every preview is capped in size, and every owner in number.

// MaxPreviewsPerOwner is how many live previews one owner may have at once.
// Starting one more ends the owner's oldest (the one started or updated
// longest ago), so the editor's other tabs lose their preview first and
// start a new one when they next update.
//
// The owner is the actor's ID ([Actor.ID]). A caller without an actor, or
// whose actor has no ID (an open control panel with no sign-in, or a
// [Config.User] that gives no ID), shares one owner with every other such
// caller, so they are bounded together by this number as well.
//
// Eight suits one editor working in several tabs and an agent beside them,
// without letting a runaway script, or a person who never closes a tab,
// keep more than 8 times [MaxPreviewBytes] in the cache.
const MaxPreviewsPerOwner = 8

// MaxPreviewBytes is the most a preview may hold: the size of its values
// as JSON. It is far below the control panel's request limit, since a
// preview is kept in the cache once for every start or update and read
// again by every request that shows it. A preview over it is refused with a
// *PreviewTooLargeError. A page's text, fields, and blocks are far smaller;
// what reaches this is content pasted in whole, such as images as data URLs.
const MaxPreviewBytes = 1 << 20

// CodePreviewTooLarge is the code of a [PreviewTooLargeError].
const CodePreviewTooLarge = "preview_too_large"

// CodePreviewCacheNotShared is the code of a [PreviewUnavailableError] for a
// preview started by a process that is not the web server (a console
// command, or the stdio MCP server) while the application's cache store
// keeps its values in each process's own memory, so the web server could
// never show it.
const CodePreviewCacheNotShared = "preview_cache_not_shared"

// previewOwnerKey is the prefix of an owner's index of tokens in the cache.
const previewOwnerKey = "skriveri:preview-owner:"

// previewIndexLockWait is how long a start, update, or end waits to change
// an owner's index while another does.
const previewIndexLockWait = 5 * time.Second

// PreviewTooLargeError is returned when a preview holds more than
// [MaxPreviewBytes]. Its message says the size and the limit.
type PreviewTooLargeError struct {
	// Collection is the entry's collection, and Entry the entry's ID, or
	// its slug when it has never been saved.
	Collection, Entry string
	// Size is the size of the values as JSON, in bytes, and Limit the most
	// a preview may hold ([MaxPreviewBytes]).
	Size, Limit int
}

// Error implements error.
func (e *PreviewTooLargeError) Error() string {
	return fmt.Sprintf("skriveri: the values to preview of %s in collection %q are %s, over the %s a preview may hold: preview less content (for instance without images pasted into a text as data URLs), or save the entry",
		describeEntry(e.Entry), e.Collection, formatBytes(int64(e.Size)), formatBytes(int64(e.Limit)))
}

// Code returns [CodePreviewTooLarge].
func (e *PreviewTooLargeError) Code() string { return CodePreviewTooLarge }

// EditorReason says it for the people using the control panel.
func (e *PreviewTooLargeError) EditorReason() string {
	return fmt.Sprintf("This entry is too large to preview: its values are %s and a preview may hold %s. Content pasted in whole, such as images inside a text, is the usual cause; save the entry to see it.",
		formatBytes(int64(e.Size)), formatBytes(int64(e.Limit)))
}

// previewIndexEntry is one live preview in an owner's index.
type previewIndexEntry struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// previewOwnerIndexKey returns the cache key of owner's index. An owner
// without an ID shares the index of the empty owner.
func previewOwnerIndexKey(owner string) string {
	sum := sha256.Sum256([]byte(owner))

	return previewOwnerKey + hex.EncodeToString(sum[:16])
}

// storePreview keeps sp under token and lists it in its owner's index,
// ending the owner's oldest previews while there are more than
// [MaxPreviewsPerOwner]. The index drops every entry that has expired each
// time it changes, and expires itself [PreviewLifetime] after its last
// change, so it never holds more than the live previews.
func (c *CMS) storePreview(ctx context.Context, token string, sp *storedPreview) error {
	return c.changePreviewIndex(ctx, sp.Owner, func(ctx context.Context, live []previewIndexEntry) ([]previewIndexEntry, []string, error) {
		if err := cache.Put(ctx, previewCacheKey+token, sp, PreviewLifetime); err != nil {
			return nil, nil, err
		}
		live = append(slices.DeleteFunc(live, func(e previewIndexEntry) bool { return e.Token == token }),
			previewIndexEntry{Token: token, ExpiresAt: sp.ExpiresAt})
		var ended []string
		for len(live) > MaxPreviewsPerOwner {
			ended = append(ended, live[0].Token)
			live = live[1:]
		}

		return live, ended, nil
	})
}

// forgetPreview ends the preview under token, and takes it out of its
// owner's index.
func (c *CMS) forgetPreview(ctx context.Context, token string, sp *storedPreview) error {
	return c.changePreviewIndex(ctx, sp.Owner, func(ctx context.Context, live []previewIndexEntry) ([]previewIndexEntry, []string, error) {
		live = slices.DeleteFunc(live, func(e previewIndexEntry) bool { return e.Token == token })

		return live, []string{token}, nil
	})
}

// changePreviewIndex reads owner's index without its expired entries, lets
// change return the index to keep and the tokens of the previews to end,
// and writes both, while holding a lock on the index.
func (c *CMS) changePreviewIndex(ctx context.Context, owner string, change func(ctx context.Context, live []previewIndexEntry) (keep []previewIndexEntry, end []string, err error)) error {
	key := previewOwnerIndexKey(owner)

	return withCache(func() error {
		lock := cache.Lock(key+":lock", 2*previewIndexLockWait)

		return lock.BlockRun(ctx, previewIndexLockWait, func(ctx context.Context) error {
			stored, _, err := cache.Get[[]previewIndexEntry](ctx, key)
			if err != nil {
				return fmt.Errorf("skriveri: reading the previews of an owner from the cache: %w", err)
			}
			now := clockNow(ctx)
			live := slices.DeleteFunc(stored, func(e previewIndexEntry) bool { return !e.ExpiresAt.After(now) })
			keep, end, err := change(ctx, live)
			if err != nil {
				return err
			}
			if len(keep) == 0 {
				err = cache.Forget(ctx, key)
			} else {
				err = cache.Put(ctx, key, keep, PreviewLifetime)
			}
			if err != nil {
				return err
			}
			for _, token := range end {
				if err := cache.Forget(ctx, previewCacheKey+token); err != nil {
					return err
				}
			}

			return nil
		})
	})
}

// previewOutsideWebKey is the context key that marks a call made by a
// process that is not the web server.
type previewOutsideWebKey struct{}

// outsideWeb returns ctx marked as a call made by a process that does not
// serve the site (a console command, or the stdio MCP server), so that a
// preview it starts is refused unless the web server can read it.
func outsideWeb(ctx context.Context) context.Context {
	return context.WithValue(ctx, previewOutsideWebKey{}, true)
}

// checkPreviewReachable returns the error for a preview started in a call
// that [outsideWeb] marked when the web server could not read it: the
// cache store keeps its values in this process's memory, or nowhere. It
// returns nil for any other call. A store it cannot see inside (the
// failover store, or one a package added) counts as shared.
func (c *CMS) checkPreviewReachable(ctx context.Context, collection, entry string) error {
	if ctx.Value(previewOutsideWebKey{}) == nil {
		return nil
	}
	var kind string
	err := withCache(func() error {
		switch cache.From(ctx).Store().(type) {
		case *cache.MemoryStore:
			kind = "memory"
		case cache.DiscardStore:
			kind = "discard"
		}

		return nil
	})
	if err != nil || kind == "" {
		return err
	}
	e := &PreviewUnavailableError{Kind: CodePreviewCacheNotShared, Collection: collection, Entry: entry}
	switch kind {
	case "memory":
		e.Message = "skriveri: this process keeps its cache in its own memory (CACHE_STORE is unset or \"memory\"), so the web server could never see a preview started here, and its link would show the ordinary page: set CACHE_STORE to a store the web server shares, such as CACHE_STORE=database (run the migrations) or CACHE_STORE=redis, in the environment of both this process and the web server"
		e.Reason = "Previews started outside the web server need a cache store they share with it. A developer can set CACHE_STORE."
	default:
		e.Message = "skriveri: the cache store is \"discard\" (CACHE_STORE=discard), which keeps nothing, so no preview can be shown: set CACHE_STORE to \"database\", \"redis\", or another store that keeps values"
		e.Reason = "Previews are off because the application keeps nothing in its cache. A developer can set CACHE_STORE."
	}

	return e
}
