# Roadmap and execution plan

This file is a working plan, not documentation. Part A orders the features worth taking from Statamic. Part B is the execution contract for the first of them. A feature's lasting decisions move into `docs/architecture.md` and the other docs when it is done, and its part is then removed from this file. Each later feature gets its own Part B when its turn comes, because it depends on what the one before it built.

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

In order. "Size" is relative to forms (= L).

| # | Feature | What it is | Size | Needs | Lead tier |
|---|---|---|---|---|---|
| 1 | **Structured content fields** | `group`, `grid`, and `replicator` field types: nested and repeatable field values, so editors compose pages from blocks. | L | nothing | opus core, sonnet surfaces |
| 2 | **Navigation and page trees** | Editor-managed menus (a nav is a tree of links to entries or URLs), and an ordered parent/child structure for a collection, with nested URLs. | M | 1 (a nav item's extra fields are a group) | opus storage, sonnet surfaces |
| 3 | **Asset metadata and image transforms** | Alt text and captions per asset, rename and move, and resized images on demand with a cache. Already listed in "What's next". | M | nothing | sonnet |
| 4 | **Live preview** | The public page for an entry rendered from unsaved values, beside the editor. | M | 1 (so blocks preview) | sonnet |
| 5 | **Blueprint editor and fieldsets** | Edit blueprints, collections, and global sets in the panel; reusable field groups imported into blueprints. Reuses the form builder. | L | 1 | sonnet, opus review |
| 6 | **Working copies and scheduled publishing** | Draft changes to a published entry; publish at a time. Already listed in "What's next". | M | nothing | opus storage, sonnet surfaces |
| 7 | **Full-text search** | Database full-text indexes behind the same `Search` field, covering nested text. Already listed. | M | 1 | opus |
| 8 | **Git integration** | Commit panel and agent changes to the content directory, with the editor as author; flat-file driver only. | S | nothing | sonnet |
| 9 | **Static caching** | Serve rendered pages from a cache, invalidated on save. | M | 2 (to know what a save touches) | sonnet |
| 10 | **Content API** | A read-only JSON API for headless use, over the same service layer and authorisation. | S | nothing | sonnet |
| 11 | **Redirects and SEO fields** | A redirects list editors manage; a standard SEO group for blueprints. | S | 1 | sonnet, haiku |

Left out on purpose: roles, permissions, and several sites (Skriveri Pro's); a WYSIWYG rich-text editor (see Bard under Part B); Statamic's templating language, addon marketplace, and widget system.

---

## Part B: structured content fields

### B1. What is being built

Three compound field types for blueprints, usable in entries, global sets, and terms:

| Type | Value | Statamic's name | Use |
|---|---|---|---|
| `group` | a map of its fields' values | Group | An address; an SEO block. |
| `grid` | a list of rows; each row has the same fields | Grid | A cast list; opening hours. |
| `replicator` | a list of sets; each set is one of several defined kinds, tagged with `type` | Replicator | A page built from text, image, quote, and call-to-action blocks. |

**Bard is not built.** Skriveri's rich text is Markdown, by decision. A replicator with a `markdown` set between other sets gives "text mixed with blocks" without a second text format or an editor dependency. The plan leaves room for an application to register its own compound type.

### B2. Decisions

1. **Definitions are in the blueprint file, as lists.** `Field` gains `fields:` (group, grid) and `sets:` (replicator). A set is `{handle, display, instructions, fields}`. Lists, not maps, as everywhere else in Skriveri, so order is the file's order.
2. **Values are plain maps and lists.** A group is `map[string]any`; a grid and a replicator are `[]any` of `map[string]any`. These are what both drivers already decode nested data to. Leaf values keep the existing normalised types. The `FieldType` contract's list of value kinds is extended to say so.
3. **A set is `{type: <set handle>, ...its values}`**, `type` first. `enabled: false` hides a set from the site without deleting it; it is omitted when true. `type` and `enabled` are reserved handles inside a set. No stored row ids: files stay clean and diffs are by position.
4. **Compound types get the registry.** A new optional interface in `content` lets a type validate and describe children with the registry (`Normalize` alone cannot reach it). `Blueprint.Validate`, `Check`, and `JSONSchema` use it.
5. **Errors carry a path.** `FieldError.Field` becomes a dotted path: `blocks.2.caption`, `address.city`. The first segment is still the top-level handle, so existing callers keep working. The panel keys errors `data.<path>`; MCP and the console print the path.
6. **One traversal for everything.** `content` gets a walker over a blueprint's fields and a value walker that visits every leaf with its field, definition path (`blocks.image.photo`), and value path (`blocks.2.photo`), and may replace the value. Reference code (terms, assets, forms), options, date formatting, Markdown rendering, and diffs all use it. No surface writes its own recursion.
7. **Canonical form is the same in both drivers.** Reading re-normalises children through the compound type, so a nested date is a `time.Time` from either driver. The flat-file writer orders nested keys by the blueprint (not alphabetically) and writes nested dates and numbers exactly as top-level ones. The contract tests compare a compound value across drivers byte for byte after a round trip.
8. **Compound fields are not queryable.** A query condition or order on a compound field behaves as it does today for a map (the reference evaluator's rules) and the database driver answers it in memory, so drivers agree. There are no dotted-path queries. Search does not look inside compound values (it searches the slug and title by default).
9. **References inside compound values are found by scanning.** Renaming or deleting a term, counting a term's entries, finding an asset's uses, and reporting a missing form must see nested values. Where a blueprint has the reference type inside a compound field, the service layer scans that collection's entries with the walker instead of using a `contains` query. This is exact and slower; an indexed references table is future work and a known limit.
10. **Limits are checked, not assumed.** Nesting depth at most 4. A grid's `min_rows`/`max_rows`, a replicator's `max_sets`, and a hard cap of 500 items in a list. `Blueprint.Check` refuses a definition that breaks them with a typed error naming the field.
11. **An empty compound value is empty.** A group with no non-empty children, and an empty list, count as empty for `required` and are dropped on save, as `""` and `[]` are today.
12. **The site renders blocks through views.** A template author writes one line to render a replicator; each set renders with the application's view `blocks/<set handle>`. Nested Markdown is rendered and cached per value path. Disabled sets are skipped.

### B3. The blueprint file

```yaml
title: Page
fields:
  - handle: title
    type: text
    required: true
  - handle: address
    type: group
    display: Address
    fields:
      - {handle: street, type: text}
      - {handle: city, type: text, required: true}
  - handle: cast
    type: grid
    config: {min_rows: 0, max_rows: 20}
    fields:
      - {handle: actor, type: text, required: true}
      - {handle: character, type: text}
  - handle: blocks
    type: replicator
    config: {max_sets: 50}
    sets:
      - handle: text
        display: Text
        fields:
          - {handle: body, type: markdown, required: true}
      - handle: image
        display: Image
        fields:
          - {handle: photo, type: assets, config: {max_items: 1}}
          - {handle: caption, type: text}
      - handle: signup
        display: Sign-up form
        fields:
          - {handle: form, type: form}
```

An entry's front matter:

```yaml
address:
  street: 123 Main Street
  city: Oslo
cast:
  - actor: Mark Hamill
    character: Luke Skywalker
blocks:
  - type: text
    body: |
      Let's talk about the show.
  - type: image
    photo: [night-manager.jpg]
    caption: The Night Manager
  - type: signup
    enabled: false
    form: newsletter
```

`Blueprint.Check` refuses: `fields` on a type that takes none, or `sets` on anything but a replicator; a group or grid without fields; a replicator without sets, or a set without fields; duplicate or invalid child or set handles; the reserved handles `type` and `enabled` in a set; nesting deeper than 4; an all-digit child or set handle (a digit segment in a path is always a position). A Markdown field named `content` inside a compound is allowed: only the top-level one is the flat-file body.

### B4. Go API (names may be adjusted by the phase 1 worker, who reports them)

`content`:

- `Field.Fields []Field`, `Field.Sets []FieldSet`; `FieldSet{Handle, Display, Instructions, Fields}`. Strict YAML, stable key order, `Clone` deep-copies.
- `CompoundType` (optional interface on a `FieldType`): the child field lists for a field; normalise with the registry; schema with the registry. The three built-ins implement it; an application's type may.
- `WalkFields(fields, fn)` over definitions with definition paths; `WalkValues(types, fields, data, fn)` over leaves with definition path, value path, field, and value, with replacement.
- `Path` helpers: join, split, top-level handle, definition path of a value path.
- `Blueprint.FieldAt(path)`; `Entry.ValueAt(path)`.
- `Validate` returns errors with paths, every failing leaf, in definition order. `JSONSchema` nests: a group is an object, a grid an array of objects, a replicator an array of `oneOf` set schemas each with `type` as a `const`.
- `IsEmpty`, `CloneData`, `PlainData`, `SameData` are correct for compound values.
- `DiffData` reports nested changes: a `FieldChange` for a compound field carries child changes with paths (a group's fields; a list's rows as added, removed, or changed by position, and a changed row's fields when its set type is the same).

Root package: `SiteEntry.Group(handle)`, `.Rows(handle)`, `.Blocks(handle)` and the same on global sets and terms; a block value has `Type`, `Get`, `HTML`, `Asset(s)`, `Related`, `Terms`, `Form`, `Group`, `Rows`, `Blocks`. A view function renders a list of blocks through `blocks/<type>` views.

### B5. What each surface must do

- **Storage (both drivers).** Round-trip compound values identically. Flat files: blueprint key order at every depth, canonical dates and numbers at every depth, a no-op save stays a no-op. Database: encode and decode at every depth; the planner runs conditions and orders on compound fields in memory; the search column is unchanged. `storage/storagetest` gains compound fields in the matrix blueprint and round-trip, clone-isolation, and cross-driver equality tests. `storage.Copy`, export, and import carry them; import's unchanged detection handles nested dates.
- **Service layer.** Term rename, delete, counts, and usage; asset references; form-reference problems; taxonomy problems: all see nested fields through the walker, scanning where needed (decision 9). Global inheritance stays per top-level key.
- **Control panel (Go).** Field JSON includes `fields` and `sets`, with each child's config patched as top-level config is. Entry data formats nested dates as top-level ones. Options for nested relationship, terms, and form fields are keyed by definition path, with the selected items of every row merged. Errors are keyed `data.<value path>`, and every message is kept, not only the first. Messages for people resolve the field by path. Documented in `docs/control-panel-contract.md`.
- **Control panel (React).** `GroupField`, `GridField` (a table; stacked when a row has many fields or on a narrow screen), `ReplicatorField` (add a set from a menu, collapse to a one-line preview, duplicate, enable or disable, remove, reorder by buttons and by drag). Child fields render through the registry with unique ids from the value path, options by definition path, and their own errors. Reordering works from the keyboard and is announced. The History panel shows nested changes.
- **Public site.** The view model methods and the block renderer of B4; Inertia props carry nested data and nested Markdown HTML by value path. A set with no view: an error naming the view to create in `local`, nothing rendered and a logged warning elsewhere.
- **Agents and console.** The JSON Schema describes compound values exactly, so an agent can write a page of blocks. Validation errors carry the path. `update_entry` replaces a compound value whole (documented). `skriveri:entry` prints compound values as indented YAML.
- **Example app.** The pages blueprint gets a `blocks` replicator (text, image, quote, sign-up form) and a `cast`-style grid; views for each block; one page that uses them. The starter is not touched (it requires a published version).

### B6. Known limits to document

No queries into compound values and no search inside them; reference scans are linear in a collection's entries where a blueprint nests references; depth 4 and 500 items; no stored row ids, so a diff is by position; `update_entry` cannot patch one row; no rich-text editor.

### B7. Phases

Each worker starts from the commit named in its brief, commits in its worktree, and does not push. The lead merges.

| Phase | Tier | Work | Depends on |
|---|---|---|---|
| 1 | **opus** | `content`: definitions, the three types, the compound interface, the walkers and paths, `Validate`/`Check`/`JSONSchema`, `IsEmpty`/`CloneData`/`PlainData`, nested diff. Tests for all of it. No other package changes beyond what compiling needs. | none |
| 2 | **opus** | `storage`: both drivers, the planner, the contract and matrix tests, `Copy`. Run on SQLite, PostgreSQL, MySQL, MariaDB. | 1 |
| 3a | **sonnet** | Service layer: reference walkers and scans, problems, transfer's unchanged detection. | 1 |
| 3b | **sonnet** | Panel Go: field and data JSON, options by definition path, error keys and messages, revisions presentation; the contract document. | 1 |
| 3c | **sonnet** | Public site: view model, block renderer, Inertia props; `docs/rendering.md`. | 1 |
| 3d | **haiku** | Console output of compound values; MCP and console error output with paths; tool descriptions. | 1 |
| 4 | **sonnet** | React: the three fields, History's nested changes; build and commit `dist/`. Browser-checked against the example app. | 3b |
| 5a | **haiku** | Example app: blueprint, block views, a page, styles. | 3c, 4 |
| 5b | **sonnet** | Docs: `architecture.md` (decisions, content model, storage, limits, built, next), README, `agents.md`, `extensions.md` (an application's own compound type), `AGENTS.md`. | 2–4 |
| 6 | **opus** | Independent review, read-only: driver divergence, data loss on round trip, reference integrity, panel authorisation, hostile nested input (depth, size). The lead triages; a sonnet worker fixes. | 5 |
| 7 | lead | Full verify on four databases, browser pass through the example app, remove Part B from this file. | 6 |

2, 3a, 3b, 3c, and 3d run in parallel after phase 1 merges.
