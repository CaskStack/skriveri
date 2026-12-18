---
title: Static caching
description: Cache public HTML for anonymous visits and verify that publishing refreshes the page.
type: how-to
audience: developer
since: "0.10.0"
---

# Static caching

Skriveri can serve the HTML from a previous anonymous visit without repeating content queries or rendering the view. This works with flat files and databases. Caching starts **off**. Use it only when the entire page can be shared by every anonymous visitor at that URL.

## Try the starter

Use Go 1.27.1 or newer, Git and a terminal. The Go workspace selects the package from this tag.

```bash
git clone --depth 1 --branch v0.10.0 https://github.com/CaskStack/skriveri.git
cd skriveri/starter
go work init . ..
cp .env.example .env
echo 'SKRIVERI_STATIC_CACHE_SECONDS=60' >> .env
go run . key:generate
go run . migrate
go run . user:create editor@example.test
go run . serve
```

In another terminal, request the About page twice without sending cookies.

```bash
curl -sS -D - -o /dev/null http://127.0.0.1:8000/about
curl -sS -D - -o /dev/null http://127.0.0.1:8000/about
```

1. Look for `X-Skriveri-Cache: MISS` followed by `X-Skriveri-Cache: HIT`. The first request rendered and stored the page. The second used that HTML.
2. Sign in to the [panel](http://127.0.0.1:8000/cp), open **Pages → About**, turn on **Work on a copy**, change the title and save the copy. Run the curl command again within a minute. The public page still has its original title.
3. Choose **Publish now**. Run both commands again. Expect a fresh render followed by a hit. Use `curl -sS http://127.0.0.1:8000/about` to inspect the new title.
4. Try `/contact` or `/about?skriveri_preview=invalid`. Neither returns a cache header. Browsers usually send cookies after the first request, so use curl without a cookie jar to reproduce a hit.

## Choose which routes can share HTML

`SKRIVERI_STATIC_CACHE_SECONDS` sets the lifetime for HTML routes mounted by `cms.Routes`, including taxonomy pages. The corresponding Go setting is `Config.StaticCacheTTL`, a `time.Duration`. A route option takes precedence. To configure just one route, leave the environment setting off and pass the option to that route.

```go
// In your Web routes, with time and github.com/caskstack/skriveri imported.
route.Get("/news/{slug}", skriveri.Show("news", "news.show",
    skriveri.StaticCache(time.Minute)))
```

The same option works on `Index`, `ShowTerm`, taxonomy lists and `cms.Routes`. Pass `skriveri.StaticCache(0)` to disable it. Routes from the application itself, including the starter's home page, feed and sitemap, remain unchanged. Custom content stores bypass the cache.

The cache runs inside the HTML handler. On a hit the handler skips view helpers, query options, `WithData` and `WithHead`. Separate requests still run middleware and receive their own session cookies. A response header or cookie added by outer middleware after rendering comes too late to prevent storage. For personalized content, leave caching off or bypass it **before** calling the handler.

```go
// Inside web middleware, where next is a web.Next.
return next(r.WithContext(skriveri.WithoutStaticCache(r)))
```

## What can be reused

Only anonymous GET requests for complete, successful HTML views qualify. The cache separates scheme, host including port, site, route, escaped path, normalized `Accept-Language` header (spelling and order of equivalent values do not matter), pagination and lifetime. Only an empty query or a single canonical positive `page` number is eligible. Arbitrary filters, every preview parameter, signed-in requests, cookies, authorization headers, Inertia, conditional requests and range requests bypass it.

Skriveri skips form and submission helpers, forms, session tokens, CSP nonces, errors, redirects and public-file fallbacks. Keep any page with visitor-specific data, custom access checks, signed links, location-based prices or per-request scripts outside the cache. Treat the route option as a promise that the HTML can be shared.

## Freshness and operations

Each CMS instance keeps up to 256 pages and 16 MiB of HTML in memory. Individual pages over 1 MiB bypass caching. Least recently used pages leave first. A restart empties the cache. No static files or additional services are needed.

- Changes to entries, menus, trees, terms, global values, definitions and assets clear the local cache. A page can reference many collections, so the whole cache clears together. Earlier in-flight renders cannot refill it after a save.
- Database writes clear pages after commit. Rollback preserves the previous cache. A successful flat-file reload also clears pages, including a reload triggered by the watcher.
- Working copies stay private. Publication clears the cache. For future-dated entries encountered while rendering, the next visibility change limits the lifetime. A grouped count with an unknown future deadline bypasses caching.
- **Each process has its own cache.** A separate CLI, scheduler, server replica or direct SQL write cannot clear another process's memory. Use a short lifetime or disable caching where immediate cross-process freshness is required. With flat files and watching on (`SKRIVERI_WATCH`, the default), the watcher's reload of an external change clears this process's pages after the debounce; with watching off, nothing clears them until a restart or a clear here.
- Call `cms.ClearStaticCache()` on each running instance after template changes or updates to other data sources. Clearing a CDN or browser cache is separate. For immediate withdrawal of content, clear every serving instance or restart them and verify anonymous requests.

## Upgrade from v0.9.0

Run these commands from the application module.

```bash
go get github.com/caskstack/skriveri@v0.10.0
go mod tidy
go test ./...
```

There is no schema or content migration. Review templates and middleware before opting in. To turn caching off, remove the route options, set `SKRIVERI_STATIC_CACHE_SECONDS=0` and restart the application. To roll back, remove calls to the new APIs and restore the previous module files.
