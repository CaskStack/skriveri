# Control panel contract

The control panel's Go handlers and its React pages meet at this contract: the routes, the Inertia page each renders, and the props it receives. Change both sides together.

All paths are relative to the panel's path (`/cp` by default), which every page receives as the shared prop `skriveri.path`. Build links from it; never hard-code `/cp`.

## Shared props (every page)

```ts
skriveri: { version: string; path: string }
user?: { id: string; name?: string; email?: string }  // absent for a guest in local development; name and email only from Config.User
can?: Abilities                             // only when Config.User is set; absent means the user may do everything
nav: { collections: { handle: string; title: string }[]; globals: { handle: string; title: string }[]; assets: { url: string } }  // assets.url: the Assets page's path, such as "/cp/assets"; globals: see Globals
nav.taxonomies: { handle: string; title: string }[]  // the taxonomies whose terms the user may view; see Taxonomies
errors: Record<string, string>              // Inertia validation errors
```

```ts
type Abilities = {
  collections: Record<string, { view: boolean; create: boolean; edit: boolean; delete: boolean; publish: boolean }>  // only collections the user may view
  assets: { view: boolean; upload: boolean; delete: boolean; folders: boolean }  // folders: create and delete folders, upload into a new one
  problems: boolean                         // the dashboard's problems
  taxonomies: Record<string, { view: boolean; edit: boolean; delete: boolean }>  // only taxonomies the user may view; edit and delete imply view
  globals: Record<string, { view: boolean; edit: boolean }>  // only global sets the user may view
}
```

`nav.collections` and the dashboard's `collections` list only the collections the user may view. Pages hide what `can` doesn't allow: an entry needs `edit` (or `create`, when new) to be changed, and `publish` as well when it is published or is being published; without `publish`, the status can't be changed. The server enforces the same rules (see [Roles and permissions](../README.md#roles-and-permissions)), so hiding is a courtesy, not the check.

## Forbidden

A request the user's roles don't allow answers `403`. A page visit, or an Inertia request (a save, a delete), renders the page `Forbidden` with the shared props and:

```ts
{ status: 403; code: 'forbidden'; message: string; permission: string }  // permission: what is missing, such as "publish blog entries"
```

A JSON request (`Accept: application/json` without `X-Inertia`) gets `{ message: string; code: 'forbidden'; permission: string }`. An entry in a collection the user can't view, reached under a collection they can, is `404`.

Flash messages are not props. Handlers flash them with `inertia.Flash(r, "success", …)` or `inertia.Flash(r, "error", …)`, and pages read them from the Inertia page's `flash` field.

## Shapes

```ts
type Collection = { handle: string; title: string; dated: boolean; route: string | null; blueprint: string; revisions: boolean }

type Field = {
  handle: string
  type: 'text' | 'textarea' | 'markdown' | 'toggle' | 'select' | 'date' | 'integer' | 'slug' | 'entries' | 'assets' | 'terms'
  display: string
  instructions: string
  required: boolean
  config: Record<string, unknown>           // see "Field config" below
}
type Blueprint = { handle: string; title: string; fields: Field[] }

type EntrySummary = { id: string; slug: string; title: string; status: 'draft' | 'published'; scheduled: boolean; date: string | null; updated_at: string }
type Entry = { id: string; slug: string; status: 'draft' | 'published'; scheduled: boolean; date: string | null; data: Record<string, unknown> }

type Problem = { path: string; message: string; kind: 'unreadable' | 'invalid' | 'missing' }
```

Dates are RFC 3339 strings in UTC. An entry date at midnight UTC is a calendar date without a time of day: the panel shows and edits it as that date in every time zone (a date input, sent back as `YYYY-MM-DDT00:00:00Z`). A date with a time of day is edited in the browser's local time and sent back with its offset. A new entry in a dated collection starts at today's date, date-only: the browser's local date, or the UTC date when that is earlier, so that a new published entry is never scheduled. `EntrySummary.title` is the entry's `title` field, or its slug when it has none. `scheduled` is true for a published entry whose date is in the future, by the application's clock: the site shows it once its date passes.

A problem's `path` is relative to the application's base path when the file is inside it. Its `kind` is `unreadable` when the file was skipped and is not on the site, `invalid` when the file was loaded and is still shown but has values its blueprint doesn't allow, and `missing` when the content directory was not found, so there is no content at all.

Field values in `Entry.data`: text, textarea, markdown, slug are strings; toggle is a boolean; integer is a number; date is a `YYYY-MM-DD` or RFC 3339 string; select is a string (or string array when `multiple`); entries is an array of entry IDs; assets is an array of paths; terms is an array of term slugs.

Integers are JSON numbers. The backend reads and writes them exactly (as 64-bit integers), but the browser holds a number exactly only up to 2^53 (`Number.MAX_SAFE_INTEGER`), so a larger integer is not preserved by a round trip through the panel.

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

## Empty values

An empty date or integer field is sent as `null`; an empty text-like field as `""`; an empty list as `[]`. The backend treats `null`, `""`, and `[]` as "no value", so a required field rejects all three.

## Routes

| Method and path | Page | Props |
| --- | --- | --- |
| `GET /` | `Dashboard` | `collections: (Collection & { count: number })[]`, `problems: Problem[]` (empty unless the user may view problems) |
| `GET /collections/{collection}` | `Entries/Index` | `collection`, `entries: EntrySummary[]`, `filters: { search: string; status: '' \| 'draft' \| 'published' }`, `pagination: { page: number; per_page: number; total: number }` |
| `GET /collections/{collection}/create` | `Entries/Edit` | `collection`, `blueprint`, `entry: null`, `options` |
| `POST /collections/{collection}` | redirect to the edit page | |
| `GET /collections/{collection}/{entry}` | `Entries/Edit` | `collection`, `blueprint`, `entry: Entry`, `options` |
| `PUT /collections/{collection}/{entry}` | redirect back | |
| `DELETE /collections/{collection}/{entry}` | redirect to the index | |

`{entry}` is the entry's ID. When the content can't be read (the store can't open, or the database isn't migrated), the collection and entry pages redirect to the dashboard with an `error` flash instead of failing; the dashboard lists what to fix. The index reads `search`, `status`, and `page` from the query string.

`options` on the edit page describes the relationship (`entries`) fields: `options.entries[fieldHandle]` is an `EntriesFieldOptions` (see [Relationship fields](#relationship-fields)) with the field's target collections and the entries it already links to. It holds no list of entries to pick from: the field searches for those. `options.terms[fieldHandle]` is a `TermsFieldOptions` for each `terms` field (see [Taxonomies](#taxonomies)).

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

## Saving an entry

`POST` and `PUT` send JSON:

```ts
{ slug: string; status: 'draft' | 'published'; date: string | null; data: Record<string, unknown>; message?: string }
```

`date` is an RFC 3339 string or `null`. `message` (optional) says what changed and why; when the collection has revisions on, it is kept with the change's revision (see [Revisions](#revisions)). A `DELETE` may send `{message}` too.

A failed save redirects back with Inertia validation errors keyed `slug`, `status`, `date`, or `data.<field handle>`. Each message is written for a person, from the failed rule and the field's config (such as "Must be 80 characters or fewer." or "Choose one of: Draft, Review."). The MCP server, the console commands, and the Go API keep the precise messages, which say what a valid value looks like.

A save that changes nothing leaves the entry as it is: its file stays byte-identical and `updated_at` doesn't move. The panel sends `null` for an optional field the entry has no value for and the editor left untouched, so an untouched toggle isn't saved as `false`. A successful save flashes a `success` message.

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
| GET | `/globals/{global}` | `Globals/Edit` | `global: GlobalSet`, `blueprint: Blueprint`, `values: Record<string, unknown>` (empty before the first save; date fields as on entries), `options: {entries: Record<string, EntriesFieldOptions>}` |
| PUT | `/globals/{global}` | redirect back, with a `success` flash | `{data: Record<string, unknown>, message?: string}`: every value; a value left out or empty has no value afterwards. `message` is kept with the revision when the set has revisions on |

Route names are `skriveri.globals.edit` and `skriveri.globals.update`. An unknown set answers `404`; a set the user may not view answers the `Forbidden` page (`view <set> globals`), and a save they may not make answers it with `edit <set> globals`. A failed save goes back with errors keyed `data.<field>`, worded for people as an entry's are, and a JSON client gets a `422`. Empty values mean "no value", as on entries. An `entries` field of a global set must name its `collection` in its config: a set has no collection of its own to fall back on, so one without links to a collection that doesn't exist (`access: "missing"`).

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
  field: string                    // "slug", "status", "date", or a data field's handle
  change: 'added' | 'removed' | 'changed'
  old: unknown                     // plain values: dates as RFC 3339 (YYYY-MM-DD for a date field without time)
  new: unknown
  label: string                    // the field's display name
  type: string | null              // the field type; "attribute" for slug, status, and date; null for a field the blueprint no longer has
  lines?: DiffLine[]               // for markdown and textarea fields, and any text of more than one line
  items?: { added: string[]; removed: string[] }  // for lists of strings, such as a terms field's slugs: the items only in
                                   // the newer version and only in the older; both empty when only the order changed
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
| `GET /revisions/{revision}?against=` | `skriveri.revisions.show` | `{ revision: RevisionDetail; diff: RevisionDiff; can_restore: boolean; edit_url: string }`; `against` is `current` (the default), `previous`, or another revision's ID of the same subject |
| `POST /revisions/{revision}/restore` | `skriveri.revisions.restore` | body `{ message?: string }`; `{ restored: Revision; recorded: Revision \| null; dropped: string[]; recreated: boolean; message: string; redirect: string }`, and a `success` flash for the page the browser visits next (`redirect`, the entry's or set's edit page) |
| `GET /collections/{collection}/entries/deleted` | `skriveri.entries.deleted` | the `Entries/Deleted` page: `collection`, `entries: (Revision & { date: string \| null })[]` (each deleted entry's deletion, newest first), `can_restore: boolean` (`create <collection> entries`), `now` |

- Viewing needs `view` on the collection or set. Restoring needs what the equivalent edit needs: `edit`, and `publish` when the entry is published before or after (as a save), `create` for a deleted entry, or `edit <set> globals`. `can_restore` says whether the user may restore the revision as it stands; the restore checks again.
- A restore saves the snapshot as a save would, validated with the current blueprint. Values of fields the blueprint no longer has are left out and listed in `dropped`. It records a revision with the action `restored` and the message given, or one naming the revision. `recorded` is `null` when the version is the same as the current one, so nothing changed.
- A deleted entry comes back with its ID, slug, status, and creation time (`recreated: true`).

| Status | `code` | When | Extra |
| --- | --- | --- | --- |
| 403 | `forbidden` | Missing permission; `permission` names it | — |
| 404 | `revision_not_found` | No such revision (it may have been pruned) | — |
| 404 | `collection_not_found`, `global_not_found`, `entry_not_found` | No such collection, set, or entry | — |
| 409 | `slug_taken` | Restoring a deleted entry whose slug another entry has now | `entry: { id, title, edit_url }`, the entry that has it |
| 422 | `validation_failed` | The snapshot no longer fits the blueprint; `message` lists each field, worded for people | `errors` keyed `data.<field>` or `slug` |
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
  collection: string; collection_title: string
  id: string; slug: string; title: string
  field: string          // the assets field's handle
  field_display: string  // the field's display name from the blueprint, or its handle when it has none
  edit_url: string       // the entry's edit page, a path such as "/cp/collections/blog/01HZY..."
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
| `GET /assets/references?path=` | `skriveri.assets.references` | Entries whose assets fields use an asset | `{ references: AssetReference[] }`, sorted by collection then title; works whether or not the file exists |
| `DELETE /assets?path=` | `skriveri.assets.destroy` | Delete an asset | `200 { deleted: string }` (the path) |
| `DELETE /assets/folders?path=` | `skriveri.assets.folders.destroy` | Delete an empty folder | `200 { deleted: string }` (the path) |

- An unknown or invalid `dir` on the page or `browse` is a `404` (`asset_not_found` / `asset_path_invalid` as JSON on `browse`; the page answers the panel's ordinary 404). `dir` missing or `""` is the assets root, which lists as empty until the first upload creates it.
- Uploading into a `dir` that does not exist creates it (an invalid `dir` is refused).
- A file or folder name is one segment: a name with a path separator (`/` or `\`), one that is `.` or `..`, or one that starts with a dot is refused with `422 asset_path_invalid` on `name` (`files.<i>` for uploads), not folded into a safe name. (Browsers send only a file's base name, so this mostly concerns other clients.)
- Other file names are kept but made safe: lowercased; spaces become hyphens; anything but ASCII letters, digits, `-`, `_`, and `.` is dropped (accents are dropped from their letters: `Café Menu.PDF` becomes `cafe-menu.pdf`); a name with nothing left before the extension becomes `file.<ext>`. A name that is taken gets `-2`, `-3`, … before the extension; nothing is ever overwritten. Folder names follow the same rules (a folder name with nothing left is refused, and a taken folder name gets `-2` too, so the response's `folder.name` may differ from the name sent).
- Allowed types are `upload.extensions`. Images, PDFs, audio, and video must also look like what their extension says: an HTML file named `photo.png` is refused.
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

`path` is the shared prop `skriveri.path`. A `419` means the token didn't match (the session expired, or the user signed in or out in another tab): reload the page.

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
| 403 | `forbidden` | The user's roles don't allow it; the body also has `permission`, such as `upload assets` (see [Forbidden](#forbidden)) | — |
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

Requests the framework refuses before Skriveri's handler runs come back as `{ "message": string }` with no `code`: `413` when the whole request is over the upload route's limit (more than `max_files × max_bytes`, or more files than `max_files`), `419` for a CSRF mismatch, and the gate's `401`/`403` (see Sign-in in architecture.md). Treat a `413` without a code as "too large", and check `max_bytes` and `max_files` before sending to avoid it.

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
| `GET /taxonomies/{taxonomy}/terms/create` | `skriveri.terms.create` | `Terms/Edit` | `taxonomy`, `blueprint`, `term: null`, `entries: []`, `options` |
| `POST /taxonomies/{taxonomy}` | `skriveri.terms.store` | redirect to the term's page | `{ slug: string; title: string; data: Record<string, unknown> }` |
| `GET /taxonomies/{taxonomy}/{term}` | `skriveri.terms.edit` | `Terms/Edit` | `taxonomy`, `blueprint`, `term: Term`, `entries: (EntryOption & { collection: string })[]` (the first 10 that use it, of the collections the user may view), `options` |
| `PUT /taxonomies/{taxonomy}/{term}` | `skriveri.terms.update` | redirect to the term's page | `{ title: string; data: Record<string, unknown> }` |
| `POST /taxonomies/{taxonomy}/{term}/rename` | `skriveri.terms.rename` | redirect to the renamed term's page | `{ slug: string; merge?: boolean }` |
| `DELETE /taxonomies/{taxonomy}/{term}` | `skriveri.terms.destroy` | redirect to the index | |
| `GET /taxonomies/{taxonomy}/terms/search?q=&limit=` | `skriveri.terms.search` (JSON) | `{ terms: TermOption[]; has_more: boolean }` | |

- `{term}` is the term's slug. Creating lives under `terms/`, one segment deeper than a term, so every slug, even `create` or `search`, has a page.
- The index reads `search`, `sort`, `direction`, and `page` from the query string; an unknown sort is `title`, an unknown direction `asc`.
- A failed save redirects back with errors keyed `slug` (create only), `title`, or `data.<field handle>`, worded for people. Creating a slug that already has stored data is refused with an error on `slug`; a slug entries use but without data gets the data.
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

## Sites

With several sites in `sites.yaml` (see [Multi-site](multi-site.md)) the panel works in one site at a time. With one site, none of what follows is sent, and every prop and URL is as described above.

### Shared props

```ts
type Site = { handle: string; title: string; locale: string; url: string; default: boolean }  // url: "/no", or an absolute URL

site?: Site       // the site the panel works in
sites?: Site[]    // the sites the user may work in, in sites.yaml order
can.sites?: Record<string, boolean>  // with Config.User: every site, and whether the user may work in it
```

The site is the one `?site=<handle>` names on any panel URL, or else the one the `skriveri_site` cookie remembers (set, path the panel's path, whenever `?site=` names a site the user may work in), or else the first site the user may work in. A site the user may not work in, or that doesn't exist, is passed over. The sidebar shows a site switcher (a select, or the site's name when the user has only one); it hides with one site.

In the panel's site, `nav.collections` and `nav.globals` list only the collections and global sets that are in it (their `sites:`, or the default site without). Entry lists, the dashboard's counts, the relationship field's `search`, and the deleted entries are the site's; `lookup` finds entries by ID in every site the user may work in.

### Entries

`Entry` gains `site: string` (the site's handle; the implicit site's is `default`) and `origin: string | null` (the ID of the entry it translates). Both are sent with one site too.

An entry's page is in the entry's site: a `GET` of an entry in another site than the panel's redirects to the same page with `?site=<entry's site>`. With several sites, `Entries/Edit` for an entry also gets:

```ts
localizations: { site: string; title: string; locale: string; id: string; slug: string; status: 'draft' | 'published';
                 original: boolean; current: boolean; url: string | null; cp_url: string }[]  // one per site, sites.yaml order; cp_url carries ?site=
localize_to: { handle: string; title: string }[]  // sites the user may work in, that the collection is in, with no version yet
```

| Method | Path | Response | Body |
|---|---|---|---|
| POST | `/collections/{collection}/{entry}/localize` | redirect to the new entry's page with `?site=`, a `success` flash | `{site: string}` |

Route name `skriveri.entries.localize`. It creates a draft copy of the original (whichever version `{entry}` is) in the site. A site that already has a version, an unknown site, or a collection not in the site goes back with an error on `site` (a `422` for a JSON client); a site the user may not work in, or no `create <collection> entries`, is `403`.

### Globals

`GlobalSet` gains `site: string`, the site the values are for, and `Globals/Edit` gets:

```ts
inherited: string[]                         // the fields whose values are the default site's
defaults: Record<string, unknown> | null    // the default site's values; null in the default site
```

Outside the default site, `values` holds the site's own values with the default site's filling in the rest. The page shows an inherited field disabled, marked "Inherited from <default site>", with an Override button; an overridden one has a button to use the default site's value again. A save there sends only the overridden fields: `PUT` stores exactly what it is sent as the site's own values, so a field left out inherits. A set that isn't in the panel's site shows the default site's values, read-only.
