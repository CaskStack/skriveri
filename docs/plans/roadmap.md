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

In order, except that live preview (4) was built straight after structured content, ahead of 2 and 3, because pages built from blocks are hard to write blind. "Size" is relative to forms (= L).

| # | Feature | What it is | Size | Needs | Lead tier |
|---|---|---|---|---|---|
| 1 | **Structured content fields** (done) | `group`, `grid`, and `replicator` field types: nested and repeatable field values, so editors compose pages from blocks. | L | nothing | opus core, sonnet surfaces |
| 2 | **Navigation and page trees** | Editor-managed menus (a nav is a tree of links to entries or URLs), and an ordered parent/child structure for a collection, with nested URLs. | M | 1 (a nav item's extra fields are a group) | opus storage, sonnet surfaces |
| 3 | **Asset metadata and image transforms** | Alt text and captions per asset, rename and move, and resized images on demand with a cache. Already listed in "What's next". | M | nothing | sonnet |
| 4 | **Live preview** (done) | The public page for an entry rendered from unsaved values, beside the editor. | M | 1 (so blocks preview) | sonnet |
| 5 | **Blueprint editor and fieldsets** | Edit blueprints, collections, and global sets in the panel; reusable field groups imported into blueprints. Reuses the form builder. | L | 1 | sonnet, opus review |
| 6 | **Working copies and scheduled publishing** | Draft changes to a published entry; publish at a time. Already listed in "What's next". | M | nothing | opus storage, sonnet surfaces |
| 7 | **Full-text search** | Database full-text indexes behind the same `Search` field, covering nested text. Already listed. | M | 1 | opus |
| 8 | **Git integration** | Commit panel and agent changes to the content directory, with the editor as author; flat-file driver only. | S | nothing | sonnet |
| 9 | **Static caching** | Serve rendered pages from a cache, invalidated on save. | M | 2 (to know what a save touches) | sonnet |
| 10 | **Content API** | A read-only JSON API for headless use, over the same service layer and authorisation. | S | nothing | sonnet |
| 11 | **Redirects and SEO fields** | A redirects list editors manage; a standard SEO group for blueprints. | S | 1 | sonnet, haiku |

Left out on purpose: roles, permissions, and several sites (Skriveri Pro's); a WYSIWYG rich-text editor (Markdown with a replicator covers the need; see "Structured content" in `docs/architecture.md`); Statamic's templating language, addon marketplace, and widget system.

---
