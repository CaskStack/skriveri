# Agents

Skriveri has a [Model Context Protocol](https://modelcontextprotocol.io) (MCP) server, so AI agents such as Claude Code, Cursor, or your own can operate your content: list collections, learn what an entry must contain, and read, search, create, update, and delete entries.

The server's tools call the same service layer as the control panel and the console commands, so an agent is held to exactly the same rules: blueprints validate its data, slugs must be unique, and errors say what to fix.

- [Connecting a local agent (stdio)](#connecting-a-local-agent-stdio)
- [Connecting over HTTP](#connecting-over-http)
- [Settings](#settings)
- [Tools](#tools)
- [Resources](#resources)
- [Errors](#errors)
- [Safety](#safety)
- [Editing the files directly](#editing-the-files-directly)
- [Building your own server](#building-your-own-server)

## Connecting a local agent (stdio)

An agent working in your project starts the `skriveri:mcp` command and speaks MCP over its standard input and output. It is always available, needs no token, and has the same access as anyone who can run commands in the project.

Most MCP clients take a JSON configuration naming the command to start. Build your application once, then point the client at the binary from your application's directory:

```bash
go build -o app .
```

```json
{
  "mcpServers": {
    "skriveri": {
      "command": "./app",
      "args": ["skriveri:mcp"],
      "cwd": "/path/to/your/app"
    }
  }
}
```

Some clients have no `cwd` setting and start servers in the project directory; others need an absolute path to the binary. If your client starts the server elsewhere, set `APP_BASE_PATH` to your application's directory in the server's `env`, so Skriveri finds the `content` directory.

While you develop, you may let the [Laravel CLI](https://laravel.com) build and run the command instead (`"command": "laravel", "args": ["skriveri:mcp"]`), so the agent always talks to your latest code. If your client reports that the server printed something that is not JSON, use the built binary: anything other than protocol messages on standard output breaks the connection.

For the same reason, don't log to the `stdout` channel while the command runs. Skriveri writes its own diagnostics to standard error; if your application's `LOG_CHANNEL` includes `stdout`, set `"env": {"LOG_CHANNEL": "stderr"}` for the server.

Pass `--read-only` to leave out the tools that change content:

```json
"args": ["skriveri:mcp", "--read-only"]
```

Add `-v` for informational diagnostics, or `-vvv` for everything, on standard error.

## Connecting over HTTP

An agent that doesn't run in your project, such as a hosted assistant, connects over HTTP to a route your application serves. The route is off unless you turn it on, and every request must carry a secret token.

Generate a token of at least 32 characters:

```bash
openssl rand -hex 32
```

Then turn the route on in `.env`:

```ini
SKRIVERI_MCP_ENABLED=true
SKRIVERI_MCP_TOKEN=paste-the-token-here
```

If the route is on and the token is missing or shorter than 32 characters, your application refuses to start and says how to fix it.

The server speaks MCP's Streamable HTTP transport, statelessly: every request is a `POST` of one JSON-RPC message, answered with JSON, and no session is kept between requests, so any of your servers behind a load balancer can answer. Point your client at the route's URL and give it the token as a bearer token:

```json
{
  "mcpServers": {
    "skriveri": {
      "type": "http",
      "url": "https://example.com/skriveri/mcp",
      "headers": { "Authorization": "Bearer paste-the-token-here" }
    }
  }
}
```

To check the route by hand, send an `initialize` request with curl:

```bash
curl https://example.com/skriveri/mcp \
  -H "Authorization: Bearer $SKRIVERI_MCP_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}'
```

The answer holds the server's name, its capabilities, and its instructions. Then call a tool:

```bash
curl https://example.com/skriveri/mcp \
  -H "Authorization: Bearer $SKRIVERI_MCP_TOKEN" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "Mcp-Protocol-Version: 2025-06-18" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_collections","arguments":{}}}'
```

A request without the right token gets `401 Unauthorized` with a `WWW-Authenticate: Bearer` header, and never reaches the server. The token is compared in constant time.

The route is a bare route: it skips the web group's sessions, cookies, and CSRF protection, which a bearer token makes unnecessary. Each client may make `SKRIVERI_MCP_RATE_LIMIT` requests a minute (300 unless set; failed attempts count too), a request body may be at most 4 MiB, and a request has 30 seconds to answer. Rate limits are counted in your application's cache, so use the `database` or `redis` cache store in production. Serve the route over HTTPS only: the token travels in every request.

## Settings

| Variable | Default | What it does |
| --- | --- | --- |
| `SKRIVERI_MCP_ENABLED` | `false` | Turns the MCP server's HTTP route on. The `skriveri:mcp` command works either way. |
| `SKRIVERI_MCP_PATH` | `/skriveri/mcp` | The path the HTTP route answers at. |
| `SKRIVERI_MCP_TOKEN` | (none) | The bearer token every HTTP request must send. Required, at least 32 characters, when the route is on. |
| `SKRIVERI_MCP_READONLY` | `false` | Leaves out the tools that change content, over HTTP and stdio alike. |
| `SKRIVERI_MCP_RATE_LIMIT` | `300` | How many requests a client may make to the HTTP route per minute; `0` turns the limit off. |

Each has a field in `skriveri.Config` (`MCP`, `MCPPath`, `MCPToken`, `MCPReadOnly`, `MCPRateLimit`) that you may set in code instead.

## Tools

The server tells the agent how to work when it connects: call `list_collections`, then `get_collection` before writing, create drafts unless asked to publish, and how dates and errors look. Every tool returns structured JSON and the same JSON as text, after a one-line summary, for clients that show only text.

| Tool | Arguments | Returns |
| --- | --- | --- |
| `list_collections` | none | `{collections: [{handle, title, dated, route, blueprint, count}]}` |
| `get_collection` | `collection` | `{collection: {handle, title, dated, route, blueprint, count, default_order}, blueprint: {handle, title, fields: [{handle, type, display, instructions, required, config}]}, schema}`. `schema` is the JSON Schema (draft 2020-12) an entry's `data` must satisfy. |
| `list_entries` | `collection`, and optionally `status` (`draft` or `published`), `search` (title or slug, ignoring case), `where: [{field, op, value}]`, `order_by: [{field, dir}]`, `limit` (1 to 100, 25 unless set), `offset` | `{collection, entries: [{id, slug, title, status, scheduled, date, updated_at}], total, limit, offset, has_more}` |
| `get_entry` | `id`, or `collection` and `slug` | `{entry: {id, collection, slug, status, scheduled, date, created_at, updated_at, data}}` |
| `create_entry` | `collection`, `data`, and optionally `slug`, `status` (`draft` unless set), `date` | `{entry}` as `get_entry` returns it |
| `update_entry` | `id`, and at least one of `slug`, `status`, `date` (`null` removes it), `data` | `{entry}` |
| `delete_entry` | `id` | `{deleted: {id, collection, slug, title}}` |
| `content_problems` | none | `{problems: [{path, message, kind}], count}` |

`where` conditions all must match. `field` is a built-in attribute (`id`, `slug`, `status`, `date`, `created_at`, `updated_at`) or a data field's handle, and `op` is one of `eq`, `ne`, `in` (value is a list), `lt`, `lte`, `gt`, `gte` (strings, numbers, and dates), or `contains` (a substring of a string field, or an item of a list field). `order_by` replaces the collection's default order, which is its `sort` setting, or newest first for a dated collection.

`update_entry` changes only what it is given. Data keys it receives replace those fields' values, a key set to `null` removes that field, and keys it doesn't receive keep their values. The whole entry is then validated again, as a save from the control panel is.

When `create_entry` gets no `slug`, it derives one from `data.title`: it lower-cases the title, writes common accented Latin letters without their accents (`é` becomes `e`, `æ` `ae`, `ø` `o`, `å` `a`, `ß` `ss`), turns every run of other characters into one hyphen, trims hyphens from both ends, and cuts the result to 200 characters at a hyphen. So `Hello, World!` becomes `hello-world`. If the title gives no usable slug, or the slug is already used, the call fails and the agent passes a slug of its own.

Dates are RFC 3339 in UTC, such as `2024-05-01T14:30:00Z`, or `YYYY-MM-DD` for midnight UTC. `create_entry` in a dated collection without a `date` dates the entry now, by the application's clock; `update_entry` never adds a date it isn't given. `scheduled` is true for a published entry whose date is in the future: the site shows it once its date passes.

A problem's `kind` is `unreadable` (the file was skipped and is not on the site) or `invalid` (the file was loaded and is still shown, but has values its blueprint doesn't allow). Its `path` is relative to the application's base path when the file is inside it. In `data`, a `date` field is `YYYY-MM-DD`, or RFC 3339 when its config has `time: true`.

## Resources

For clients that read context from resources, the server also offers:

| URI | Contents |
| --- | --- |
| `skriveri://collections` | The collections, as `list_collections` returns them. |
| `skriveri://collections/{handle}/schema` | A collection's JSON Schema, as `get_collection` returns it. |

## Errors

A tool that fails returns a result with `isError` set, never a bare "invalid input". Its structured content is `{code, message, ...}`, and its text says the same, so the agent can fix its call and try again:

| Code | Means | Details |
| --- | --- | --- |
| `validation_failed` | The entry is invalid. Every problem is listed at once. | `collection`, `entry`, `blueprint`, and `errors: [{field, rule, message, params?}]`, where `message` says what a valid value looks like and `params` holds the rule's limits, such as `{"max": 200}` for `max_length`. |
| `collection_not_found` | No collection has that handle. | `collection`, and `collections`, the handles that exist. |
| `entry_not_found` | No entry has that ID, or that slug in the collection. | `key` |
| `slug_taken` | Another entry in the collection has the slug. | `collection`, `slug`, and `id`, the entry that has it. |
| `invalid_arguments` | The arguments don't fit the tool: one is missing, unknown, or of the wrong type, or an operator is unknown. | `argument`, and `valid_ops` for an unknown operator. |
| `invalid_query` | The store rejected a `list_entries` filter, such as a field name that can't exist. | `collection` |
| `invalid_config` | A collection or blueprint file is invalid; a person must fix it. | `kind`, `handle`, `problems` |
| `failed` | Anything else, such as a content directory that can't be read. | |

For example, creating a blog post without a title and with a word for a number answers:

```json
{
  "code": "validation_failed",
  "message": "The entry in collection \"blog\" is invalid: 2 problems. Fix each field listed in errors and call the tool again; get_collection shows the blueprint and the JSON Schema of the data.",
  "collection": "blog",
  "entry": "hello",
  "blueprint": "blog",
  "errors": [
    {"field": "title", "rule": "required", "message": "is required: provide a single line of text of at most 200 characters"},
    {"field": "views", "rule": "type", "message": "must be a whole number, such as 42 (a number, not a string); got string \"many\""}
  ]
}
```

## Safety

- **Off by default.** The HTTP route answers only when `SKRIVERI_MCP_ENABLED` is on, and then only to requests with the token. The stdio command runs only where someone can already run your application's commands.
- **A long secret.** The token must be at least 32 characters, travels as a bearer token, and is compared in constant time. Rotate it by changing `SKRIVERI_MCP_TOKEN` and restarting.
- **Read-only when you want it.** `SKRIVERI_MCP_READONLY=true`, or `--read-only` on the command, leaves out `create_entry`, `update_entry`, and `delete_entry` altogether: the agent never sees them.
- **Drafts by default.** New entries are drafts unless the agent passes `status: "published"`, and the server's instructions tell it to publish only when asked.
- **The same rules as people.** Every write goes through the service layer, so blueprints validate data, slugs stay unique, and an entry can't move between collections.
- **Undo with Git.** With flat-file content in Git, every change an agent makes is a reviewable diff, and a deleted entry is in the history. With the database driver, back the database up, or snapshot it as files with `skriveri:export`.

One token grants all an agent can do; per-agent permissions, approval workflows, and audit logs are not part of the MIT core.

## Editing the files directly

An agent working in your repository doesn't need the server to change content when entries are flat files (the default driver). Entries are Markdown files with YAML front matter under `content/collections/{collection}/{slug}.md`, and blueprints and collections are YAML files, so an agent can edit them like any other file and you review the diff. Skriveri notices changes while it runs. A file without an `id` or timestamps gets them written back, and the whole front matter is then rewritten in the canonical form a save writes, which drops comments in it; a save that changes nothing leaves a file as it is. Run `skriveri:doctor` (or the `content_problems` tool) afterwards to check that every file still reads, and `skriveri:schema {collection}` to see what an entry's data must contain.

The MCP tools are the safer route for writes: they validate data against the blueprint before anything is written, where a hand-edited file is only checked when it is read.

## Building your own server

The `github.com/caskstack/skriveri/mcp` package builds the server from Skriveri's service layer. To add tools of your own, or serve it some other way, start from the CMS:

```go
import (
	skriverimcp "github.com/caskstack/skriveri/mcp"
)

server := skriverimcp.NewServer(skriveri.From(ctx).MCPService(), skriverimcp.Options{})
// server is a *mcp.Server from github.com/modelcontextprotocol/go-sdk:
// add tools with mcp.AddTool, then serve it with mcp.NewStreamableHTTPHandler
// or server.Run.
```
