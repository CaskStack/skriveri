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

## Upgrade from v0.12.0

**Breaking change for feeds with nested fields.** As of v0.13.0, `ContentRoutes` accepts explicit leaf definition paths. Previously, naming a compound field selected every declared built-in descendant, including those added later. Naming a parent alone now publishes none of its children. Top-level scalar selections, slug and date still work. There is no wildcard or temporary compatibility mode.

Before changing blueprints, test v0.13.0 in a copy of your application. Use the same content definitions as the deployed site. Capture representative v0.12 list and detail responses for each feed and site. Then follow these steps.

1. Run this fragment in a local application test with a registered `cms`, application context `ctx` allowed to view the collection and Go test handle `t`. Substitute your existing and proposed field lists. For an inventory alone, pass `nil` as the proposed list and inspect `Before`.

   ```go
   previous := []string{"title", "seo", "blocks"}
   proposed := []string{"title", "seo.title", "cast.name", "blocks.text.body"}
   report, err := cms.ContentExposure(ctx, "pages", previous, proposed)
   if err != nil {
       t.Fatal(err)
   }
   t.Logf("Before %q, after %q", report.Before, report.After)
   t.Logf("Added %q, removed %q", report.Added, report.Removed)
   if len(report.Unmatched) > 0 {
       t.Fatalf("Review these paths %q", report.Unmatched)
   }
   ```

2. Review `Added` for new exposure and `Removed` for fields clients still need. For example, if `seo` has `title` and `notes`, this proposal omits `seo.notes`. The sorted lists describe eligible leaves in today's resolved blueprint, independent of populated values. They cannot reconstruct a deleted field. Save the report before editing definitions. Remove unmatched names, as a future matching definition could activate them.
3. Copy the approved paths into source control. To retain all previous leaves, review and copy the literal paths from `Before`. **Never generate the live selection from the inventory at startup.** That would approve future blueprint changes automatically.
4. Register the approved selection. This example assumes a group called `seo`, a grid called `cast` and a replicator called `blocks` with a set called `text`.

   ```go
   cms.ContentRoutes(route, map[string][]string{
       "pages": {"title", "seo.title", "cast.name", "blocks.text.body"},
   })
   ```

   The grid path selects a field across rows. Omit numerical indexes. Include the set handle after a replicator. For example, `blocks.text.body` does not approve `blocks.quote.body`. All other leaves stay out of the response unless explicitly listed.

5. Compare list and detail responses against your saved examples, including entries with empty or hidden blocks. Add a private field to a group, grid or block in the test copy and confirm the responses stay unchanged. Restart or redeploy with reviewed paths. No database migration is needed for field selection.

To roll back, withdraw the feed first or temporarily restrict it to top-level scalar fields. Restore the earlier release with matching definitions and review the old output before reopening access. A v0.12 application ignores dotted selectors and resumes automatic expansion of any selected compound handles.

## Publish a blog feed

Use a local copy of the [starter](getting-started.md) with Go 1.27.1 or later, Git and curl. These steps require access to the application's Go code. To start from a fresh checkout, run these commands in an empty directory.

```bash
git clone --depth 1 --branch v0.13.0 https://github.com/CaskStack/skriveri.git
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
- Choose explicit leaf definition paths. An empty field list still publishes the entries' slugs and dates. Missing or malformed values, removed definitions and custom field types are omitted.
- Only selected descendants appear in a group, grid or replicator. Hidden, removed and unselected block types are skipped. Empty projected groups, rows, blocks and lists of rows or blocks are omitted. A visible block with selected content retains its `type` and omits `enabled`.
- Date fields use YYYY-MM-DD or a UTC RFC 3339 timestamp. Markdown remains source text. Render it safely in your client. References return stored identifiers, paths or handles without fetching the referenced content. Include a reference only if sharing those values is appropriate.
