package skriveri_test

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
)

func TestStaticRouteSettings(t *testing.T) {
	t.Parallel()
	env := laraveltest.Env(map[string]string{"SKRIVERI_STATIC_CACHE_SECONDS": "45"})
	s := publicSite(t, func(route *routing.Router, c *skriveri.CMS) {
		route.Middleware(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
			if r.Header.Get("X-Personalized") != "" {
				r = r.WithContext(skriveri.WithoutStaticCache(r))
			}
			return next(r)
		})).Group(func(group *routing.Router) { c.Routes(group) })
	}, env)
	if s.cms.Config().StaticCacheTTL != 45*time.Second {
		t.Fatal("missing cache lifetime")
	}
	dated(s, t, "page", "Page", "", day, nil)
	const path = "/blog/page"
	for _, lang := range []string{"en", "no"} {
		for _, want := range []string{"MISS", "HIT"} {
			s.NewBrowser().WithHeader("Accept-Language", lang).Get(path).AssertOK().AssertHeader(staticHeader, want)
		}
	}
	for _, key := range []string{"X-Personalized", "Cache-Control", "If-None-Match"} {
		s.NewBrowser().WithHeader(key, "no-store").Get(path).AssertOK().AssertHeaderMissing(staticHeader)
	}
	disabled := publicSite(t, func(route *routing.Router, c *skriveri.CMS) {
		c.Routes(route, skriveri.StaticCache(0))
	}, env)
	dated(disabled, t, "page", "Page", "", day, nil)
	disabled.NewBrowser().Get(path).AssertOK().AssertHeaderMissing(staticHeader)
}
