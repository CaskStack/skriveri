---
title: Content API
description: Serve selected fields from published entries as JSON and check what a visitor can read.
type: how-to
audience: developer
since: "0.11.0"
---

# Content API

Use the read-only Content API to build a feed, a mobile app or a separate front end. Your application chooses which collections and fields to publish. **The API is off until you register routes.** Both flat files and databases use the same public visibility rules.

## Upgrade from v0.10.0

In an existing application, update the package and run your tests. No migration, reindex or configuration change is required. Existing HTML routes keep working.

```bash
go get github.com/caskstack/skriveri@v0.11.0
go test ./...
```

## Publish a blog feed

Use a local copy of the [starter](getting-started.md) with Go 1.27.1 or later, Git and curl. These steps require access to the application's Go code. To start from a fresh checkout, run these commands in an empty directory.

```bash
git clone --depth 1 --branch v0.11.0 https://github.com/CaskStack/skriveri.git
cd skriveri/starter
go work init . ..
cp .env.example .env
go run . key:generate
go run . migrate
```

1. Open `bootstrap/app.go`. Inside the `Web` callback, insert this fragment just before `cms.Routes(...)`. The starter already defines `cms` and `route`.

   ```go
   cms.ContentRoutes(route, map[string][]string{
       "blog": {"title", "category"},
   })
   ```

2. Run `go run . serve` from the starter directory. In a second terminal, request the first two posts, then a single post by slug.

   ```bash
   curl -i 'http://127.0.0.1:8000/api/v1/entries/blog?page=1&per_page=2'
   curl -i http://127.0.0.1:8000/api/v1/entries/blog/welcome-to-skriveri-starter
   ```

3. Check the second response. You should see HTTP 200 and a JSON object like this one. The starter also stores an excerpt and Markdown body. Neither was selected.

   ```json
   {
     "data": {
       "slug": "welcome-to-skriveri-starter",
       "date": "2026-11-02T00:00:00Z",
       "fields": {
         "title": "Welcome to Skriveri Starter",
         "category": "basics"
       }
     }
   }
   ```

4. Confirm that the About page still loads at `/about` but the following API request returns 404. Only the blog is available through this API.

   ```bash
   curl -i http://127.0.0.1:8000/api/v1/entries/pages/about
   ```

To withdraw the feed, remove the `ContentRoutes` call and restart or redeploy. This leaves the entries and HTML pages intact.

## Read the responses

| Request | JSON response |
| --- | --- |
| `GET /api/v1/entries/{collection}` | `data` is an array. The `meta` object gives `page`, `per_page` and the total number of visible entries as `total`. |
| `GET /api/v1/entries/{collection}/{slug}` | `data` is one entry with a `slug`, an optional RFC 3339 `date` and a `fields` object. |

Lists use the collection's default order. Start at `page=1` and increment the page until `page * per_page` reaches `total`. A page past the last result has an empty array. The default page size is 20. Use whole numbers from 1 to 100 for `per_page` and 1 to 1,000,000 for `page`.

API errors have an `error` object with a `code` and a `message`. A 500 (`server_error`) indicates a server failure. For a 400 (`invalid_query`), remove duplicate or unknown parameters and check the bounds. Single-entry URLs take no parameters. For a 404 (`not_found`), check the collection handle, slug, site and publication date. A missing entry, an unpublished entry and a denied read look the same to the caller.

## Decide what to share

The example is public. Signing in to the control panel is unnecessary. If only selected clients should read your feed, add authentication middleware to the router you pass to `ContentRoutes`. The panel gate protects the panel. [Extension](extensions.md) view permissions and site scope still apply. With multiple sites, use each site's host or path prefix.

- Readers get the published version. Drafts, future entries, working copies and preview changes stay private. The API sends `Cache-Control: no-store` and runs outside [static HTML caching](static-caching.md).
- Choose top-level blueprint handles. An empty field list still publishes the entries' slugs and dates. Missing or malformed values, removed definitions and custom field types are omitted.
- Selecting a group, grid or replicator includes its defined built-in children, **including children you add later**. Review blueprint changes before deployment. Hidden blocks and blocks whose type was removed are skipped. Visible blocks keep their `type` and omit `enabled`.
- Date fields use YYYY-MM-DD or a UTC RFC 3339 timestamp. Markdown remains source text. Render it safely in your client. References return stored identifiers, paths or handles without fetching the referenced content. Include a reference only if sharing those values is appropriate.
