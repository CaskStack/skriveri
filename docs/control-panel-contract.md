# Control panel contract

The control panel's Go handlers and its React pages meet at this contract: the routes, the Inertia page each renders, and the props it receives. Change both sides together.

All paths are relative to the panel's path (`/cp` by default), which every page receives as the shared prop `skriveri.path`. Build links from it; never hard-code `/cp`.

## Shared props (every page)

```ts
skriveri: { version: string; path: string }
user?: { id: string }                       // absent for a guest in local development
nav: { collections: { handle: string; title: string }[] }
errors: Record<string, string>              // Inertia validation errors
```

Flash messages are not props. Handlers flash them with `inertia.Flash(r, "success", …)` or `inertia.Flash(r, "error", …)`, and pages read them from the Inertia page's `flash` field.

## Shapes

```ts
type Collection = { handle: string; title: string; dated: boolean; route: string | null; blueprint: string }

type Field = {
  handle: string
  type: 'text' | 'textarea' | 'markdown' | 'toggle' | 'select' | 'date' | 'integer' | 'slug' | 'entries' | 'assets'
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

Field values in `Entry.data`: text, textarea, markdown, slug are strings; toggle is a boolean; integer is a number; date is a `YYYY-MM-DD` or RFC 3339 string; select is a string (or string array when `multiple`); entries is an array of entry IDs; assets is an array of paths.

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

## Empty values

An empty date or integer field is sent as `null`; an empty text-like field as `""`; an empty list as `[]`. The backend treats `null`, `""`, and `[]` as "no value", so a required field rejects all three.

## Routes

| Method and path | Page | Props |
| --- | --- | --- |
| `GET /` | `Dashboard` | `collections: (Collection & { count: number })[]`, `problems: Problem[]` |
| `GET /collections/{collection}` | `Entries/Index` | `collection`, `entries: EntrySummary[]`, `filters: { search: string; status: '' \| 'draft' \| 'published' }`, `pagination: { page: number; per_page: number; total: number }` |
| `GET /collections/{collection}/create` | `Entries/Edit` | `collection`, `blueprint`, `entry: null`, `options` |
| `POST /collections/{collection}` | redirect to the edit page | |
| `GET /collections/{collection}/{entry}` | `Entries/Edit` | `collection`, `blueprint`, `entry: Entry`, `options` |
| `PUT /collections/{collection}/{entry}` | redirect back | |
| `DELETE /collections/{collection}/{entry}` | redirect to the index | |

`{entry}` is the entry's ID. When the content can't be read (the store can't open, or the database isn't migrated), the collection and entry pages redirect to the dashboard with an `error` flash instead of failing; the dashboard lists what to fix. The index reads `search`, `status`, and `page` from the query string.

`options` on the edit page holds the choices for relationship fields: `options.entries[fieldHandle]` is an `{ id: string; title: string }[]` of the entries the field may pick from.

## Saving an entry

`POST` and `PUT` send JSON:

```ts
{ slug: string; status: 'draft' | 'published'; date: string | null; data: Record<string, unknown> }
```

`date` is an RFC 3339 string or `null`.

A failed save redirects back with Inertia validation errors keyed `slug`, `status`, `date`, or `data.<field handle>`. Each message is written for a person, from the failed rule and the field's config (such as "Must be 80 characters or fewer." or "Choose one of: Draft, Review."). The MCP server, the console commands, and the Go API keep the precise messages, which say what a valid value looks like.

A save that changes nothing leaves the entry as it is: its file stays byte-identical and `updated_at` doesn't move. The panel sends `null` for an optional field the entry has no value for and the editor left untouched, so an untouched toggle isn't saved as `false`. A successful save flashes a `success` message.
