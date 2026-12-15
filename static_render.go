package skriveri

import (
	"context"
	"sync"
	"time"

	"go.laravel.com/web"

	"github.com/caskstack/skriveri/internal/sharedcache"
)

// StaticCache opts a public HTML route into caching its rendered page for
// at most ttl. Use it only for pages that are identical for all anonymous
// visitors at a URL. On a hit, the view, WithData and WithHead do not run.
// A nonpositive ttl disables caching. Inertia handlers ignore this option.
func StaticCache(ttl time.Duration) SiteOption {
	return func(o *siteOptions) { o.staticTTL = ttl }
}

type renderKey struct{}

// renderState belongs to a single cache miss. A view may consult several
// collections and related entries, including ones the route never reads.
type renderState struct {
	wrap     func(*web.Response) *web.Response
	mu       sync.Mutex
	deadline time.Time
	dynamic  bool
}

func renderFrom(ctx context.Context) *renderState {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(renderKey{}).(*renderState)
	return s
}

func publicHTML(o siteOptions, handler web.Handler) web.Handler {
	if o.staticTTL <= 0 {
		return withPreview(handler)
	}
	return withPreview(func(r *web.Request) *web.Response {
		if sharedcache.Bypassed(r) || r.URL.Query().Has(PreviewParameter) {
			return handler(r)
		}
		state := &renderState{}
		r = r.WithContext(context.WithValue(r, renderKey{}, state))
		hit, wrap := From(r).staticLookup(r, o.staticTTL)
		if hit != nil {
			return hit
		}
		state.wrap = wrap
		// Finish the view with the same context so template helpers can
		// tighten the deadline or opt the page out before it is stored.
		return handler.Respond(r)
	})
}

// Only real views may populate the cache. A route can also return an
// abort, error, or file from the application's public directory.
func publicView(r *web.Request, name string, data any) *web.Response {
	res := web.View(name, data)
	if state := renderFrom(r); state != nil && state.wrap != nil {
		return state.wrap(res)
	}
	return res
}

func markStaticDynamic(ctx context.Context) {
	if s := renderFrom(ctx); s != nil {
		s.mu.Lock()
		s.dynamic = true
		s.mu.Unlock()
	}
}

func staticDynamic(ctx context.Context) bool {
	if s := renderFrom(ctx); s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.dynamic
	}
	return false
}

func expireStaticAt(ctx context.Context, date time.Time) {
	if s := renderFrom(ctx); s != nil {
		s.mu.Lock()
		if s.deadline.IsZero() || date.Before(s.deadline) {
			s.deadline = date
		}
		s.mu.Unlock()
	}
}

func staticDeadline(ctx context.Context) time.Time {
	if s := renderFrom(ctx); s != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.deadline
	}
	return time.Time{}
}
