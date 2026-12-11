# Roadmap and execution plan

This file is a working plan, not documentation. Part A orders the features worth taking from Statamic. The feature being built gets a Part B, its execution contract, when its turn comes, because it depends on what the one before it built. A feature's lasting decisions move into `docs/architecture.md` and the other docs when it is done, and its Part B is then removed from this file.

## How the work is run

A lead writes the plan, briefs workers, reviews and merges their branches, and runs the verification. Workers are chosen by what the task needs:

| Tier | Used for |
|---|---|
| **opus** | Work where a wrong design is expensive to undo: the content value model, the storage drivers and query planner, independent reviews. |
| **sonnet** | Well-specified implementation against a written contract: the panel's Go side, React pages, the site view model, service-layer changes, documentation that must be checked against code. |
| **haiku** | Mechanical work with an exact brief: lists and enumerations, console output, example content, stylesheets. |

Rules that held for forms and hold here: every worker starts from a named commit in its own worktree; the Go side of the panel is written first and documented in `docs/control-panel-contract.md`, and React is built from that contract; both storage drivers pass the shared contract tests; nothing ships with one driver only; every phase ends with `gofmt`, `go vet`, and `go test -race`, and the last phase runs the suite on SQLite, PostgreSQL, MySQL, and MariaDB and drives the result in a browser.

---

## Part A: the roadmap

In order, except that live preview (4) is being built straight after structured content, ahead of 2 and 3: pages built from blocks are hard to write blind. "Size" is relative to forms (= L).

| # | Feature | What it is | Size | Needs | Lead tier |
|---|---|---|---|---|---|
| 1 | **Structured content fields** (done) | `group`, `grid`, and `replicator` field types: nested and repeatable field values, so editors compose pages from blocks. | L | nothing | opus core, sonnet surfaces |
| 2 | **Navigation and page trees** | Editor-managed menus (a nav is a tree of links to entries or URLs), and an ordered parent/child structure for a collection, with nested URLs. | M | 1 (a nav item's extra fields are a group) | opus storage, sonnet surfaces |
| 3 | **Asset metadata and image transforms** | Alt text and captions per asset, rename and move, and resized images on demand with a cache. Already listed in "What's next". | M | nothing | sonnet |
| 4 | **Live preview** (in progress, see Part B) | The public page for an entry rendered from unsaved values, beside the editor. | M | 1 (so blocks preview) | sonnet |
| 5 | **Blueprint editor and fieldsets** | Edit blueprints, collections, and global sets in the panel; reusable field groups imported into blueprints. Reuses the form builder. | L | 1 | sonnet, opus review |
| 6 | **Working copies and scheduled publishing** | Draft changes to a published entry; publish at a time. Already listed in "What's next". | M | nothing | opus storage, sonnet surfaces |
| 7 | **Full-text search** | Database full-text indexes behind the same `Search` field, covering nested text. Already listed. | M | 1 | opus |
| 8 | **Git integration** | Commit panel and agent changes to the content directory, with the editor as author; flat-file driver only. | S | nothing | sonnet |
| 9 | **Static caching** | Serve rendered pages from a cache, invalidated on save. | M | 2 (to know what a save touches) | sonnet |
| 10 | **Content API** | A read-only JSON API for headless use, over the same service layer and authorisation. | S | nothing | sonnet |
| 11 | **Redirects and SEO fields** | A redirects list editors manage; a standard SEO group for blueprints. | S | 1 | sonnet, haiku |

Left out on purpose: roles, permissions, and several sites (Skriveri Pro's); a WYSIWYG rich-text editor (Markdown with a replicator covers the need; see "Structured content" in `docs/architecture.md`); Statamic's templating language, addon marketplace, and widget system.

---

## Part B: live preview

### B1. What is being built

While editing an entry in the control panel, an editor opens a preview beside the form. It shows the entry's real public page, rendered by the application's own route, handler, and views, with the values in the form instead of the saved ones. It follows the form as the editor types. It works for an entry that has never been saved, for a draft, and for a scheduled entry.

Version 1 covers entries in collections that have a `route`. Global sets and terms come later; the stored preview has a `kind` so they can be added without a new mechanism.

### B2. Decisions

1. **The real page, not a second renderer.** The panel sends the form's values to the server, which keeps them briefly under a token. The preview is an iframe on the entry's own public URL with `?skriveri_preview=<token>`. The site layer sees the token and shows the kept values in place of the stored entry. Whatever the application's views do, the preview does.
2. **Where the values are kept.** In the framework's cache (`go.laravel.com/cache`), under `skriveri:preview:<token>`, for 30 minutes from the last update. Nothing is written to the content store, so a preview never creates a revision, never reaches Git, and never shows to visitors. Kept as the submitted plain values and normalised on every read, so no type is lost in the cache. No state on the `*CMS` value or in a package variable.
3. **The token is not a password.** A token is 32 random bytes. A preview request is honoured only when the token exists **and** the request passes the control panel's gate **and** the actor may do to that entry what the preview's owner could (the same `Ability` as saving it). Anyone else gets the page as visitors see it, as if the parameter were absent: no error that reveals a preview exists. Shareable links for people without panel access are not in version 1.
4. **The overlay.** With a valid preview in the request, every public read that goes through the site layer with the request's context sees the previewed entry: `Show`/`ShowPage` find it by its slug whatever its status or date; `Published`, `PublishedBySlug`, `Index`, the view functions, related entries, and term pages show its previewed values wherever the stored entry would have appeared (replaced in place; lists are not re-sorted or re-filtered). An entry that has never been saved appears only on its own page. Nothing else changes: other drafts stay hidden.
5. **A preview never blocks.** Values are normalised with the blueprint. A value its field refuses is left out of the preview and reported back to the panel by path, in the same shape as save errors; `required` is not enforced. The slug is derived as saving would derive it; with no slug and no title the preview is refused with an error that says so.
6. **Preview responses are marked.** `Cache-Control: no-store`, `X-Robots-Tag: noindex, nofollow`, `X-Skriveri-Preview: 1`, and framing allowed from the same origin only (`Content-Security-Policy: frame-ancestors 'self'` added; an application's own `X-Frame-Options` or policy is never removed, and one that forbids framing is kept as it is). No markup is injected into the page. Later page caching must skip requests carrying the parameter.
7. **One service layer.** `StartPreview`, `UpdatePreview`, `EndPreview` on `*CMS`; the panel, an MCP tool (`preview_entry`: an agent proposes values and hands a person the link to look before anything is saved), and a console command call them.
8. **The core stays neutral.** Authorisation is the existing `Ability` check; the URL comes from `EntryURL`, which extensions already shape. No new hook unless phase 1 finds one is needed, and then a general one, documented and tested with a fake extension.

### B3. The control panel

- A **Preview** button in the entry editor's header (new and existing entries), shown when the collection has a route. The edit page's props say so: `preview: {available, reason}`.
- Wide screens: the page splits, form on the left, preview on the right, with a draggable divider. Narrow screens: the preview covers the page, with a button back to the form.
- A toolbar on the preview: width (phone, tablet, full), reload, open in a new tab, close.
- The form's values are sent 400 ms after the last change. The iframe then reloads and keeps its scroll position. Values the preview left out show as a quiet note with the field paths, never as save errors.
- Whether the preview is open, its width, and the divider's position are remembered in the browser.
- Routes, all under the panel's gate and its content limits: `POST {cp}/preview` (start; body: collection, entry id or none, values, slug, status, date), `PUT {cp}/preview/{token}`, `DELETE {cp}/preview/{token}`. Each answers `{token, url, expires_at, problems}`. Documented in `docs/control-panel-contract.md` before React is written.

### B4. Limits to document

Entries only. One process with the in-memory cache store, or any number with a shared store. Lists show previewed values but keep their stored order and membership. A page that the application caches itself may show stale content. A site whose public pages are served from another origin than the panel cannot be framed.

### B5. Phases

| # | Phase | Tier | Depends on |
|---|---|---|---|
| 1 | Service layer and site overlay: `preview.go`, `preview_site.go`, the response marking, tests on both drivers; reports the API | opus | - |
| 2a | Panel routes, edit-page props, contract documentation | sonnet | 1 |
| 2b | MCP tool and console command | haiku | 1 |
| 3 | React: split view, toolbar, debounced updates, scroll keeping; rebuild `dist/` | sonnet | 2a |
| 4a | Example app: a feature test that previews the About page's blocks | haiku | 1 |
| 4b | Docs: architecture, rendering, agents, README, AGENTS.md layout | sonnet | 2a, 2b |
| 5 | Independent review (exposure of unpublished content first), then fixes | opus, sonnet | all |
| 6 | Lead: full verify on four databases, browser pass, remove this part | lead | all |
