# Full-text search

Skriveri v0.8.0 adds **Full text** to collection lists. Use it when you remember a few words from different parts of an entry. Leave it off to find part of a word or a continuous phrase.

## Try the starter

Use Go 1.27.1 or newer and Git. The workspace selects the core package from this tag.

```bash
git clone --depth 1 --branch v0.8.0 https://github.com/CaskStack/skriveri.git
cd skriveri/starter
go work init . ..
cp .env.example .env
go run . key:generate
go run . migrate
go run . user:create editor@example.test
go run . serve
```

Sign in to the [control panel](http://127.0.0.1:8000/cp), open **Pages**, turn on **Full text** and search for `building files`. **Building blocks** matches because its title includes “Building” and a quotation inside a block includes “files”. Reverse the words and you get the same result. Search for `build` with the setting off to find a partial title.

The same example works from a second terminal in the starter directory.

```bash
go run . skriveri:entries pages --full-text --search="building files" --json
```

An MCP client can call `list_entries` with `{"collection":"pages","search":"building files","full_text":true}`. See the [agent guide](agents.md).

## What matches

- Every distinct word must occur. Words can be in different fields, rows or blocks. Results keep the collection's sort order, status, site, permissions and pagination.
- Unicode letters, numbers and combining marks form words. Punctuation separates them. Case is ignored and accents are significant. Short words count. Quotation marks and operators have no special meaning. Empty search text applies no filter, while punctuation alone matches nothing.
- Editors search the slug, title, top-level text, textarea and Markdown fields, and nested text in groups, grids and replicators. Editor searches include hidden blocks. A working copy only enters the search index when published.
- Searches use exact words without stemming or relevance ranking. The existing substring mode still searches slug, title and nested text.

## Query a public site

Use the public service to apply publication rules. Select the fields visitors should be able to search. Replace the example handles with ones in your blueprint.

```go
q := content.NewQuery("pages").
    WithSearch("building files", "title", "content", "blocks").
    WithFullText(true).
    WithLimit(20)
entries, total, err := cms.Published(ctx, q)
```

Without a field list the query searches slug and title. Hidden blocks are excluded by default. Keep `SearchHidden` off for public requests. The editor service `SearchEntries` includes hidden blocks and can return drafts.

## Upgrade from v0.7.0

Back up your content and database. Test this sequence in staging. Pause writes from older versions during migration and reindexing. Allow space and time for the new indexes on large databases.

```bash
go get github.com/caskstack/skriveri@v0.8.0
go mod tidy
go run . migrate
go run . skriveri:search:reindex --json
go run . skriveri:doctor
go test ./...
```

Database installations require the migration before running the updated application. Reindexing fills existing rows without changing entry timestamps. Repeat it after changing a compound field's definition. You can pass a collection handle to rebuild just that collection. The flat-file driver evaluates words in memory and needs no index. Applications without a database can skip migration.

| Database | Index |
| --- | --- |
| SQLite | FTS5 virtual table maintained by triggers. Use a build with FTS5 enabled. |
| PostgreSQL | GIN on a simple text search vector |
| MySQL and MariaDB | InnoDB FULLTEXT in Boolean mode. Custom token size limits must accept 33-character terms. |

Skriveri converts each field and word into a stable ASCII token. Visible and hidden text have separate keys. This keeps database language settings from changing how ordinary words match. Treat indexes and their backups as private content. A separate composite index covers collection, site, status, date and ID.

When the database cannot answer exactly, Skriveri evaluates matching candidates in Go. This includes older rows awaiting reindexing, oversized documents, changed nested fields, large queries and searches inside InnoDB transactions. Results remain complete, but these searches can use more memory. The search index is maintained on repository writes. Direct SQL changes require reindexing.

To roll back, pause writes, restore the v0.7.0 application and verify substring searches. The previous version ignores the new column. Reindex after returning to v0.8.0 if an older application wrote entries.

[Report an issue](https://github.com/CaskStack/skriveri/issues) with the database version or flat-file driver, field definitions and a small example without private data.
