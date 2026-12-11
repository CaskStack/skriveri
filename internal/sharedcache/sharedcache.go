// Package sharedcache marks the requests whose work no cache shared with
// other requests may read or keep, such as a request that shows a live
// preview of values nobody has published.
//
// The mark rides in the context, set once where such a request starts, so
// every cache that takes the context honours it without its call sites
// having to know why: a cache shared between requests checks [Bypassed]
// before it reads or writes, and works uncached when it is true.
package sharedcache

import "context"

// bypassKey is the context key of the mark.
type bypassKey struct{}

// Bypass returns ctx marked so that no cache shared with other requests
// reads or keeps anything for it.
func Bypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, bypassKey{}, true)
}

// Bypassed reports whether ctx is marked by [Bypass]. A nil ctx is not.
func Bypassed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	on, _ := ctx.Value(bypassKey{}).(bool)

	return on
}
