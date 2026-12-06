# Control panel contract

The control panel's Go handlers and its React pages meet at this contract: the routes, the Inertia page each renders, and the props it receives. Change both sides together.

All paths are relative to the panel's path (`/cp` by default), which every page receives as the shared prop `skriveri.path`. Build links from it; never hard-code `/cp`.

## Shared props (every page)

```ts
skriveri: { version: string; path: string }
user?: { id: string }                       // absent for a guest in local development
nav: { collections: { handle: string; title: string }[] }
flash?: { success?: string; error?: string }
errors: Record<string, string>              // Inertia validation errors
```

## Shapes

```ts
type Collection = { handle: string; title: string; dated: boolean; route: string | null; blueprint: string }

type Field = {
  handle: string
  type: 'text' | 'textarea' | 'markdown' | 'toggle' | 'select' | 'date' | 'integer' | 'slug' | 'entries' | 'assets'
  display: string
  instructions: string
  required: boolean
  config: Record<string, unknown>           // select: { options: {value: string; label: string}[], multiple?: boolean }
                                            // entries: { collection: string, max?: number }
                                            // slug: { from?: string }   (field handle to generate from)
}
type Blueprint = { handle: string; title: string; fields: Field[] }

type EntrySummary = { id: string; slug: string; title: string; status: 'draft' | 'published'; date: string | null; updated_at: string }
type Entry = { id: string; slug: string; status: 'draft' | 'published'; date: string | null; data: Record<string, unknown> }
```

Dates are RFC 3339 strings. `EntrySummary.title` is the entry's `title` field, or its slug when it has none.

Field values in `Entry.data`: text, textarea, markdown, slug are strings; toggle is a boolean; integer is a number; date is a `YYYY-MM-DD` or RFC 3339 string; select is a string (or string array when `multiple`); entries is an array of entry IDs; assets is an array of paths.

## Routes

| Method and path | Page | Props |
| --- | --- | --- |
| `GET /` | `Dashboard` | `collections: (Collection & { count: number })[]`, `problems: { path: string; message: string }[]` |
| `GET /collections/{collection}` | `Entries/Index` | `collection`, `entries: EntrySummary[]`, `filters: { search: string; status: '' \| 'draft' \| 'published' }`, `pagination: { page: number; per_page: number; total: number }` |
| `GET /collections/{collection}/create` | `Entries/Edit` | `collection`, `blueprint`, `entry: null`, `options` |
| `POST /collections/{collection}` | redirect to the edit page | |
| `GET /collections/{collection}/{entry}` | `Entries/Edit` | `collection`, `blueprint`, `entry: Entry`, `options` |
| `PUT /collections/{collection}/{entry}` | redirect back | |
| `DELETE /collections/{collection}/{entry}` | redirect to the index | |

`{entry}` is the entry's ID. The index reads `search`, `status`, and `page` from the query string.

`options` on the edit page holds the choices for relationship fields: `options.entries[fieldHandle]` is an `{ id: string; title: string }[]` of the entries the field may pick from.

## Saving an entry

`POST` and `PUT` send JSON:

```ts
{ slug: string; status: 'draft' | 'published'; date: string | null; data: Record<string, unknown> }
```

A failed save redirects back with Inertia validation errors keyed `slug`, `status`, `date`, or `data.<field handle>`. Each message says what a valid value looks like. A successful save flashes `flash.success`.
