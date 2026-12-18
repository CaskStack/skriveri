# Control panel contract

The control panel's Go handlers and its React pages meet at this contract: the routes, the Inertia page each renders, and the props it receives. Change both sides together.

All paths are relative to the panel's path (`/cp` by default), which every page receives as the shared prop `skriveri.path`. Build links from it; never hard-code `/cp`.

## Shared props (every page)

```ts
skriveri: { version: string; path: string }
user?: { id: string; name?: string; email?: string }  // absent for a guest in local development; name and email only from Config.User
can?: Abilities                             // only when an extension authorizes calls (an Authorizer); absent means the user may do everything
nav: { collections: { handle: string; title: string }[]; globals: { handle: string; title: string }[]; assets: { url: string } }  // assets.url: the Assets page's path, such as "/cp/assets"; globals: see Globals
nav.taxonomies: { handle: string; title: string }[]  // the taxonomies whose terms the user may view; see Taxonomies
nav.navigation: boolean // can create or view a menu in this site
nav.structure: boolean // can manage blueprints, fieldsets, collections and global sets
nav.forms: { handle: string; title: string }[]  // the forms whose submissions the user may view; see Forms
errors: Record<string, string>              // Inertia validation errors
```

```ts
type Abilities = {
  collections: Record<string, { view: boolean; create: boolean; edit: boolean; delete: boolean; publish: boolean }>  // only collections the user may view
  assets: { view: boolean; upload: boolean; delete: boolean; folders: boolean }  // folders: create and delete folders, upload into a new one
  problems: boolean                         // the dashboard's problems
  taxonomies: Record<string, { view: boolean; edit: boolean; delete: boolean }>  // only taxonomies the user may view; edit and delete imply view
  globals: Record<string, { view: boolean; edit: boolean }>  // only global sets the user may view
  forms: { create: boolean; forms: Record<string, { view: boolean; edit: boolean; delete: boolean; configure: boolean }> }  // forms: only those whose submissions the user may view; see Forms
}
```

`nav.collections` and the dashboard's `collections` list only the collections the user may view. Pages hide what `can` doesn't allow: an entry needs `edit` (or `create`, when new) to be changed, and `publish` as well when it is published or is being published; without `publish`, the status can't be changed. The server enforces the same rules (see [Extensions](extensions.md#abilities)), so hiding is a courtesy, not the check.

## Forbidden

A request an extension's `Authorizer` refuses answers `403`. A page visit, or an Inertia request (a save, a delete), renders the page `Forbidden` with the shared props and:

```ts
{ status: 403; code: 'forbidden'; message: string; permission: string }  // permission: what is missing, in the extension's words, such as "publish blog entries"
```

A JSON request (`Accept: application/json` without `X-Inertia`) gets `{ message: string; code: 'forbidden'; permission: string }`. An entry in a collection the user can't view, reached under a collection they can, is `404`.

Flash messages are not props. Handlers flash them with `inertia.Flash(r, "success", …)` or `inertia.Flash(r, "error", …)`, and pages read them from the Inertia page's `flash` field.

## Shapes

```ts
type Collection = { handle: string; title: string; dated: boolean; route: string | null; blueprint: string; revisions: boolean }

type Field = {
  handle: string
  type: 'text' | 'textarea' | 'markdown' | 'email' | 'toggle' | 'select' | 'date' | 'integer' | 'slug' | 'entries' | 'assets' | 'terms' | 'form'
      | 'group' | 'grid' | 'replicator'     // see "Structured fields"
  display: string                           // the label; the handle made readable when the blueprint gives none
  instructions: string
  required: boolean
  config: Record<string, unknown>           // see "Field config" below
  shape?: 'group' | 'grid' | 'replicator'  // compound fields only (see "Structured fields"): how the value is laid out
  fields?: Field[]                          // group and grid shapes only: the child fields, in order
  sets?: FieldSet[]                         // replicator shape only: the kinds of set it may hold, in order
}
type FieldSet = { handle: string; display: string; instructions: string; fields: Field[] }  // display: the handle made readable when the blueprint gives none
type Blueprint = { handle: string; title: string; fields: Field[] }

type EntrySummary = { id: string; slug: string; title: string; status: 'draft' | 'published'; scheduled: boolean; date: string | null; updated_at: string }
type Entry = { id: string; slug: string; status: 'draft' | 'published'; scheduled: boolean; date: string | null; data: Record<string, unknown> }

type Problem = { path: string; message: string; kind: 'unreadable' | 'invalid' | 'missing' | 'warning' }
```

Dates are RFC 3339 strings in UTC. An entry date at midnight UTC is a calendar date without a time of day: the panel shows and edits it as that date in every time zone (a date input, sent back as `YYYY-MM-DDT00:00:00Z`). A date with a time of day is edited in the browser's local time and sent back with its offset. A new entry in a dated collection starts at today's date, date-only: the browser's local date, or the UTC date when that is earlier, so that a new published entry is never scheduled. `EntrySummary.title` is the entry's `title` field, or its slug when it has none. `scheduled` is true for a published entry whose date is in the future, by the application's clock: the site shows it once its date passes.

A problem's `path` is relative to the application's base path when the file is inside it. Its `kind` is `unreadable` when the file was skipped and is not on the site, `invalid` when the file was loaded and is still shown but has values its blueprint doesn't allow, `missing` when the content directory was not found, so there is no content at all, and `warning` when nothing is lost or broken but a developer should look: a replicator set whose type is no longer in the blueprint (see [Sets whose type left the blueprint](#sets-whose-type-left-the-blueprint)). A client shows a warning as less serious than a problem and, if it counts problems, does not count warnings.

Field values in `Entry.data` (compound values: see [Structured fields](#structured-fields)): text, textarea, markdown, email, slug are strings; toggle is a boolean; integer is a number; date is a `YYYY-MM-DD` or RFC 3339 string; select is a string (or string array when `multiple`); entries is an array of entry IDs; assets is an array of paths; terms is an array of term slugs; form is a form's handle (a string, `""` for none).

Integers are JSON numbers. The backend reads and writes them exactly (as 64-bit integers), but the browser holds a number exactly only up to 2^53 (`Number.MAX_SAFE_INTEGER`), so the panel reads a larger integer rounded. A save does not lose the stored value: when a number the panel sends is not the stored integer but is exactly what the browser would have rounded it to (the stored integer as a float64), the backend keeps the stored integer, in entries, global sets, and terms, at any depth where the sent and stored values have the same shape (maps by key, lists by position). The panel cannot edit such an integer to another value that rounds the same, and a list row moved to another position is not matched; it is saved as sent.

## Field config

`config` carries the keys the `content` package's field types understand, passed through as stored, with one exception: select `options` are always delivered as `{ value, label }` objects.

| Field type | Config keys |
| --- | --- |
| text, textarea, markdown | `max_length?: number` |
| select | `options: { value: string; label: string }[]`, `multiple?: boolean`, `max_items?: number` |
| integer | `min?: number`, `max?: number` |
| date | `time?: boolean` (a date and time, sent as RFC 3339, instead of `YYYY-MM-DD`) |
| slug | `from?: string` (the field handle to generate from; `title` when unset) |
| entries | `collection: string`, `max_items?: number` (a blueprint may leave `collection` out; the backend then sends the current collection's handle, so the field picks from its own collection) |
| assets | `max_items?: number` |
| terms | `taxonomy: string`, `max_items?: number` |
| form | `forms?: string[]` (the handles of the forms the field offers; every form when absent) |
| group | none |
| grid | `min_rows?: number`, `max_rows?: number` (see [Limits](#limits)) |
| replicator | `max_sets?: number` (see [Limits](#limits)) |

## Empty values

An empty date or integer field is sent as `null`; an empty text-like field as `""`; an empty list as `[]`. The backend treats `null`, `""`, and `[]` as "no value", so a required field rejects all three.

## Routes

| Method and path | Page | Props |
| --- | --- | --- |
| `GET /` | `Dashboard` | `collections: (Collection & { count: number })[]`, `problems: Problem[]` (empty unless the user may view problems), `forms: DashboardForm[]` (see [Forms](#forms)) |
| `GET /structure` | `Structure/Index` | `structure: StructureCatalog` (see [Structure](#structure)) |
| `POST /structure` | JSON | returns the updated `StructureCatalog` |
| `GET /collections/{collection}` | `Entries/Index` | `collection`, `entries: EntrySummary[]`, `filters: { search: string; full_text: boolean; status: '' \| 'draft' \| 'published' }`, `pagination: { page: number; per_page: number; total: number }` |
| `GET /collections/{collection}/create` | `Entries/Edit` | `collection`, `blueprint`, `entry: null`, `options`, `preview`, `kept_sets: []` |
| `POST /collections/{collection}` | redirect to the edit page | |
| `GET /collections/{collection}/{entry}` | `Entries/Edit` | `collection`, `blueprint`, `entry: Entry`, `live_version: string`, `options`, `preview` (see [Live preview](#live-preview)), `kept_sets: KeptSet[]` (see [Sets whose type left the blueprint](#sets-whose-type-left-the-blueprint)) |
| `PUT /collections/{collection}/{entry}` | redirect back | |
| `DELETE /collections/{collection}/{entry}` | redirect to the index | |

`{entry}` is the entry's ID. When the content can't be read (the store can't open, or the database isn't migrated), the collection and entry pages redirect to the dashboard with an `error` flash instead of failing; the dashboard lists what to fix. The index reads `search`, `full_text`, `status`, and `page` from the query string. Only `full_text=1` enables whole-word matching. Every query word must occur somewhere in the entry, across the slug, text fields and nested text including hidden blocks. The default is a substring search. Changing the mode resets the page and keeps the status and search text.

`options` on the edit page describes the relationship (`entries`) fields: `options.entries[path]` is an `EntriesFieldOptions` (see [Relationship fields](#relationship-fields)) with the field's target collections and the entries it already links to. It holds no list of entries to pick from: the field searches for those. `options.terms[path]` is a `TermsFieldOptions` for each `terms` field (see [Taxonomies](#taxonomies)). `options.forms[path]` is a `FormFieldOptions` for each `form` field (see [The form field](#the-form-field)). `path` is the field's **definition path**: the handle for a top-level field, and for a field inside a compound field the path through the handles (see [Options of nested fields](#options-of-nested-fields)). Global set and term pages carry the same `options`.

## Structure

Both routes require `manage blueprints`. Use `nav.structure` for the sidebar link. The configuration is shared across sites.

`GET /structure` renders `Structure/Index`. Its `structure` prop contains editable source definitions. An imported field belongs to its fieldset. The editor keeps that field out of the blueprint’s local `fields` list.

```ts
type StructureCatalog = {
  version: string
  field_types: string[]
  definitions: StructureDefinition[]
}
type StructureDefinition = {
  kind: 'blueprint' | 'fieldset' | 'collection' | 'global'
  handle: string
  title: string
  fields?: StructureField[]          // blueprint and fieldset
  imports?: string[]                 // blueprint only, in order before local fields
  blueprint?: string                 // collection and global set
  revisions?: boolean
  revisions_keep?: number
  sites?: string[]
  route?: string                     // collection only
  tree?: boolean
  dated?: boolean
  sort?: { field: string; dir?: string }[]
}
type StructureField = {
  handle: string
  type: string
  display?: string
  instructions?: string
  required?: boolean
  config?: Record<string, unknown>
  fields?: StructureField[]
  sets?: { handle: string; display?: string; instructions?: string; fields: StructureField[] }[]
}
```

`POST /structure` accepts one JSON object `{version: string, create?: boolean, definition: StructureDefinition}`. Use the [JSON request headers and CSRF token](#calling-the-json-endpoints-csrf-and-headers). Send `create: true` to add a new handle. For edits, keep the original kind and handle and send the full definition, including any settings the editor does not display. Select an existing blueprint for a collection or global set. A fieldset cannot import other fieldsets.

On success, replace the catalog with the response body and send its opaque version on the next save. A stale version returns `409` with code `structure_conflict`. Keep the draft so the editor can compare it with a fresh catalog before resubmitting. Invalid definitions return `422`, malformed JSON and unknown properties return `400`, and a non-JSON content type returns `415`. Service errors include `message` and `code`. For a permission refusal, see [Forbidden](#forbidden).

## Relationship fields

An `entries` field's value is unchanged on the wire: an array of entry IDs, in order. Its UI is a searchable combobox that asks two JSON endpoints for entries, so a collection of any size can be linked to.

### Shapes

```ts
type EntryOption = {
  id: string
  title: string          // the "title" data field, or the slug when there is none
  slug: string
  status: 'draft' | 'published'
  scheduled: boolean     // published, but dated in the future (as on EntrySummary)
  date?: string          // RFC 3339, UTC; absent when the entry has no date
}
type EntriesTarget = {
  handle: string
  title: string          // the collection's title; its handle made readable when access isn't "ok"
  access: 'ok' | 'forbidden' | 'missing'
}
type EntriesFieldOptions = {
  collections: EntriesTarget[]                  // the field's target collections: config.collection, or the current collection
  selected: Record<string, EntryOption | null>  // the stored IDs; null when no target the user may view holds the ID
}
```

- `collections` holds one target today, since a field's config names one collection; the shape allows more, and the field shows a switcher when it has more than one it may search.
- `access` is `forbidden` when the user lacks `view <collection> entries` (checked first, so such a user isn't told whether the collection exists), and `missing` when there is no such collection. With no target `ok`, `selected` is `{}`, and the field shows the stored IDs read-only with a short explanation.
- `selected` is filled for an existing entry's stored IDs, so the first render needs no request. The field looks up any other ID it holds (a blueprint default, say) with `lookup`. `null` means the entry no longer exists (or is in another collection); the field shows it as "No longer exists", removable.

### Routes

All under the panel's path, behind the same gate, registered as JSON routes. Both need `view <collection> entries`.

| Method and path | Name | Response |
| --- | --- | --- |
| `GET /collections/{collection}/entries/search?q=&limit=&exclude=` | `skriveri.entries.search` | `{ entries: EntryOption[]; has_more: boolean }` |
| `GET /collections/{collection}/entries/lookup?id=a&id=b` | `skriveri.entries.lookup` | `{ entries: Record<string, EntryOption \| null> }` |

- `search` matches entries whose title or slug contains `q`, ignoring case, as the index's search does, in the collection's default order (its sort, or newest first for a dated collection). An empty `q` lists every entry in that order. Drafts and scheduled entries are included. `limit` is 20 unless given, from 1 to 50. `exclude` leaves out one ID (the entry being edited); `has_more` is exact either way.
- `lookup` takes at most 100 IDs (`id` or `id[]`). An ID that isn't an entry of the collection, including one that isn't an entry ID at all, is `null`.

Errors are `{ message, code, errors? }`, as on the asset endpoints:

| Status | `code` | When | `errors` keys |
| --- | --- | --- | --- |
| 404 | `collection_not_found` | No such collection | — |
| 403 | `forbidden` | No `view <collection> entries`; the body also has `permission` (see [Forbidden](#forbidden)) | — |
| 422 | `invalid_arguments` | `limit` not a whole number from 1 to 50, or more than 100 IDs | `limit`, `id` |

## The form field

A `form` field's value is a form's handle, `""` for none. Its UI is a select, so the page sends everything it offers and the field asks for nothing:

```ts
type FormFieldOptions = {
  choices: { handle: string; title: string }[]   // the forms the user may view (`view <form> submissions`), limited to config.forms when the field has it, by title
  selected: null | {                              // null when the field is empty
    handle: string
    title: string                                 // the form's title; its handle made readable when access isn't "ok"
    access: 'ok' | 'forbidden' | 'missing'        // forbidden: the form exists but the user may not view it; missing: no such form
    configure: boolean                            // the user may configure it (always false unless access is "ok")
  }
}
```

A `form` field inside a grid or a replicator (see [Options of nested fields](#options-of-nested-fields)) has no single selection, as its rows may hold different forms: its options have `selected: null` and add `known: Record<string, FormSelection>`, the `selected` object above for each distinct handle held in any row (an empty object when none holds a form). A top-level field has no `known`.

The select lists each choice as its title with the handle in parentheses, and an empty choice ("No form", or "Choose a form…" when the field is required). A selected form that is not among the choices (`forbidden` or `missing`) is listed as the stored handle and marked, so saving keeps it until the user chooses another; a short note says why. When `selected.configure` is true the field links to the form's builder, `{cp}/forms/{handle}/build`, in a new tab, so unsaved changes to the page are not lost. Saving never checks that the form exists: a form deleted later leaves the handle in place, the public site draws nothing for it, and the dashboard's problems list reports it.

## Protecting live edits

Starting in v0.13.0, **PUT requires a version** for existing entries and global sets, including a global set with no saved values yet; menus, page trees, and terms require one too. Read the opaque `live_version` prop when opening the editor and send that value as `version` with the changes. Keep it with the form after validation errors. Entry creation, menu and term creation, preview and working-copy actions have separate contracts.

A missing or stale version returns HTTP 409 with `code: "version_conflict"` and a `message` to JSON clients. For Inertia, the server redirects back with a `version_conflict` error. The form keeps the editor's input and compares it with the refreshed props. **Review newer changes** combines independent fields and requires an explicit choice for overlapping edits. Each top-level compound field, including a redirect list, is compared as a unit, as are a menu's links and a page tree's order; a term's title is compared like a field. **Apply changes to form** stages the selection against the reviewed version. Saving is a separate action and checks that version again. Custom clients should present the latest values and obtain confirmation before retrying.

## Saving an entry

`POST` and `PUT` send JSON:

```ts
{ version?: string; slug: string; status: 'draft' | 'published'; date: string | null; data: Record<string, unknown>; message?: string }
```

`date` is an RFC 3339 string or `null`. `message` (optional) says what changed and why; when the collection has revisions on, it is kept with the change's revision (see [Revisions](#revisions)). A `DELETE` may send `{message}` too.

A failed save redirects back with Inertia validation errors keyed `slug`, `status`, `date`, or `data.<value path>` (for a top-level field, `data.<field handle>`; for a value inside a compound field, see [Errors of nested fields](#errors-of-nested-fields)). Each message is written for a person, from the failed rule and the field's config (such as "Must be 80 characters or fewer." or "Choose one of: Draft, Review."). The MCP server, the console commands, and the Go API keep the precise messages, which say what a valid value looks like.

A save that changes nothing leaves the entry as it is: its file stays byte-identical and `updated_at` doesn't move. The panel sends `null` for an optional field the entry has no value for and the editor left untouched, so an untouched toggle isn't saved as `false`. A successful save flashes a `success` message.

## Structured fields

Three field types hold other fields, and an application can register more (see [extensions.md](extensions.md#a-field-type-with-fields-of-its-own)). `group` holds one value for each of its `fields`; `grid` holds a list of rows, each with a value for each of its `fields`; `replicator` holds a list of sets, each of one of its `sets`' kinds. Their children are ordinary fields of any type, including `entries`, `terms`, `assets`, `form`, and other structured fields, nested at most 4 deep. The same shapes serve entries, global sets, and terms.

**The shape.** A compound field's JSON has `shape`: `'group'`, `'grid'`, or `'replicator'`, the layout of its value, and `fields` or `sets` by that shape. It is the shape that tells a client how to read the field, not the type's name: a field of an application's own compound type, such as `links` built on a grid, has `type: 'links'`, `shape: 'grid'`, and `fields`. A client renders a field with the component registered for its type and, when there is none, the component of its shape, so the three built-in components edit any compound type. A field that is not compound has no `shape`. (The panel's own field components fall back to the three built-in names when `shape` is absent.)

**Request limits.** The routes that save content data (entry create and update, global set update, term create and update) accept a JSON body of up to 8 MiB and 30000 members and elements, which the framework counts at every depth: enough for a full list of 500 sets with a few dozen values each. Other routes keep the framework's defaults.

### Values

```ts
type GroupValue = Record<string, unknown>          // handle -> the child's value; a child with no value is left out
type GridValue = Record<string, unknown>[]         // one object per row, in order
type ReplicatorValue = ({ type: string; enabled?: false } & Record<string, unknown>)[]
// a set: type is the handle of one of the field's sets; enabled is present only as false (a hidden set);
// the other keys are the values of that set's fields
```

Children's values are as their types' elsewhere (dates as `YYYY-MM-DD` or RFC 3339 strings, integers as numbers, `entries` as arrays of IDs, and so on, at every depth). The page's `entry.data`, `values`, and `term.data` format dates in every row and set as they do at the top level, and what the page holds can be sent back unchanged: a save that changes nothing changes nothing.

**A missing key is empty.** The server drops empty values at every depth, so a stored group may lack keys, a row may lack any of its fields, and a field with no value anywhere is missing from `data` altogether. A field component reads a missing (or `null`) key as empty, and writes an empty value as it does at the top level (see [Empty values](#empty-values)): the server treats `null`, `""`, `[]`, `{}`, and a group or list of only empty values as no value. A group with no value at all is `{}` or missing. A grid or replicator with no rows is `[]` or missing. Rows that are entirely empty are dropped on save; a set is never dropped for being empty, since its `type` is a value.

**A new row or set** is built by the client with no help from the server:

- a grid row is `{}`;
- a set is `{ type: <set.handle> }`, with no `enabled` key (a new set is enabled);
- a child with `config.default` set takes that value in the new row; every other child is left out, so it starts empty.

A row does not need its keys filled in to be sent: `{}` is a row the server drops, and `{ type: 'image' }` is a set with an empty image.

Positions identify rows and sets: they have no ids, so a reorder sends the list in its new order.

### Limits

Given in the field's `config`, and checked on save:

| Config | Field | Meaning |
| --- | --- | --- |
| `min_rows` | grid | At least this many rows once the grid has any row that is not empty (an empty grid is only refused when `required`) |
| `max_rows` | grid | At most this many rows |
| `max_sets` | replicator | At most this many sets |

No list holds more than 500 rows or sets, whatever the config says (a `max_rows` or `max_sets` above 500 is refused in the blueprint, so when absent the limit is 500). Fields nest at most 4 deep, which the blueprint guarantees: a compound field at the top is depth 1. The component disables "Add" at the maximum and shows a short note for `min_rows`; the server enforces both.

### Options of nested fields

`options.entries`, `options.terms`, and `options.forms` are keyed by the field's **definition path**:

- a top-level field: its handle (`cast`, `topics`), as before;
- a field in a group: `<group>.<field>` (`address.contact`);
- a field in a grid: `<grid>.<field>` (no segment for the row: `cast.actor`);
- a field in a replicator's set: `<replicator>.<set handle>.<field>` (`blocks.image.photo`);
- deeper: the same rule again (`blocks.quote.people.person`: the `person` field of the `people` grid in the `quote` set of `blocks`).

Every relationship field of the blueprint has an entry, at any depth, even when no row or set holds a value; a new entry's options say so with empty `selected` values. A field the user may not view is described as a top-level one is (`access: 'forbidden'`, forms the user may not view left out of `choices`). All rows and sets that share a definition share its options, and the `selected` of a nested field holds the union of what every row and set holds: the entries, terms, or forms named anywhere under that path. A component looks up its own value in the shared `selected` (or `known`), and for anything not there (a row just added, a new term) it uses the same endpoints as a top-level field.

A key contains dots, so read it by the path you build (`options.entries[path]`), never by splitting a key.

Worked example. A blueprint:

```yaml
fields:
  - {handle: cast, type: grid, fields: [{handle: actor, type: entries, config: {collection: people}}, {handle: role, type: text}]}
  - handle: blocks
    type: replicator
    sets:
      - {handle: image, fields: [{handle: photo, type: assets}, {handle: signup, type: form}]}
      - {handle: quote, fields: [{handle: people, type: grid, fields: [{handle: person, type: entries, config: {collection: people}}]}]}
```

with the data `{cast: [{actor: [A], role: "Lead"}, {actor: [B]}], blocks: [{type: image, signup: contact}, {type: quote, people: [{person: [B]}]}, {type: image, signup: survey}]}` gives

```json
{
  "entries": {
    "cast.actor": { "collections": [{ "handle": "people", "title": "People", "access": "ok" }], "selected": { "A": { "id": "A", "title": "Ann" }, "B": { "id": "B", "title": "Bob" } } },
    "blocks.quote.people.person": { "collections": [{ "handle": "people", "title": "People", "access": "ok" }], "selected": { "B": { "id": "B", "title": "Bob" } } }
  },
  "terms": {},
  "forms": {
    "blocks.image.signup": {
      "choices": [{ "handle": "contact", "title": "Contact" }, { "handle": "survey", "title": "Survey" }],
      "selected": null,
      "known": {
        "contact": { "handle": "contact", "title": "Contact", "access": "ok", "configure": true },
        "survey": { "handle": "survey", "title": "Survey", "access": "ok", "configure": true }
      }
    }
  }
}
```

(Each `EntryOption` is abbreviated.) `blocks.image.photo` is an `assets` field, which has no options.

### Errors of nested fields

A failed save's errors are keyed by the **value path** of each failing value: `data.` and the path of handles, with a row's or set's position (from 0) between a list's handle and the field: `data.seo.description`, `data.cast.0.role`, `data.blocks.1.caption`, `data.blocks.3.people.0.born`. Every failing value is reported, one message per key (the first). The errors of a list itself have the list's own path: `data.cast` for too many rows (`max_rows`, `min_rows`) or a required grid with none, `data.blocks` for `max_sets`, and `data.blocks.2.type` for a set whose `type` names no set of the field (unless the set is one the stored entry already holds unchanged: see [Sets whose type left the blueprint](#sets-whose-type-left-the-blueprint)). A group or list that is `required` and empty is reported on its own path (`data.seo`: "Fill in at least one field in this group."; `data.cast`: "Add at least one row."; `data.blocks`: "Add at least one block."). The component of a compound field shows an error for its own path above its children, and each child shows the error of its own path; a path no component shows (a key no field defines) is still in the errors, so the page's summary lists it.

Where an error summary names each failing value, it needs a label for people. For every nested key (a path of more than one segment) the errors also hold `label.<key>`, the whole trail as the server words it:

```json
{
  "data.seo.description": "Must be 20 characters or fewer.",
  "label.data.seo.description": "SEO › Description",
  "data.cast": "Use 3 rows or fewer.",
  "data.cast.0.role": "This field is required.",
  "label.data.cast.0.role": "Cast › 1st row › Role",
  "data.blocks.1.caption": "This field is required.",
  "label.data.blocks.1.caption": "Blocks › 2nd block (Image) › Caption",
  "data.blocks.2.type": "Choose one of the blocks: Text, Image, Quote.",
  "label.data.blocks.2.type": "Blocks › 3rd block › Type",
  "data.blocks.3.people.0.born": "Enter a valid date, without a time of day.",
  "label.data.blocks.3.people.0.born": "Blocks › 4th block (Quote) › People › 1st row › Born"
}
```

That is the response to saving a page with a 20-character limit on `seo.description` and a `max_rows` of 3 on `cast`, whose first cast row has no role, whose second block is an image with no caption, whose third block names an unknown set, and whose fourth is a quote with a date of "never". A label is the fields' `display`s from the top down, each row as "<ordinal> row", each block as "<ordinal> block (<set display>)" (without the parenthesis when the set is unknown). A top-level key (`data.title`) has no `label.` key: the field's own `display` is its label. Build the summary from the keys that start with `data.`, in the order of the page's fields, and look up `label.<key>` for each (falling back to the field's `display`). Keys starting with `label.` are never shown as errors under a field, and they are present in a JSON client's `422` `errors` too (`Record<string, string[]>`, one message each). The same keys and labels are used for term pages and global set pages, and for a restore's `422` (`validation_failed`).

### Sets whose type left the blueprint

A developer who removes or renames a set of a replicator leaves sets of the old type in stored entries, global sets, and terms. They must not block saving, so the server **keeps** such a set when the stored version already holds it unchanged: its keys and values are untouched and it stays in its position. A kept set is never shown on the public site, and it is not an error. The page's `entry.data` (or `values`, or `term.data`) holds it exactly as stored, and the page says which sets are kept in a prop of its own:

```ts
type KeptSet = {
  path: string      // the set's value path in the data: "blocks.1", "blocks.0.credits.2.notes.0"
  field: string     // the definition path of the replicator that holds it: "blocks", "blocks.image.credits.notes"
  type: string      // the set's type, a handle no set of that field has any more
  message: string   // the sentence to show, written for people
}
```

`kept_sets` is on `Entries/Edit`, `Globals/Edit`, and `Terms/Edit`, always an array (empty for a new entry and when nothing is kept), in the order of the data. A set is kept when its `type` is a non-empty string that names no set of its replicator; a set with a missing, empty, or non-string `type` is not one of these, and a save refuses it as before (`data.blocks.2.type`).

What a client does:

- **Show it read-only**, in its position among the other sets of the list, as a card with the `message` ("Kept as it is and not shown on the site: its type "video" is no longer in the blueprint. Remove it, or ask a developer to add the block type "video" back."), its `type` as a title, and its raw keys and values (every key but `type`, including `enabled`) in a plain read-only listing: no inputs, since no blueprint field describes them. Find it by looking `path` up among the list's items; match on `path`, not on position alone, since an editor may have added or reordered sets above it since the page loaded.
- **Let the editor remove it**, with the same control as any set. Removing it is the only way to change it. The "Add block" menu never offers it.
- **Let the editor move it** with the reorder controls of the list, if it has them. Moving a kept set is a change of position only, and saves.
- **Send it back untouched.** Keep the set's object in the list exactly as `entry.data` has it (do not drop its keys, rename them, or reformat numbers or dates); a save that changes nothing changes nothing. A set that is sent back with any other key or value is refused with `set_type` on `data.<path>.type`, as is a new set of an unknown type.
- **Count it** as an item of the list for `max_sets` (the server does), and in the list's `summary`.

An error on a kept set's path (`data.blocks.1.type`) can only mean the client changed it; show it on the card.

The History view shows a kept set as any other item (its raw values, since no field describes them), and restoring a revision keeps a set of an unknown type only when the current version still holds it unchanged; otherwise it is dropped, and the restore's `dropped` lists it (`blocks.1`).

`Problems` reports each kept set as a `warning` (see [Shapes](#shapes)), naming the entry, global set, or term, the value path, and the type.

### Revisions of structured fields

A changed compound field's `FieldChange` has `children`, in the order of the blueprint (a group's fields; a list's items in the order of the newer list), with the same shape: each child has `field` (the value path), `label` (its own: a field's `display`, an item's "2nd set (Image)"), `path_label` (the labels from the top-level field down, joined by " › ": "Blocks › 2nd set (Image) › Taken"), `type`, `change`, `old`, `new`, and, where they apply, `lines`, `items`, `summary`, and `children`.

- A **group** change has children for the fields that changed (a field added, removed, or changed in the group).
- A **grid** or **replicator** change has one child for each item that differs. Items are compared **by content**, not by position, so removing the second of ten blocks is one removed item, not eight changed ones. The server finds the longest run of equal items that stayed in order (these have no child), and then reports what is left:
  - `change: 'moved'`: an item that is equal in both versions but is somewhere else (`old` and `new` are the same item; no `children`);
  - `change: 'changed'`: a left-over item of the older list paired, in order, with a left-over item of the newer list of the same set type (any row, for a grid): `old` and `new` are the two items, and `children` the changes of its fields;
  - `change: 'added'` (`old: null`) and `'removed'` (`new: null`): the rest.

  An item child has `type: 'row'` or `'set'`, `label` ("1st row", "3rd set (Quote)", counted from its `position`), and three positions, counting from 0: `old_position` (where it was in the older list; `null` when `added`), `new_position` (where it is in the newer list; `null` when `removed`), and `position`, the `new_position`, or the `old_position` of a removed item. Its `field` is `<list>.<position>`, so a `removed` and an `added` item can have the same `field`: tell items apart by `change`, `old_position`, and `new_position`, never by `field` alone. The children of a changed item use its `new_position` in their paths (`blocks.1.caption`). A set item has `set: { handle, display }`; a changed set always has the same kind in `old` and `new` (items of different kinds are never paired, so `previous_set` is no longer sent). The children come in the order of the newer list; what a run of changes removed follows the run's other children.
  The server words a replicator's items "set" (`3rd set (Quote)`, `2 sets` in a `summary`), and the panel shows editors "block" everywhere (`3rd block (Quote)`, `2 blocks`): it rewrites those words in the labels, `path_label`, and summaries it shows, so a client that shows them to editors does the same.
  A client shows a `moved` item as "moved from 3rd to 1st", a `changed` item whose positions differ as changed (and "was 4th" where it helps), and needs no note that lists are compared by position: they are not.
- A child that is itself a compound field has its own `children`, to any depth.
- `old` and `new` of a compound field and of its items are the whole values, with dates formatted as everywhere else, so a collapsed view can show them whole. The order of an object's keys in them is meaningful and the same in every response (as is the console's `--json` and the MCP tools'): a group's and a row's fields in the blueprint's order; a set's `type` first, `enabled` second (when present), then its fields in the blueprint's order; then any keys the blueprint does not define, sorted by name. A client lists them in the order received (`Object.entries` does) and does not sort them; a handle made only of digits would be reordered by JavaScript, so the blueprint's own order is also available from the field definitions. `summary` is `{ old, new }`, a one-line description of each value (`"3 rows"`, `"2 sets"`, `"4 fields"`; `null` for an absent value) for a collapsed view.

A snapshot (`RevisionDetail.snapshot.data`) is presented as `Entry.data` is, at every depth. A field the blueprint has dropped since has `type: null` and a `label` made from its handle, at any depth.

## Live preview

The entry editor can show the entry's real public page beside the form, with the values in the form instead of the saved ones. The panel sends the form's values to the server, which keeps them briefly under a token and answers the URL of the entry's public page with `?skriveri_preview=<token>` added. The editor loads that URL in an iframe. Nothing is saved: a preview creates no entry, no revision, and no file. Only entries in collections that have a `route` can be previewed.

### The `preview` prop

`Entries/Edit` (for a new entry as well as a stored one) receives:

```ts
preview: {
  available: boolean            // a preview can be started; show the Preview button only when true
  reason: string | null         // when not available: why, in words for an editor (show it as the button's tooltip or a note)
  start_url: string             // POST here to start; e.g. "/cp/preview" (already includes the panel's path)
  update_url: string            // "/cp/preview/{token}": replace {token} with the token; PUT to update
  end_url: string               // "/cp/preview/{token}": replace {token}; DELETE to end
  parameter: string             // "skriveri_preview": the query parameter that carries the token on the public URL
  lifetime_seconds: number      // 1800: how long a preview lasts after its last start or update
}
```

`available` and `reason` are the service's own answer (`CanPreview`), the one a start gives: `available` is false when the collection has no route (`reason` says it has no public page), when the user may not create (new entry) or edit (stored entry) in the collection (`reason` says they lack permission), when the user may not work in the entry's site (`reason` says so; with an extension that has several sites), and for a stored entry that is published when the user may edit but not publish in the collection, because saving a published entry needs both and the start route would answer `403` (a draft, and a new entry, which starts as a draft, stay available). The prop is always present, and the URLs always are, so a page can show the reason without building anything. An extension's `Authorizer` that refuses a status the entry is saved with (publish) makes the start route answer `403` even when `available` is true (for instance when the form changes a draft to published); handle it as below.

### Routes

All are JSON routes under the panel's gate, like the other JSON endpoints: send `Accept: application/json` and the CSRF token on every request (see [Calling the JSON endpoints](#calling-the-json-endpoints-csrf-and-headers)). They are named `skriveri.preview.start`, `skriveri.preview.update`, and `skriveri.preview.end`, and they are absent (a `404`) when the control panel is turned off.

| Method and path | Does |
| --- | --- |
| `POST /preview` | Starts a preview and answers its token and URL. |
| `PUT /preview/{token}` | Replaces the values of a preview, keeping its token, and extends its life to 30 minutes from now. |
| `DELETE /preview/{token}` | Ends a preview. |

`POST` and `PUT` take the body of a save (see [Saving an entry](#saving-an-entry)), plus the entry:

```ts
{
  collection: string                        // the collection's handle; required to start, may be left out on update
  entry?: string | null                     // the stored entry's ID; absent or null for an entry that was never saved
  slug: string                              // empty or null: derived from data.title, as saving derives it
  status: 'draft' | 'published'             // empty or null: the stored entry's status, or draft for an entry never saved (always send it)
  date: string | null                       // RFC 3339 or YYYY-MM-DD, or null
  data: Record<string, unknown>             // the form's values, exactly as a save would send them
  message?: string                          // ignored
}
```

Send what the form would send to `PUT /collections/{collection}/{entry}` (or `POST /collections/{collection}` for a new entry), with `collection` and `entry` added. Values are converted exactly as a save converts them (numbers are read exactly). The body limit is the save routes' limit: a body that a save takes is taken here. `required` is not enforced, a missing title is fine as long as there is a slug, and a value its field refuses is left out of the preview (see `problems`). The `DELETE` takes no body.

Each route answers `200` with:

```ts
type PreviewAnswer = {
  token: string                             // 43 characters; keep it; put it in update_url and end_url
  url: string | null                        // the iframe's address: the entry's public path with ?skriveri_preview=<token>; null after DELETE
  expires_at: string | null                 // RFC 3339 (UTC): when the preview ends unless it is updated; null after DELETE
  problems: Record<string, string[]>        // advisory; {} when none
}
```

`url` is a path on the application's own site (such as `/news/hello?skriveri_preview=Abc…`): use it as the iframe's `src` as it is. It changes when the entry's slug or date changes (the public address changes with them), so set the `src` from every answer, not only the first. The token stays the same through updates. Reloading the iframe (setting `src` to the same URL, or `location.reload()` of its window) shows the latest values, because the server reads them on every request.

### Problems

`problems` lists the values the preview left out because their fields refuse them, keyed and worded as the errors of a failed save are: `data.<value path>` for a field (for a value in a structured field, the path as in [Errors of nested fields](#errors-of-nested-fields), such as `data.blocks.3.rank`), and `label.data.<value path>` holding the human name of a nested value for the message's heading, exactly as `label.*` entries accompany save errors. Use the same code that maps save errors to the form. They are not errors: the request succeeded and the preview shows everything else. Show them as a quiet note listing the fields ("Left out of the preview: …"), never as red validation errors, and never block saving. Problems come back on every start and update, so replace the previous list each time.

### Errors

A failed request answers a JSON error. The first four are shaped `{ message: string; code: string }` (`message` is for a person); validation errors (`422` with `errors`) are `{ message: string; errors: Record<string, string[]> }` and have no `code`.

| Status | `code` | When | What to do |
| --- | --- | --- | --- |
| 404 | `preview_not_found` | The token is unknown, malformed, ended, or expired (update and end), or the entry's preview ended | **Start a new preview** with `POST` and the form's current values, then carry on with the new token. Nothing is lost: the values live in the form. On `DELETE`, ignore it: the preview is gone, which is what was wanted. |
| 404 | `collection_not_found` | The collection doesn't exist | Show `message`. |
| 404 | `entry_not_found` | The entry doesn't exist (deleted since the page loaded) | Show `message`; the entry can't be previewed as stored. |
| 403 | `forbidden` | The user may not save the entry as the form has it (the body also has `permission`; see [Forbidden](#forbidden)): for example the preview is of a published entry and the user may not publish | Show `message` and stop updating until the form changes. |
| 422 | `preview_no_route` | The collection has no route | Show `message`; `preview.available` would have been false. |
| 422 | `preview_no_url` | The route can't give the entry an address: it needs a value the entry doesn't have (a date, or an empty field) | Show `message`, and retry on the next change: filling in the value fixes it. |
| 422 | `preview_panel_off` | The control panel is turned off | Show `message`. |
| 422 | `preview_too_large` | The form's values are more than 1 MiB as JSON (usually content pasted in whole, such as an image inside a text) | Show `message` as a quiet note beside the preview, and keep the last good one showing; the next change that shrinks the values fixes it. It never blocks saving. |
| 422 | none | The body is invalid; `errors` is keyed `slug`, `status`, `date`, `collection`, or `id` | See below. |
| 400 | none | The body isn't a JSON object | A bug in the client. |

The `422` with `errors` is for the entry's own attributes, worded as a save words them (`slug`: "Use lowercase letters, digits, and single hyphens, such as my-first-post."; `status`: "Choose Draft or Published."; `date`: "Enter a valid date."). A slug the form hasn't got right yet is usual while typing: keep the last good preview showing and show the message under the slug field as a save would, or quietly skip. When there is no slug and the title has no letters or digits, `slug` says the preview needs a slug or a title. A `date` that can't be read is reported alone. `collection` or `id` (an update that names another collection or entry than the preview's) means the client mixed up tokens: start a new preview. `409` is never used: a taken slug is not an error in a preview. Other statuses come from the framework before the handler runs, as for the other JSON endpoints: `401` or `403` from the gate, `413` for a body over the limit, `403` with an `X-CSRF-Error: token-mismatch` header for a CSRF mismatch.

### What the client does

1. When the editor opens the preview (or changes while it is open and has no token), `POST start_url`, and keep `token` and `url`.
2. About 400 ms after the last change to the form, `PUT` the form's values to `update_url` with `{token}` replaced. Send only the latest values: if a request is in flight, send one more when it ends. Then reload the iframe from the answer's `url`.
3. On a `404 preview_not_found`, `POST start_url` with the same values and use the new token and url. Don't show an error.
4. When the preview is closed, or the page is left, `DELETE end_url`. Use `fetch` with `keepalive: true` for the page being left. Not ending a preview is harmless: it expires on its own.
5. After a successful save of a new entry, the page moves to the entry's edit page, where `entry` is now its ID: start a new preview there (the old one, which showed an unsaved entry, can be ended).
6. A preview lasts `lifetime_seconds` (30 minutes) from the last start or update; every update extends it. An editor who leaves the preview open and untouched for longer gets the page as visitors see it on the next reload of the iframe; the next update after that is a `404`, which step 3 handles. `expires_at` tells when. A preview that is still open and untouched can be kept alive by sending the same values again.

### The page in the iframe

The iframe's `src` is the public site's own page for the entry, rendered by the application's own route and views, with `?skriveri_preview=<token>` added to the entry's URL. The preview shows only when the request passes the control panel's gate (the user is signed in to the panel in that browser: the iframe carries the panel's session cookie, so it must be on the same origin as the panel) and the user may save the entry. For anyone else the parameter is ignored and the page is the one visitors see; no error says a preview exists, so a `403` or a login page never appears in the iframe, but a guest's iframe would show the public page or a `404` for a draft.

A response that shows a preview carries these headers, so the page can be framed and isn't cached or indexed:

```
Cache-Control: no-store
X-Robots-Tag: noindex, nofollow
X-Skriveri-Preview: 1
Content-Security-Policy: frame-ancestors 'self'
```

`frame-ancestors 'self'` lets only the panel's own origin frame the page. An `X-Frame-Options` the application set is **never removed**, and an application that forbids framing (`X-Frame-Options: DENY`, or a `frame-ancestors 'none'`) keeps its headers untouched, with nothing added: such a response has no `frame-ancestors 'self'` and carries `X-Skriveri-Preview-Frame: blocked` instead, and the iframe stays blank. No markup is added to the page, so the client can't read the preview from the page itself: `X-Skriveri-Preview` is there for tests and tools. A site whose public pages are on another origin than the panel can't be framed. Opening the preview in a new tab is a plain link to `url`.

### When the page cannot be framed

A browser shows a blank frame (or its own error page) for a page that forbids framing, and the page's script cannot read why. Skriveri can't know at start time either: the response is the application's own. What the panel should do, so the editor learns why the split view is blank and has a way out:

1. After a start (the first `POST` of a preview, not every update), make a same-origin request for the preview's `url` that reads the headers and ignores the body: `fetch(url, { method: 'HEAD', credentials: 'same-origin', cache: 'no-store' })`. The panel and the site share an origin, so every header is readable. A `HEAD` of a preview URL is marked like the `GET`. Do it once per token, not per update.
2. If the answer has the header `X-Skriveri-Preview-Frame: blocked`, or `X-Frame-Options: DENY`, or a `Content-Security-Policy` whose `frame-ancestors` is not `*`, does not list `'self'` and does not list the page's own origin, the iframe will be blank. Instead of an empty pane, show a note in the split view's place: "Your site doesn't allow its pages to be shown inside another page, so the preview can't appear beside the form. Open the preview in a new tab instead." with a link to `url` that opens in a new tab (`target="_blank"`, `rel="noopener"`; the page opened on its own isn't framed, so it shows). Keep updating the preview as the form changes, so a reload of that tab shows the latest values. The server's wording, for a developer, is in [rendering.md](rendering.md#frame-ancestors).
3. As a fallback for what the headers don't tell (a proxy that adds `X-Frame-Options`, a policy the check doesn't understand), if the iframe's `load` event hasn't fired a few seconds after `src` is set, show the same note with a softer first line ("The preview didn't load. If your site forbids framing, open it in a new tab."). Browsers differ on whether a blocked frame fires `load`, so treat this as a hint, never an error, and drop it when `load` fires.

The `HEAD` also costs one render of the page, which is why step 1 happens once.

When the entry's slug changes in the form, the entry's stored address stops showing the preview (the new address does). The preview shows the entry in its stored place in lists, with the previewed values; it never lists an entry that was never saved anywhere but on its own page.

## Globals

A global set's values are edited on a page of their own. The shared prop `nav.globals` lists the sets the user may view, `[{handle, title}]`, sorted by handle; the sidebar shows them under "Globals" when there are any.

### Shapes

```ts
type GlobalSet = {
  handle: string;
  title: string;            // the definition's title, or the handle made readable
  blueprint: string;        // the blueprint's handle
  updated_at: string | null; // RFC 3339; null before the values are first saved
  revisions: boolean;       // whether changes are recorded as revisions
};
```

### Routes

| Method | Path | Page or response | Props or body |
|---|---|---|---|
| GET | `/globals/{global}` | `Globals/Edit` | `global: GlobalSet`, `live_version: string`, `blueprint: Blueprint`, `values: Record<string, unknown>` (empty before the first save; date fields as on entries), `options: {entries: Record<string, EntriesFieldOptions>, terms: Record<string, TermsFieldOptions>, forms: Record<string, FormFieldOptions>}`, each keyed by definition path, `kept_sets: KeptSet[]` (see [Sets whose type left the blueprint](#sets-whose-type-left-the-blueprint)) |
| PUT | `/globals/{global}` | redirect back, with a `success` flash | `{version: string, data: Record<string, unknown>, message?: string}`: every value; a value left out or empty has no value afterwards. `message` is kept with the revision when the set has revisions on |

Route names are `skriveri.globals.edit` and `skriveri.globals.update`. An unknown set answers `404`; a set the user may not view answers the `Forbidden` page (`view <set> globals`), and a save they may not make answers it with `edit <set> globals`. A failed save goes back with errors keyed `data.<value path>` (see [Errors of nested fields](#errors-of-nested-fields)), worded for people as an entry's are, and a JSON client gets a `422`. Empty values mean "no value", as on entries. An `entries` field of a global set must name its `collection` in its config: a set has no collection of its own to fall back on, so one without links to a collection that doesn't exist (`access: "missing"`).

### Shared prop

With `Config.User`, `can.globals` maps each set the user may view to `{view: boolean, edit: boolean}`; the page is read-only without `edit`. Without `Config.User`, everyone may do everything.

## Revisions

When a collection or a global set has `revisions: true`, every change to an entry or the set's values is recorded as a revision: a snapshot with who made the change, when, and why. `Collection.revisions` and `GlobalSet.revisions` say whether they are on; the edit pages then show a "What changed?" field (sent as the save's `message`) and a History panel, and the collection's index links to its deleted entries. The console's `--json` output and the MCP tools use the same shapes.

### Shapes

```ts
type RevisionAction = 'created' | 'updated' | 'published' | 'unpublished' | 'restored' | 'deleted'

type Revision = {
  id: string                       // a ULID; newer revisions have greater IDs
  subject: { kind: 'entry'; collection: string; entry: string } | { kind: 'global'; global: string }
  action: RevisionAction
  created_at: string               // RFC 3339, UTC, to the second
  actor: { id: string; name: string } | null   // the panel user, "MCP", or "console"; null when unknown
  message: string | null
  title: string                    // the snapshot's title field or slug; a global set's title
  slug?: string                    // entries only
  status?: 'draft' | 'published'   // entries only
}

type RevisionDetail = Revision & {
  snapshot: { data: Record<string, unknown>; slug?: string; status?: 'draft' | 'published'; date?: string | null }
}

type DiffLine = { op: 'equal' | 'delete' | 'insert'; text: string }

type FieldChange = {
  field: string                    // "slug", "status", "date", a data field's handle, or for a change inside a compound field its value path ("seo.title", "blocks.2", "blocks.2.caption")
  change: 'added' | 'removed' | 'changed' | 'moved'   // 'moved' only for a list item: an item both versions have, equal, at another position
  old: unknown                     // plain values: dates as RFC 3339 (YYYY-MM-DD for a date field without time), at every depth
  new: unknown
  label: string                    // the field's display name; for a list item, "2nd set (Image)" (see Revisions of structured fields)
  type: string | null              // the field type; "attribute" for slug, status, and date; "row" or "set" for an item of a grid or replicator; null for a field the blueprint no longer has
  lines?: DiffLine[]               // for markdown and textarea fields, and any text of more than one line
  items?: { added: string[]; removed: string[] }  // for lists of strings, such as a terms field's slugs: the items only in
                                   // the newer version and only in the older; both empty when only the order changed
  children?: FieldChange[]         // a changed compound field: the changes inside it; see Revisions of structured fields
  path_label?: string              // children only: the labels from the top-level field down, joined by " › "
  summary?: { old: string | null; new: string | null }  // compound fields only: "3 rows", "2 sets", "4 fields"
  position?: number                // list items only: the item's position, from 0: its new position, or its old one when it was removed
  old_position?: number | null     // list items only: where the item was in the older list; null when it was added
  new_position?: number | null     // list items only: where it is in the newer list; null when it was removed
  set?: { handle: string; display: string } | null      // set items only: its kind (null when the blueprint has no such set)
  previous_set?: { handle: string; display: string }    // set items only: when a set's kind changed in place, the older kind
}

type DiffVersion = { id: string | null; current: boolean; created_at: string | null; action?: RevisionAction } | null

type RevisionDiff = {
  revision: Revision
  against: string                  // "current", "previous", or a revision ID
  older: DiffVersion               // null for the first revision against "previous"
  newer: DiffVersion               // null for a deleted entry against "current"; id null for the current version
  changes: FieldChange[]           // slug, status, date, then data fields in blueprint order, then others by handle
}
```

`snapshot.data` is presented as `Entry.data` is. A deleted entry's revisions keep their subject, so its history is still at its URL.

### Routes

All under the panel's path, behind the same gate. The JSON routes are registered in a `Router.JSON()` group and answer errors as `{ message, code, errors? }`.

| Method and path | Name | Page or response |
| --- | --- | --- |
| `GET /collections/{collection}/{entry}/revisions?page=` | `skriveri.entries.revisions` | `{ revisions: Revision[]; pagination: { page; per_page; total } }`, 20 a page, newest first; `{entry}` may be a deleted entry's ID |
| `GET /globals/{global}/revisions?page=` | `skriveri.globals.revisions` | the same, for a global set |
| `GET /revisions/{revision}?against=` | `skriveri.revisions.show` | `{ revision: RevisionDetail; diff: RevisionDiff; can_restore: boolean; edit_url: string; current_version: string }`; `current_version` is the version token of the entry or set as it is now (empty for a deleted entry); `against` is `current` (the default), `previous`, or another revision's ID of the same subject |
| `POST /revisions/{revision}/restore` | `skriveri.revisions.restore` | body `{ message?: string; version?: string }` (`version` is the `current_version` the panel showed; when it is set and the entry or set has changed since, the restore fails with `409 version_conflict` and changes nothing; without it the restore is unconditional); `{ restored: Revision; recorded: Revision \| null; dropped: string[]; recreated: boolean; message: string; redirect: string }`, and a `success` flash for the page the browser visits next (`redirect`, the entry's or set's edit page) |
| `GET /collections/{collection}/entries/deleted` | `skriveri.entries.deleted` | the `Entries/Deleted` page: `collection`, `entries: (Revision & { date: string \| null })[]` (each deleted entry's deletion, newest first), `can_restore: boolean` (`create <collection> entries`), `now` |

- Viewing needs `view` on the collection or set. Restoring needs what the equivalent edit needs: `edit`, and `publish` when the entry is published before or after (as a save), `create` for a deleted entry, or `edit <set> globals`. `can_restore` says whether the user may restore the revision as it stands; the restore checks again.
- A restore saves the snapshot as a save would, validated with the current blueprint. Values of fields the blueprint no longer has are left out and listed in `dropped`. It records a revision with the action `restored` and the message given, or one naming the revision. `recorded` is `null` when the version is the same as the current one, so nothing changed.
- A deleted entry comes back with its ID, slug, status, and creation time (`recreated: true`).

| Status | `code` | When | Extra |
| --- | --- | --- | --- |
| 403 | `forbidden` | Missing permission; `permission` names it | — |
| 404 | `revision_not_found` | No such revision (it may have been pruned) | — |
| 404 | `collection_not_found`, `global_not_found`, `entry_not_found` | No such collection, set, or entry | — |
| 409 | `slug_taken` | Restoring a deleted entry whose slug another entry has now, or (flat-file driver) a file that could not be read as an entry holds it | `entry: { id, title, edit_url }`, the entry that has it; or `file`, the file that holds it, which the message says to fix or remove |
| 422 | `validation_failed` | The snapshot no longer fits the blueprint; `message` lists each field, worded for people | `errors` keyed `data.<value path>` (and `label.data.<value path>` for a nested one) or `slug` |
| 422 | `invalid_arguments` | A bad `page`, or `against` a revision of another subject | `errors.page` |

## Assets

Assets are files on a Laravel Go storage disk (`SKRIVERI_ASSETS_DISK`, `public` unless set), under a directory of it (`SKRIVERI_ASSETS_PATH`, `assets` unless set) that is the assets root. An asset's **path** is relative to that root, with forward slashes, exactly what an `assets` field stores (`images/cover.jpg`). The entry edit page is unchanged on the wire: an `assets` field's value is still `string[]` of paths; its UI is a picker that uses `browse`, `lookup`, and the upload endpoint.

### Shapes

```ts
type AssetKind = 'image' | 'video' | 'audio' | 'document' | 'other'
type Asset = {
  path: string         // "images/cover.jpg", relative to the assets root
  name: string         // "cover.jpg"
  dir: string          // "images" ("" for the root)
  url: string          // public URL, from the disk (absolute, such as "http://localhost:8080/storage/assets/images/cover.jpg")
  size: number         // bytes
  mime: string         // "image/jpeg"
  kind: AssetKind
  alt: string          // empty for an unset or decorative description
  caption: string      // plain text
  modified_at: string  // RFC 3339, UTC
  width?: number       // JPEG, PNG, and GIF images only (Go's standard decoders); absent otherwise
  height?: number
}
type AssetFolder = { name: string; path: string }
type Crumb = { name: string; dir: string }          // the first is always { name: "Assets", dir: "" }
type UploadRules = {
  max_bytes: number    // the most one file may have (SKRIVERI_ASSET_MAX_SIZE, 16 MiB unless set)
  max_files: number    // the most files one upload request may carry: 10
  extensions: string[] // lowercase, without the dot, such as ["jpg", "jpeg", "png", ...]
}
type AssetListing = {
  dir: string
  breadcrumbs: Crumb[]
  folders: AssetFolder[] // sorted by name
  assets: Asset[]        // sorted by name
  upload: UploadRules
  available: boolean     // false when the disk has no public URLs or can't be used
  problem?: string       // why, worded for people, only when available is false
}
type AssetReference = {
  kind?: 'entry' | 'global' | 'term'  // what holds the file; an entry when absent
  site?: string          // the entry's or global values' site; empty for the default site
  collection: string; collection_title: string   // for a global set or a term: the set, or the taxonomy
  id: string; slug: string; title: string
  field: string          // the assets field's handle
  field_display: string  // the field's display name from the blueprint, or its handle when it has none
  edit_url: string       // the edit page, a path such as "/cp/collections/blog/01HZY...", "/cp/globals/banner", or "/cp/taxonomies/tags/go"
}
```

`max_files` is an addition to the design: the framework counts and limits the files in a request, and the upload route's limit is `max_files × max_bytes` plus 1 MiB for the form itself. Files and folders whose names start with a dot are never listed.

When `available` is false, `folders` and `assets` are empty and `problem` says what to fix (such as "The assets disk \"public\" has no public URLs, so uploaded files couldn't be shown on the site. Set SKRIVERI_ASSETS_DISK to a public disk."). The page and `browse` still answer `200`; the endpoints that change or look up assets answer `503 assets_unavailable`.

### Routes

All under the panel's path, behind the same gate as the rest of the panel. Route names are `skriveri.assets.*`.

| Method and path | Name | Purpose | Response |
| --- | --- | --- | --- |
| `GET /assets?dir=` | `skriveri.assets.index` | Inertia page `Assets/Index` | props: `AssetListing` (its keys are the page's props) |
| `GET /assets/browse?dir=` | `skriveri.assets.browse` | The same listing as JSON, for the picker | `AssetListing` |
| `GET /assets/lookup?path=a&path=b` | `skriveri.assets.lookup` | Details for selected paths | `{ assets: Record<string, Asset \| null> }`, `null` when there is no such file (or the path is not a valid asset path); at most 100 paths |
| `POST /assets` multipart: `dir`, `files[]` | `skriveri.assets.store` | Upload one or more files into `dir` | `201 { assets: Asset[] }`, in the order sent; nothing is stored unless every file passes |
| `POST /assets/folders` JSON `{ dir, name }` | `skriveri.assets.folders.store` | Create a folder in `dir` | `201 { folder: AssetFolder }` |
| `GET /assets/thumbnail?path=` | `skriveri.assets.thumbnail` | Resolve a JPEG or PNG preview inside 320 × 240 pixels | `{ url: string }` |
| `POST /assets/metadata` JSON `{ path, alt, caption }` | `skriveri.assets.metadata` | Replace both text fields, using an empty string to clear either | `{ asset: Asset }` |
| `POST /assets/move` JSON `{ from, to }` | `skriveri.assets.move` | Rename or move the file and update structured references | `{ asset: Asset }` |
| `GET /assets/references?path=` | `skriveri.assets.references` | Entries, global sets, and terms whose assets fields use an asset | `{ references: AssetReference[] }`: entries sorted by collection then title, then global sets, then terms; works whether or not the file exists |
| `DELETE /assets?path=` | `skriveri.assets.destroy` | Delete an asset | `200 { deleted: string }` (the path) |
| `DELETE /assets/folders?path=` | `skriveri.assets.folders.destroy` | Delete an empty folder | `200 { deleted: string }` (the path) |

- An unknown or invalid `dir` on the page or `browse` is a `404` (`asset_not_found` / `asset_path_invalid` as JSON on `browse`; the page answers the panel's ordinary 404). `dir` missing or `""` is the assets root, which lists as empty until the first upload creates it.
- Uploading into a `dir` that does not exist creates it (an invalid `dir` is refused).
- A file or folder name is one segment: a name with a path separator (`/` or `\`), one that is `.` or `..`, or one that starts with a dot is refused with `422 asset_path_invalid` on `name` (`files.<i>` for uploads), not folded into a safe name. (Browsers send only a file's base name, so this mostly concerns other clients.)
- Other file names are kept but made safe: lowercased; spaces become hyphens; anything but ASCII letters, digits, `-`, `_`, and `.` is dropped (accents are dropped from their letters: `Café Menu.PDF` becomes `cafe-menu.pdf`); a name with nothing left before the extension becomes `file.<ext>`. A name that is taken gets `-2`, `-3`, … before the extension; nothing is ever overwritten. Folder names follow the same rules (a folder name with nothing left is refused, and a taken folder name gets `-2` too, so the response's `folder.name` may differ from the name sent).
- Allowed types are `upload.extensions`. Images, PDFs, audio, and video must also look like what their extension says: an HTML file named `photo.png` is refused.
- Load thumbnail URLs only for visible and nearby images. The thumbnail endpoint requires view permission. A new image at the same path can have a different thumbnail URL. Use the original URL for full previews.
- Editing metadata requires view and upload permissions. Alt text may contain up to 512 Unicode characters and captions up to 4,096. Both fields are required in a save. Sending two empty strings removes the metadata.
- Moving requires view, upload and delete permissions plus permission to edit the affected content. Changing folders also requires folder management permission. Supply a lowercase destination with the original extension. Existing files are never overwritten. Check hard-coded links in Markdown and templates after moving.
- After a change the Assets page reloads its props (an Inertia reload of `/assets?dir=…`).

### Calling the JSON endpoints: CSRF and headers

The panel's routes are in the application's `web` group, so every `POST` and `DELETE` passes the framework's `ValidateCSRFToken` middleware. It lets a request through when the browser's `Sec-Fetch-Site` header is `same-origin` (modern browsers over HTTPS), and otherwise requires the session's CSRF token. `fetch` doesn't send the token by itself, so **send it on every `POST` and `DELETE`**:

- The panel's root view renders `<meta name="csrf-token" content="…">`. Read it **when sending each request** (not once at load), and send it as the `X-CSRF-TOKEN` header.
- (Equivalent alternative, as axios does: the framework also sets an `XSRF-TOKEN` cookie on every response, readable from JavaScript; send `decodeURIComponent` of its value as `X-XSRF-TOKEN`.)

Also send `Accept: application/json`. The JSON endpoints are registered as JSON routes, so even the framework's own refusals there come back as JSON (`{ "message": string }`, without `code`), but the header keeps that true for any client.

```ts
const csrf = () => document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? ''

// Upload: let the browser set the multipart Content-Type (don't set it yourself).
const form = new FormData()
form.append('dir', dir)
for (const file of files) form.append('files[]', file)
await fetch(`${path}/assets`, { method: 'POST', headers: { Accept: 'application/json', 'X-CSRF-TOKEN': csrf() }, body: form })

// Create a folder
await fetch(`${path}/assets/folders`, {
  method: 'POST',
  headers: { Accept: 'application/json', 'Content-Type': 'application/json', 'X-CSRF-TOKEN': csrf() },
  body: JSON.stringify({ dir, name }),
})

// Delete
await fetch(`${path}/assets?path=${encodeURIComponent(p)}`, { method: 'DELETE', headers: { Accept: 'application/json', 'X-CSRF-TOKEN': csrf() } })
```

`path` is the shared prop `skriveri.path`. A `403` with the header `X-CSRF-Error: token-mismatch` means the token didn't match (the session expired, or the user signed in or out in another tab): reload the page.

### Errors

Errors on the JSON endpoints:

```ts
type AssetError = { message: string; code: string; errors?: Record<string, string[]> }
```

| Status | `code` | When | `errors` keys |
| --- | --- | --- | --- |
| 422 | `asset_path_invalid` | A `dir` or `path` that is not a safe relative path (absolute, `..`, `.` segments, backslashes, a segment starting with a dot), a `path` missing, or a folder `name` or file name with a path separator, that is `.` or `..`, that starts with a dot, or (folders) with no letters or digits | `dir`, `path`, `name`, `files.<i>` |
| 422 | `asset_type_not_allowed` | A file whose extension is not allowed, or whose content doesn't match it | `files.<i>` |
| 422 | `invalid_arguments` | An upload with no files | `files` |
| 404 | `asset_not_found` | No such asset, or folder (delete; `browse` with an unknown `dir`) | — |
| 409 | `folder_not_empty` | Deleting a folder that still holds files or folders | — |
| 413 | `asset_too_large` | A file over `max_bytes` | `files.<i>` |
| 403 | `forbidden` | An extension refuses it; the body also has `permission`, such as `upload assets` (see [Forbidden](#forbidden)) | — |
| 503 | `assets_unavailable` | The disk has no public URLs or can't be used | — |

An upload reports every failing file at once, keyed by its index in `files[]`, and stores nothing. The status is `413` when any file is too large, and `422` otherwise; `code` is the first failing file's. For example:

```json
{
  "message": "2 of 3 files can't be uploaded, so nothing was uploaded.",
  "code": "asset_type_not_allowed",
  "errors": {
    "files.0": ["evil.png doesn't look like a PNG image. Upload the original file."],
    "files.2": ["notes.exe is not a type you can upload. Allowed: jpg, jpeg, png, gif, webp, avif, pdf, txt, csv, md, mp3, wav, ogg, m4a, mp4, webm, mov, zip, doc, docx, xls, xlsx, ppt, pptx."]
  }
}
```

```json
{ "message": "The folder \"images\" isn't empty. Delete or move what's in it first.", "code": "folder_not_empty" }
```

Requests the framework refuses before Skriveri's handler runs come back as `{ "message": string }` with no `code`: `413` when the whole request is over the upload route's limit (more than `max_files × max_bytes`, or more files than `max_files`), a `403` with an `X-CSRF-Error: token-mismatch` header for a CSRF mismatch, and the gate's `401`/`403` (see Sign-in in architecture.md). Treat a `413` without a code as "too large", and check `max_bytes` and `max_files` before sending to avoid it.

### Shared prop

```ts
nav: { collections: { handle: string; title: string }[]; assets: { url: string } }   // assets.url is the Assets page's path, such as "/cp/assets"
```

## Taxonomies

A taxonomy (`taxonomies/<handle>.yaml`) groups terms, such as tags. A `terms` field holds term slugs; a term exists while an entry uses it or it has stored data (a title, and the values of the taxonomy's blueprint). Its pages need `view <taxonomy> terms`; creating and saving terms, and renaming them, `edit <taxonomy> terms`; deleting them, `delete <taxonomy> terms`. `edit terms` and `delete terms` cover every taxonomy, and edit and delete imply view. Typing a new term into an entry's `terms` field needs only the entry's own permissions.

The sidebar lists `nav.taxonomies` under "Taxonomies". `can.taxonomies[handle]` says what the user may do with each one they may view.

### Shapes

```ts
type Taxonomy = { handle: string; title: string; route: string | null; blueprint: string | null }  // route: the site's term page, such as "/tags/{slug}"
type TermSummary = {
  slug: string
  title: string             // the stored title, or the slug made readable ("laravel-go" is "Laravel Go")
  count: number             // entries that use the term, of every status and collection
  stored: boolean           // whether it has stored data
  updated_at: string | null // null without stored data
}
type Term = {
  slug: string
  title: string             // as stored: "" when it has none
  display: string           // the title, or the slug made readable
  data: Record<string, unknown>  // the taxonomy blueprint's fields, as Entry.data
  stored: boolean
  count: number
  url: string | null        // the term's page on the site; null without a route
  created_at: string | null
  updated_at: string | null
}
type TermOption = { slug: string; title: string; count?: number; stored?: boolean }
type TermsFieldOptions = {
  taxonomy: { handle: string; title: string; access: 'ok' | 'forbidden' | 'missing' }
  selected: Record<string, TermOption>   // the terms the field holds, by slug, with their titles
}
```

`access` is `forbidden` when the user lacks `view <taxonomy> terms`: `selected` then has each slug made readable, and the field offers no suggestions (typing a term still adds it). `missing` means there is no such taxonomy.

### Routes

| Method and path | Name | Page or response | Props or body |
| --- | --- | --- | --- |
| `GET /taxonomies/{taxonomy}` | `skriveri.terms.index` | `Taxonomies/Index` | `taxonomy`, `terms: TermSummary[]`, `filters: { search: string; sort: 'title' \| 'slug' \| 'count'; direction: 'asc' \| 'desc' }`, `pagination` (50 a page) |
| `GET /taxonomies/{taxonomy}/terms/create` | `skriveri.terms.create` | `Terms/Edit` | `taxonomy`, `blueprint`, `term: null`, `entries: []`, `options`, `kept_sets: []` |
| `POST /taxonomies/{taxonomy}` | `skriveri.terms.store` | redirect to the term's page | `{ slug: string; title: string; data: Record<string, unknown> }` |
| `GET /taxonomies/{taxonomy}/{term}` | `skriveri.terms.edit` | `Terms/Edit` | `taxonomy`, `blueprint`, `term: Term`, `live_version: string` (see [Protecting live edits](#protecting-live-edits); `""` on the create page), `entries: (EntryOption & { collection: string })[]` (the first 10 that use it, of the collections the user may view), `options`, `kept_sets: KeptSet[]` |
| `PUT /taxonomies/{taxonomy}/{term}` | `skriveri.terms.update` | redirect to the term's page | `{ version: string; title: string; data: Record<string, unknown> }` |
| `POST /taxonomies/{taxonomy}/{term}/rename` | `skriveri.terms.rename` | redirect to the renamed term's page | `{ slug: string; merge?: boolean }` |
| `DELETE /taxonomies/{taxonomy}/{term}` | `skriveri.terms.destroy` | redirect to the index | |
| `GET /taxonomies/{taxonomy}/terms/search?q=&limit=` | `skriveri.terms.search` (JSON) | `{ terms: TermOption[]; has_more: boolean }` | |

- `{term}` is the term's slug. Creating lives under `terms/`, one segment deeper than a term, so every slug, even `create` or `search`, has a page.
- The index reads `search`, `sort`, `direction`, and `page` from the query string; an unknown sort is `title`, an unknown direction `asc`.
- A failed save redirects back with errors keyed `slug` (create only), `version_conflict` (update only: the term changed since its page was read), `title`, or `data.<value path>` (see [Errors of nested fields](#errors-of-nested-fields)), worded for people. Creating a slug that already has stored data is refused with an error on `slug`; a slug entries use but without data gets the data.
- Rename replaces the slug in every entry that uses it and moves the stored data. An invalid slug is an error on `slug` that suggests a valid one. A slug another term has already is an error on `slug` and `merge`; sending `merge: true` makes the two one term, which keeps the existing term's data. The flash says how many entries changed.
- Delete removes the term from every entry that uses it, then deletes its data; the flash says how many entries changed. The page's confirmation states that count first.
- `search` lists terms whose title or slug contains `q`, ignoring case, the most used first, then by title. `limit` is 10 unless given, from 1 to 50.
- A term that is neither stored nor used is `404`, as is an unknown taxonomy for a user who may view all of them. Without `view <taxonomy> terms` the pages answer `403` (see [Forbidden](#forbidden)) whether or not the taxonomy exists.

The search endpoint's errors are `{ message, code, errors? }`:

| Status | `code` | When | `errors` keys |
| --- | --- | --- | --- |
| 404 | `taxonomy_not_found` | No such taxonomy | — |
| 403 | `forbidden` | No `view <taxonomy> terms` | — |
| 422 | `invalid_arguments` | `limit` not a whole number from 1 to 50 | `limit` |

### The terms field

A tag combobox: the terms as chips showing their titles, each with a remove button, and a text input with a suggestion list (the WAI-ARIA combobox pattern). Suggestions come from `search`. Matching terms come first, the most used first, so Enter reuses one; the last row offers whatever is typed as a new term ("Add new term"), unless it names a suggestion or a term already added. Enter adds the highlighted row, or the typed text; a comma ends a term; Backspace in the empty input removes the last chip; Escape closes the list. Typed text becomes a slug as the server's `content.Slugify` makes one ("Laravel Go" is `laravel-go`), and the server slugifies whatever it is sent the same way.

## Forms

A form (`forms/<handle>.yaml`, a file whichever storage driver is in use) collects submissions from the public site, stores them (unless `store: false`), and sends them on through **connections** to connectors (email, webhooks, and what an application adds). The panel lists forms and their submissions, and has three tools for configuring one: the **builder** (fields and sections), **Connect** (connections), and **Settings**. Every capability here is in the service layer the console and the agent tools use as well; the pages only present it.

What the user may do is asked of the installed extensions, as for the rest of the panel (see [Extensions](extensions.md#abilities)):

| Page or action | Needs |
| --- | --- |
| The list of forms; a form's submissions and submission pages; the export | `view <form> submissions` (a form without it is left out of the list, `nav.forms`, and `can.forms`) |
| Marking as spam or not spam; fake submissions | `edit <form> submissions` |
| Deleting submissions (one, bulk, fake ones) | `delete <form> submissions` |
| The builder, Connect, Settings, deleting the form | `configure <form> forms`, and `view` to reach the form |
| Creating a form | `create forms` |
| Deleting a form together with its submissions (`with_submissions`) | `configure` and `delete <form> submissions` |

Without an `Authorizer`, everyone may do everything. A refused page request answers the `Forbidden` page, a refused JSON request `{ message, code: 'forbidden', permission }` (see [Forbidden](#forbidden)); `permission` is the extension's words for what is missing.

### Shared props and the dashboard

```ts
nav.navigation: boolean // can create or view a menu in this site
nav.forms: { handle: string; title: string }[]      // the forms the user may view; always present, [] without forms
can.forms: {                                         // inside the shared `can`, so only with an Authorizer
  create: boolean                                    // may create forms
  forms: Record<string, FormCan>                     // only the forms the user may view, by handle
}
```

The sidebar lists `nav.forms` under "Forms", each linking to `GET /forms/{handle}`, and a link to `GET /forms`. `can.forms.forms` is keyed by handle inside a `forms` object, and `create` beside it, so that a form handled `create` cannot collide with the flag.

The Dashboard's props gain `forms: DashboardForm[]` (the forms the user may view; `[]` when none or when they can't be read, so the dashboard still renders):

```ts
type DashboardForm = { handle: string; title: string; count: number; latest: string | null }
// count: submitted (not spam) submissions in the site the panel is working in; latest: when the newest arrived, RFC 3339 UTC, null for none
```

**The page prop `permissions`, not `can`.** Inertia lets a page's props replace shared props of the same name, so a form page cannot send its own `can`. Every form page sends what the user may do *with this form* as `permissions` (a `FormCan`), and the shared `can` (with `can.forms`) stays as it is.

### Shapes

```ts
type FormSummary = { handle: string; title: string; stores: boolean }   // title: the form's title, or its handle made readable; stores: false for `store: false`
type FormCan = { view: boolean; edit: boolean; delete: boolean; configure: boolean }
// view/edit/delete: the form's submissions (see the table above); configure: builder, Connect, Settings, delete the form

type SubmissionStatus = 'submitted' | 'spam'

type SubmissionRow = {
  id: string                       // a ULID
  created_at: string               // RFC 3339, UTC
  status: SubmissionStatus
  fake: boolean                    // made by "Make a fake submission", not by a visitor
  site: string                     // the site the submission came to; "" without several sites
  values: Record<string, string>   // one entry per column of the page, already worded for people (the field type's display text), one line, cut at 200 characters with an ellipsis
}

type SubmissionDetail = {
  id: string
  status: SubmissionStatus
  fake: boolean
  site: string
  created_at: string
  finalized_at: string | null      // when it was finalized (its uploads moved, its connections started); null while it is not
  sections: { display: string; instructions: string; fields: SubmissionField[] }[]  // the form's sections in order; a section with no field to show is left out; "" for a section without display
  unknown: { handle: string; value: unknown; display: string }[]  // stored answers the form has no field for any more, by handle
}
type SubmissionField = {
  handle: string
  label: string                    // the field's display, or its handle made readable
  type: string
  value: unknown                   // as stored
  display: string                  // the value worded for people; "" when empty
  files?: SubmissionFile[]         // only for `upload` fields
}
type SubmissionFile = { name: string; size: number; type: string; path: string | null; url: string | null; kept: boolean }
// kept: the file was moved into the assets (path, and url when the disk has one); otherwise only its name, size and type are known (path and url null)

type Operator = { value: string; label: string; takes_value: boolean; takes_list: boolean }
// value: 'equals' | 'not' | 'contains' | 'not_contains' | 'empty' | 'not_empty' | 'greater_than' | 'less_than' | 'one_of'
// takes_value: false for empty and not_empty; takes_list: true for one_of (the value is an array)
type Conditions = { match?: 'all' | 'any'; rules: { field: string; is: string; value?: unknown }[] }   // match defaults to 'all'
type FormFieldInfo = { handle: string; label: string; type: string; email: boolean; options?: { value: string; label: string }[] }
// a form's input fields (not layout), in order; options only for a field with choices

type ConnectorInfo = { handle: string; title: string; description: string; configured: boolean; hint: string | null }
// configured: false when the connector isn't ready (a missing key); hint says what to set
type Connection = { id: string; enabled: boolean; if: Conditions | null; settings: Record<string, unknown> }
// settings: the connector's own settings, as Entry.data is for a blueprint: values in the panel's shapes (see "Field config")
```

`Field`, the panel's field shape (`handle`, `type`, `display`, `instructions`, `required`, `config`; see [Shapes](#shapes)), is also used by connector settings and by form settings that extensions add. Those fields may have a type the panel doesn't know, which an extension registered: such a field arrives with its `type` and `config` as stored, and the page shows it as a plain text input (`text`), a switch (`toggle`), or a number input (`integer`) only when it is one of those, and otherwise as read-only text saying that the field can't be edited here.

### Routes

All paths are under the panel's path. Names are `skriveri.` + the name below. `{form}` is the form's handle, `{submission}` a submission's ID, `{connector}` a connector's handle. A form, submission, or connector that doesn't exist is `404` (the not-found page, or for the JSON endpoints a body with a `code`, see Errors below). A request from an Inertia visit sends `X-Inertia`; the other kind is a JSON client.

| Method and path | Name | Page, or response |
| --- | --- | --- |
| `GET /forms` | `forms.index` | `Forms/Index` |
| `POST /forms` | `forms.store` | redirect to the builder |
| `GET /forms/{form}` | `forms.submissions` | `Forms/Submissions` |
| `DELETE /forms/{form}` | `forms.destroy` | redirect to `/forms` (JSON: `{ deleted, redirect }`) |
| `GET /forms/{form}/submissions/{submission}` | `forms.submission` | `Forms/Submission` |
| `PUT /forms/{form}/submissions/{submission}` | `forms.submission.update` | redirect back |
| `DELETE /forms/{form}/submissions/{submission}` | `forms.submission.destroy` | redirect to the submissions page |
| `POST /forms/{form}/submissions/delete` | `forms.submissions.delete` | JSON `BulkResult` |
| `POST /forms/{form}/submissions/spam` | `forms.submissions.spam` | JSON `BulkResult` |
| `POST /forms/{form}/submissions/not-spam` | `forms.submissions.not_spam` | JSON `BulkResult` |
| `GET /forms/{form}/export` | `forms.export` | a file download |
| `POST /forms/{form}/fake` | `forms.fake.store` | redirect back (JSON: `201 { submission: SubmissionRow }`) |
| `DELETE /forms/{form}/fake` | `forms.fake.destroy` | redirect back (JSON: `{ deleted: number }`) |
| `GET /forms/{form}/build` | `forms.build` | `Forms/Builder` |
| `PUT /forms/{form}/build` | `forms.build.update` | redirect back |
| `GET /forms/{form}/connect` | `forms.connect` | `Forms/Connect` |
| `GET /forms/{form}/connect/{connector}` | `forms.connector` | `Forms/Connector` |
| `PUT /forms/{form}/connect/{connector}` | `forms.connector.update` | redirect back |
| `GET /forms/{form}/settings` | `forms.settings` | `Forms/Settings` |
| `PUT /forms/{form}/settings` | `forms.settings.update` | redirect back |

The bulk and export endpoints are registered as JSON routes (the framework's own refusals there, such as a CSRF mismatch's `403`, come back as `{ "message": string }`); send the headers and CSRF token described under [Calling the JSON endpoints](#calling-the-json-endpoints-csrf-and-headers). Everything else is an Inertia page or an Inertia visit: send the body of a `POST`, `PUT`, or `DELETE` as JSON with `Content-Type: application/json` through the Inertia router (`router.post(url, data)`); a successful change redirects (`303`) back to the page it was sent from, with a `success` flash, and a failure redirects back with `errors` (see Errors). "Back" is the page the request came from (`Referer`); a request with no referrer goes to the form's submissions page (fake submissions, marking as spam), the builder, the connector, or the settings page, as the route's page.

The same Inertia routes answer a JSON client (`Accept: application/json`, no `X-Inertia`) with `422 { message, errors }` for validation errors (`errors: Record<string, string[]>`, the keys below), `403`/`404` as above, and for the two cases noted in the table the JSON bodies given there. Pages use the Inertia forms; JSON clients are for scripts.

#### The list: `Forms/Index`

```ts
{
  forms: (FormSummary & { count: number; spam: number; latest: string | null; can: FormCan })[]   // the forms the user may view, ordered by handle; count: submitted submissions; spam: spam submissions; both for the site the panel works in; latest: the newest submitted one's time, RFC 3339 UTC, or null
  permissions: { create: boolean }                  // the form of the "New form" button
}
```

"New form" asks for a title and a handle and sends `POST /forms` with `{ title: string; handle: string }`. Suggest the handle while the user types the title: lower-case the title, replace each run of characters other than letters and digits with `-`, trim `-` from both ends, and cut at 64 characters; stop suggesting once the user edits the handle. On success the form exists with no fields and the response redirects to its builder with the flash "Created the form “<title>”. Add its first fields." It never replaces a form. Errors: `title` ("Enter a title."), `handle` ("Enter a handle, such as contact.", "Use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, up to 64 characters.", or "A form with this handle already exists. Choose another."). Needs `create forms`.

#### The submissions: `Forms/Submissions`

`GET /forms/{form}?status=submitted|spam&page=&all_sites=1`. An unknown `status` is `submitted`; `page` below 1 is 1; `all_sites` counts only when `all_sites_available` is true. 25 submissions a page, newest first.

```ts
{
  form: FormSummary
  permissions: FormCan
  columns: { handle: string; label: string; type: string }[]      // the form's first three input fields, in order; none for a form with no input fields
  submissions: SubmissionRow[]                                    // the page's rows; their values keys are the columns' handles
  filters: { status: SubmissionStatus; all_sites: boolean }
  pagination: { page: number; per_page: number; total: number }   // total of this status
  counts: { submitted: number; spam: number }                     // for the tabs "Submissions" and "Spam"
  all_sites_available: boolean                                    // an extension scopes content to sites (Pro); offer the "All sites" switch only then
  export: {
    url: string                                                   // "/cp/forms/contact/export"
    formats: { handle: string; title: string; extension: string }[]  // [{ handle: 'csv', title: 'CSV', extension: 'csv' }, { handle: 'json', ... }, and what an application registers]
    columns: { handle: string; label: string }[]                  // every column an export may have, in order: id, date, then each field
  }
  fake: { available: boolean; count: number }                     // available: only where APP_ENV is local and the user may edit submissions; count: the form's fake submissions in the current site
  embed: string                                                   // the template line that shows the form on a page: {{template "skriveri::form" (skriveriForm "contact")}}
}
```

The table shows a checkbox, "Received" (`created_at`, with the date and time in the browser's locale), the columns, and a "Fake" badge for `fake`. A row opens `GET /forms/{form}/submissions/{id}`. A form with `stores: false` has no submissions to list: the page says so and shows `embed`, and the other tabs still work. The bulk actions work on the checked rows of the page (at most 100); the toolbar offers "Mark as spam" on the Submissions tab, "Not spam" on the Spam tab, and "Delete", each only when `permissions` allows (`edit` for spam and not spam, `delete` for delete). After a bulk call, reload the page's props (`router.reload()`). Export is a link to `export.url` built as below, opened by navigation, so the browser downloads the file.

**Bulk endpoints**: `POST /forms/{form}/submissions/delete`, `/spam`, `/not-spam` with `{ ids: string[] }`:

```ts
type BulkResult = {
  results: { id: string; ok: boolean; code?: 'submission_not_found' | 'forbidden' | 'failed'; message?: string }[]  // one per distinct id, in order; code and message only when ok is false
  succeeded: number
  failed: number
  message: string      // for a toast: "Deleted 2 submissions." / "Marked 1 submission as spam. 1 submission couldn't be changed." / "Couldn't delete any of the 2 submissions."
}
```

The call answers `200` even when some or every id failed: look at `results`. An empty list, or more than 100 distinct ids, is `422 { message, code: 'invalid_arguments', errors: { ids: [message] } }` and nothing changes. A user without the right gets `403` for the whole call; an id that does not exist, or belongs to another form, is a failed result with `code: 'submission_not_found'`. Marking a spam submission as spam again, or deleting twice, is not an error.

**Export**: `GET {export.url}?format=csv&status=submitted&columns[]=id&columns[]=date&columns[]=name&all_sites=1`. Every parameter is optional: `format` is `csv` (a handle from `export.formats`), `status` is `submitted` (or `spam`), `columns[]` repeats and defaults to every column, in the order given; `all_sites` as on the page. The answer is the file, streamed, with `Content-Disposition: attachment; filename="<form>[-spam]-<YYYY-MM-DD>.<extension>"` (the date by the application's clock, UTC) and the format's `Content-Type` (`text/csv; charset=utf-8` for CSV, `application/json` for JSON). A bad option is `422 { message, code: 'invalid_arguments', errors: { format?: string[]; columns?: string[]; status?: string[] } }` before anything is sent. It needs `view <form> submissions`.

**Fake submissions** (for trying a form out): `POST /forms/{form}/fake` with `{ workflows?: boolean }` makes a submission with made-up answers; `workflows: true` also sends it through the form's connections (they really run, such as an email), otherwise it is only stored. `DELETE /forms/{form}/fake` deletes every fake submission of the form in the current site. Both need `edit <form> submissions` (the delete, `delete`) and refuse outside the `local` environment: an Inertia visit gets an `error` flash ("Fake submissions are for trying out a form on your own computer, so this site doesn't make them. Submit the form itself instead.") and redirects back, a JSON client `403 { message, code: 'fake_submissions_local_only' }`. Show the buttons only when `fake.available`. On a form that does not store, a fake submission is only sent on, and the flash says so.

#### One submission: `Forms/Submission`

```ts
{ form: FormSummary; permissions: FormCan; submission: SubmissionDetail }
```

Fields that a condition hid when it was submitted are left out. An `upload` field shows each file's `name` and `size`; a `kept` file links to its `url` (when null, show the name without a link). `unknown` is shown under "Answers to fields no longer in the form". Actions: `PUT /forms/{form}/submissions/{submission}` with `{ spam: boolean }` (marks it as spam or not; error `spam` "Say whether the submission is spam."; flash "Marked as spam. It no longer counts as a submission and is deleted after a while." or "Marked as not spam."; needs `edit`) and `DELETE …` (flash "Submission deleted.", redirect to the submissions page; needs `delete`; confirm first). Back links to `GET /forms/{form}?status=<the submission's status>`.

#### The builder: `Forms/Builder`

```ts
{
  form: FormSummary
  permissions: FormCan
  definition: FormDefinition
  types: FieldType[]               // every registered form field type, in palette order
  groups: string[]                 // the palette's groups in order: Layout, Text, Choices, Ratings, Contact, Numbers and dates, Files, and Other when an application registered types of its own
  operators: Operator[]            // for conditions
  dictionaries: string[]           // names a `dictionary` field may use: countries, currencies, timezones
  reserved_handles: string[]       // handles no field may have: _token, _form, id, date, and the form's honeypot name (when it has one)
  submission_count: number         // the form's submissions of any status in every site: a warning that removing a field hides its answers from the table
}
```

```ts
type FormDefinition = { submit_label: string; sections: FormSection[] }
type FormSection = { display?: string; instructions?: string; if?: Conditions; fields: FormFieldDef[] }
type FormFieldDef = {
  handle: string
  type: string
  display?: string                 // the label; omitted when empty
  instructions?: string
  required?: boolean               // omitted when false
  config?: Record<string, unknown> // omitted when empty
  if?: Conditions                  // show the field only when met
  fields?: FormFieldDef[]          // a `group`'s fields (groups don't nest)
}
```

`definition` is the form's YAML as JSON, with the same keys and the same omissions: a key that is not there is not written. The builder must send back everything it received that it does not edit, unchanged (unknown keys inside a field's `config`, such as one an application's field type reads, included): a form that is opened and saved without edits is written byte for byte as it was. A form file written with the shorthand `fields:` arrives as one section without `display`. Sections that have no `display` and no `if` are written back as they are.

```ts
type FieldType = {
  name: string                     // 'text', 'select', ...; what `type` holds
  label: string                    // 'Short answer'
  description: string
  group: string                    // one of `groups`
  input: boolean                   // true: the visitor answers it; false: layout (heading, paragraph, banner, spacer, group), which takes no answer, so it cannot be required or be the field of a condition's rule
  config_fields: Field[]           // the settings to edit, in the panel's field shape
  defaults: { display: string; config: Record<string, unknown> }   // what a newly added field starts with: display, and config (with the options of a choice field, such as two options)
}
```

`config_fields` use the panel's field types for the settings (`text`, `textarea`, `integer`, `toggle`, `select`) and three that only the builder has, each with the `config` it needs:

| `type` of a config field | Edits | Shape of the value in `config` |
| --- | --- | --- |
| `options` | the choices of a select, radio, checkboxes, image choice, or ranking field | `{ value: string; label?: string; image?: string }[]`; `image` (an asset path) only when the setting's own `config.image` is `true`. Values must be unique, and at least one option is needed. A new option's value is suggested from its label (as for the handle) |
| `list` | a list of words (an upload's `extensions`) | `string[]` |
| `number` | a number that may have decimals (`min`, `max` of a number or currency field) | a JSON number; leave the key out when empty |

Every input type gets, after its own settings, `placeholder` and `autocomplete` (for the types that have them) and `width` (a `select` of `full` | `half`). An empty setting is left out of `config` rather than written as `""`, `null`, or `[]`. A `dictionary` field's `dictionary` setting is a `select` whose options are `dictionaries`. A type an application registered appears in the group `Other` with no settings of its own (`config_fields` holds only `width` when it takes an answer) and `defaults.display` set to its label: the builder offers it, and its fields keep whatever `config` they already have.

A field's `handle` is suggested from its label as for forms (lower-case, runs of other characters become `_` here: `Your name` is `your_name`) and must be unique across the whole form, groups included; `reserved_handles` are refused. A condition on a field or section may use only input fields above it (earlier in the document, in any section); offer `Operator`s from `operators`, and for `one_of` an array value.

**Saving**: `PUT /forms/{form}/build` with `{ submit_label?: string; sections: FormSection[] }` (the `definition` shape). Only the sections and the submit label are saved; the form's settings, connections, and config stay as they are. An unknown key at the top level is `400`. On success: flash "Form saved.", redirect back. Saving a field the form's connections depend on (a connection's condition names it) is refused with an error on `form`.

**Error keys of the builder.** The server checks the whole definition and reports every problem at once, keyed by where it is, with messages worded for people (an Inertia visit gets the first message of each key in `errors`; a JSON client all of them):

| Key | Problem |
| --- | --- |
| `fields.<handle>` | A problem of the field whose handle is `<handle>` as it was sent: an invalid handle, a reserved handle, the honeypot's name, a handle used twice (reported once, under that handle), an unknown or missing type, a required layout field, and anything else about the field itself |
| `fields.<handle>.config` | A problem of the field's `config` (a bad option list, a minimum above a maximum, a missing option) |
| `fields.<handle>.if` | A problem of the field's condition (no rules, a rule on a later or unknown field, a rule without a value, an unknown operator) |
| `sections.<i>.if` | A problem of the condition of the section at zero-based index `i` |
| `sections.<i>` | Any other problem of that section |
| `form` | Something no field can show: a field with **no handle** (the message says its position, "Field 2 of a section or group can't be saved: …"), a connection that no longer fits the form (the message names the connector and the connection's number, and says to change it on the Connect tab), and anything the mapping below doesn't recognize, with the server's own words |

`<handle>` is the handle exactly as typed, which can contain spaces and dots while it is invalid: match errors by building the key from the field's own handle (`fields.${field.handle}`, then `.config` and `.if`) rather than by splitting a key at dots. Show `form` errors in a banner above the fields, and `sections.<i>…` under the section. The mapping works from the problem texts the content package reports, and covers these problems; any other text lands under `form` unchanged, so no error is ever lost, but it may be worded for developers.

#### Connect: `Forms/Connect`

```ts
{
  form: FormSummary
  permissions: FormCan
  connectors: (ConnectorInfo & { count: number })[]       // every registered connector; count: the form's connections with it
  orphans: { handle: string; count: number }[]            // connections to a connector that is not registered (a removed package): they are kept in the file; say so, and that they do nothing
}
```

Each connector is a card with its title, description, `count` connections ("No connections yet"), a `hint` when not `configured` (the connector can be set up but won't send until the hint is followed), and a link to `GET /forms/{form}/connect/{handle}`.

#### One connector: `Forms/Connector`

```ts
{
  form: FormSummary
  permissions: FormCan
  connector: ConnectorInfo
  fields: Field[]                  // the connector's settings, in the panel's field shape (what each connection of it has)
  connections: Connection[]        // the form's, in order
  form_fields: FormFieldInfo[]     // for conditions and for settings that name a field (such as "reply-to")
  operators: Operator[]
}
```

Every connection has: `enabled` (a switch), `if` (an optional condition, as in the builder, over `form_fields`), and the connector's `fields`. The page edits the whole list: add, remove, reorder, then save with `PUT /forms/{form}/connect/{connector}`:

```ts
{ connections: { id?: string; enabled?: boolean; if?: Conditions | null; ...settings }[] }   // settings sit beside id, enabled, and if, flat: { id, enabled, if, to: [...], subject: '...' }
```

This replaces the connector's whole list and leaves every other connector's connections as stored (so the settings of `Connection.settings` go back flat). A connection with no `id` gets one; send back the `id` of existing ones, which the log of deliveries refers to. `enabled` defaults to `true`. An empty setting (`""`, `null`, `[]`, `{}`) is left out of the file. An empty `connections` list removes the connector from the form. Flash: "<Connector title> connections saved." Errors are keyed by the connection's zero-based index in the list sent:

| Key | Problem |
| --- | --- |
| `connections.<i>.<field>` | The connector's check of a setting (`<field>` is a handle of `fields`: required, too long, not an email address, ...), worded for people |
| `connections.<i>.if` | The condition (no rules, a field the form has not, an operator it doesn't know) |
| `connections.<i>.id` | An id used twice, or not valid (letters, digits, `_` and `-`, up to 64) |
| `connections.<i>.enabled` | Not true or false |
| `connections.<i>.form` | A problem of the connection as a whole that is not one setting |
| `form` | A problem of the form that the save found, not in this connector's list |

The server checks every connection and reports all problems at once. A connector that is not registered is `404`.

#### Settings: `Forms/Settings`

```ts
{
  form: FormSummary
  permissions: FormCan
  settings: {
    title: string
    submit_label: string           // as stored, "" when the form uses the default
    store: boolean
    retention_days: number         // 0: keep until deleted
    success: string                // as stored, "" for the default
    redirect: string               // "" for back to the page
    honeypot: string               // the hidden input's name; "" turns the spam trap off
    honeypot_behavior: 'ignore' | 'spam'
    access: {
      close_at: string | null      // RFC 3339, UTC
      limit: number                // 0 for no limit
      limit_period: 'total' | 'day' | 'week' | 'month'
      require_login: boolean
      closed_message: string
      login_message: string
    }
  }
  defaults: { submit_label: string; success: string; honeypot: string; honeypot_behavior: 'ignore'; limit_period: 'total' }   // show them as placeholders for empty values: "Submit", "Thanks. Your submission has been received.", "fax_number"
  sections: { display: string; fields: Field[] }[]        // settings that extensions add to forms (CRM list, a webhook secret, ...), grouped; [] without extensions
  config: Record<string, unknown>                          // their values by handle, in the panel's shapes
  submission_count: number
  delete_url: string               // "/cp/forms/contact": DELETE here to delete the form
}
```

Sections and fields, in this order: "Form" (`title`, `submit_label`, `success`, `redirect`), "Submissions" (`store`, `retention_days`), "Spam trap" (`honeypot`, `honeypot_behavior`), "Access" (`access.*`), then each of `sections`. `honeypot_behavior: 'spam'` keeps a caught submission as spam and needs `store: true`.

`PUT /forms/{form}/settings` takes any of these keys, in the shape of `settings` (`config` as an object of the extension fields' values); **a key that is left out keeps its stored value**, and the form's fields and connections are never touched. `access`, when sent, replaces the whole of `access`: send all of its keys. Values equal to the default are written as absent (`store: true`, `honeypot` equal to the default name, `honeypot_behavior: 'ignore'`, `limit_period: 'total'`, an empty `config`), and `config` values the user emptied are left out. `access.close_at` is RFC 3339 (the page converts from the browser's local time); `retention_days` and `access.limit` are whole numbers. Flash "Settings saved." Error keys, worded for people:

| Key | Problem |
| --- | --- |
| `retention_days` | Not a whole number of days from 0 |
| `redirect` | Not a local path starting with a single `/` |
| `honeypot` | Not a valid handle, or the name of one of the form's fields |
| `honeypot_behavior` | Not ignore or spam, or spam without `store` (the message says to turn "Keep submissions" on) |
| `access.limit`, `access.limit_period`, `access.close_at` | Not a whole number from 0, not one of total/day/week/month, not a valid date and time |
| `config.<field handle>` | The extension field's own check |
| `form` | Anything else about the form, with the server's words |

**Deleting the form** (`DELETE /forms/{form}` with `{ with_submissions?: boolean }`, from the "Delete form" button, behind a confirmation): a form with no submissions is deleted at once. One with submissions is **not**: the answer is, to an Inertia visit, an error on `with_submissions` (a message with the count), and to a JSON client `409 { message, code: 'form_has_submissions', submissions: number }`. The page therefore asks first, naming `submission_count` ("This deletes the form and its 12 submissions"), and sends `with_submissions: true` once the user confirms. That also needs `delete <form> submissions`. Success flashes "Deleted the form “<title>”." and redirects to `GET /forms`. The form's connections go with it; what a connector already sent stays where it went.

### Errors

Page routes answer `404` for an unknown form, submission, or connector, and the `Forbidden` page for a refusal. Validation errors are the Inertia `errors` prop (the first message of each key) after a redirect back, with the keys given for each route above. The JSON endpoints (bulk, export, and the fake submissions and form delete when sent as JSON) answer:

```ts
type FormJsonError = { message: string; code: string; errors?: Record<string, string[]> }
```

| Status | `code` | When | `errors` keys |
| --- | --- | --- | --- |
| 404 | `form_not_found` | No such form (bulk and export endpoints only; every other route answers the plain `404` page or an empty `404`) | — |
| 404 | `submission_not_found` | No such submission (bulk calls report it per id instead; shown here for scripts that read one) | — |
| 403 | `forbidden` | An extension refuses it; the body also has `permission` | — |
| 403 | `fake_submissions_local_only` | Fake submissions outside `local` | — |
| 409 | `form_has_submissions` | Deleting a form with submissions without `with_submissions`; the body also has `submissions: number` | — |
| 422 | `invalid_arguments` | A bad bulk list or export option | `ids`, `format`, `columns`, `status` |
| 400 | `invalid_arguments` | A body that is not a JSON object of the right shape | — |

Every form page is built through the panel's `PanelPager` like the others (see [Props extensions send](#props-extensions-send)), so an extension's page props arrive on them too.

### Component names

The Go side exports the names as constants: `Forms/Index`, `Forms/Submissions`, `Forms/Submission`, `Forms/Builder`, `Forms/Connect`, `Forms/Connector`, `Forms/Settings`. The pages live at `resources/js/pages/Forms/<Name>.tsx`.

## Props extensions send

The panel renders a set of generic props that an extension (see [Extensions](extensions.md)) may send through `PanelSharer` and `PanelPager`. Without an extension that sends them, none is sent, and every page is as described above. [Skriveri Pro](extensions.md#skriveri-pro)'s several sites use all of them; what Pro sends is described in Pro's docs.

### The switcher (shared)

```ts
type SwitcherOption = { value: string; title: string; detail?: string; url: string }  // url: the page to visit to switch to it
switcher?: { label: string; current: string; options: SwitcherOption[] }               // label names the contexts, such as "Site"
```

The sidebar shows a select of the options, marking `current`, and visits an option's `url` when it is chosen; with one option, it shows that option's title instead. The extension decides what a context is, how the panel remembers it, and what `nav` lists in it. `Entries/Edit` shows the current option's title (and detail) as a badge beside the entry's status.

### Entries

```ts
versions?: {
  title: string  // the panel's heading, such as "Localisations"
  items: { key: string; title: string; detail?: string; note?: string; status: 'draft' | 'published'; current: boolean; url: string }[]
  create?: { url: string; field: string; options: { value: string; label: string }[]; confirm?: string }
}
live_url?: string | null  // where the entry is on the public site; null for nowhere
```

`Entries/Edit` lists `versions.items` in a side panel, each linking to its `url` (the entry the page edits marked current), and for each of `create.options` a button that POSTs `{[create.field]: value}` to `create.url` as JSON; `confirm` is asked first when the form has unsaved changes. The route behind `create.url` is the extension's (`PanelRoutes`). A published entry's page links to it on the public site at its collection's route; `live_url`, when sent, is the link instead (null for none), such as a route under a site's prefix.

`Entry` may also have keys an `EntryPresenter` adds on the panel (`SurfacePanel`); the panel ignores those it doesn't know.

### Globals

```ts
fallback?: { from: string; here: string; inherited: string[]; defaults: Record<string, unknown> }
readonly_reason?: string
details?: { label: string; value: string }[]
```

With `fallback`, `values` holds the page's own values with `defaults` filling in the `inherited` fields. The page shows an inherited field disabled, marked "Inherited from <from>", with an Override button; an overridden one has a button to use the value from `from` again. A save sends only the overridden fields, so a field left out inherits. With `readonly_reason`, the form is read-only and says why. `details` adds rows to the page's details, such as the context the values are in.

## Navigation

- `GET /navigation` renders `Navigation/Index` with `menus: {handle, title, can_edit, can_delete}[]` and `can_create`. Only viewable menus in the active site appear.
- `GET /navigation/create` and `GET /navigation/{handle}/edit` render `Navigation/Edit` with `menu: {handle, title, items}`, `live_version` (`""` while creating), `creating`, `can_edit`, `can_delete` and `entries: {id, title, collection, slug}[]`. `entries` holds only the entries the menu already links to, so the page does not grow with the content; the picker searches the viewable collections (`nav.collections`) with the `entries/search` endpoint.
- `POST /navigation` creates a menu. `PUT /navigation/{handle}` replaces one without changing its handle, and also takes the page's `live_version` as `version` (see [Protecting live edits](#protecting-live-edits)); a stale or missing one is a `version_conflict`. Both take the complete menu as JSON, with an array of items even when empty. An item has `entry` (ID) or `url`, a `label` (required for URLs), optional object `data` and optional nested `children`. Validation uses `handle`, `title` and `items`. Redirect to edit after saving when visible.
- `DELETE /navigation/{handle}` deletes the menu and returns to its index. Entry content is unchanged.

## Page trees

An enabled collection includes `tree: true` in its collection props. The entries index links to `GET /collections/{collection}/tree`, which renders `PageTrees/Edit`. The page receives `collection`, `can_edit`, `live_version` and ordered `items`. Each item contains `entry` (ID), `title`, `slug`, `status`, `scheduled` and `children`. Flat collections return 404.

`PUT /collections/{collection}/tree` accepts `version`, the page's `live_version` (see [Protecting live edits](#protecting-live-edits)), and a complete `items` array. Send only `entry` and recursive `children` on each row. A stale or missing version is a `version_conflict`; the page keeps the editor's order and offers it, or the newer tree, to save on the newer version, with pages that are gone left out and new ones placed last at the top level. The site and collection come from the request context and URL. A successful save redirects to the editor. Validation errors appear under `items`. Removing a page's last parent reference places it at the root. Moving a row carries all its descendants.

## Working copies and publication

On a published entry, `Entries/Edit` keeps `entry` as the live snapshot. Editors with access to working copies also receive this prop.

```ts
type WorkingCopy = {
  version: string
  entry: Entry | null
  publish_at: string | null
  stale: boolean
  can_publish: boolean
}
```

The optional `working_copy` prop starts with a version for the live snapshot and a null entry. When a copy exists, initialize the form from `working_copy.entry`. Relationship options and kept sets describe that copy. A stale copy was based on a different live snapshot. If the entry was unpublished, its stale copy stays visible for discard. Attempting to delete an entry with a working copy redirects to its edit page with a flash error. When a save fails with a `working_copy` conflict, the response carries fresh props, and the cause decides what they hold. If the copy itself changed (saved, published or discarded by someone else), `working_copy` has a new `version` and `entry`: keep the form's values, compare them with the new copy against the version the form started from, and let the editor combine them, as the panel does, then send the new `version`. If the live entry changed under an unchanged copy, `working_copy` keeps its `version` and comes back with `stale: true`: keep the form's values, stop offering a save (it can only fail again), and offer the discard with that `version`, as the panel does. Never reload and drop the form.

All three requests use POST under `/collections/{collection}/{entry}/working-copy`. Always send the opaque version received with the form, including on the first save.

| Suffix | Payload | Result |
| --- | --- | --- |
| none | Entry fields with status `published`, plus `version` and `publish_at` | Save the private copy. A future RFC 3339 timestamp with offset schedules it. Null clears the schedule. |
| `/publish` | `{version, message?}` | Publish the saved copy immediately. An optional message describes the revision. |
| `/discard` | `{version}` | Remove the saved copy and its schedule. |

Successful requests redirect to the edit page. Reload form state from the resulting props. Failed saves use the ordinary entry validation keys plus `working_copy` for version conflicts and `publish_at` for invalid publication times. Scheduling and immediate publication require publish permission. A user who can only view the entry receives no copy or schedule.

To compare two saved revisions, request `GET /revisions/{revision}?against={otherID}` with IDs from the same history. The response orders the snapshots by time regardless of selection order. Restoring applies to the revision in the path.
