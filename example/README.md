# Skriveri example site

A small blog and about page built with [Skriveri](../README.md), a CMS for Laravel Go. It is a hand-written Laravel Go application: server-rendered HTML views, one stylesheet, no Node, and content in Markdown files under `content/`.

## Run it

You need Go 1.27.1 or later (with an older Go, prefix the commands with `GOTOOLCHAIN=auto`).

```bash
cd example
cp .env.example .env
go run . key:generate
go run .
```

`key:generate` writes a random `APP_KEY` into `.env` (it also creates `.env` from `.env.example` if you skip the `cp`). Then open <http://127.0.0.1:8000>.

If port 8000 is taken, choose another: `SERVER_PORT=8010 go run .`, or set `SERVER_PORT` in `.env`.

To run the binary the way you would deploy it:

```bash
go build -o app .
./app
```

## What to look at

| URL | What it shows | Where it comes from |
| --- | --- | --- |
| `/` | The featured and latest posts | `resources/views/home.html`, with the `skriveriEntries` view function |
| `/blog` | Every published post, five to a page | `skriveri.Index("blog", "blog.index")` in `routes/web.go` |
| `/blog/{slug}` | One post, its Markdown rendered, its tags, and its related posts | `skriveri.Show("blog", "blog.show")` |
| `/tags` | Every tag a published post uses, with its count | `skriveri.TermIndex("tags", "tags.index")` |
| `/tags/{slug}` | A tag's published posts, five to a page | `skriveri.ShowTerm("tags", "tags.show")` |
| `/about` | A page from the `pages` collection | `skriveri.Show("pages", "pages.show")` on `/{slug}` |
| `/contact` | A page with a contact form: its `form` field names the form, chosen in the control panel | `{{with .Entry.Form "form"}}` in `resources/views/pages/show.html`, and `content/forms/contact.yaml` |
| `/cp` | Skriveri's control panel | Added by the package |
| anything else | The site's 404 page | `resources/views/errors/404.html` |

The content is in `content/`:

```text
content/
├── blueprints/blog.yaml, pages.yaml     the fields of each collection's entries (a page has a `form` field)
├── blueprints/site.yaml                 the fields of the site global set
├── blueprints/tag.yaml                  the fields of a tag (a description)
├── collections/
│   ├── blog.yaml, pages.yaml            each collection's settings (route, dated)
│   ├── blog/*.md                        one post per file; the file name is the slug
│   └── pages/about.md, contact.md
├── forms/contact.yaml                   a form: its fields (submissions go to storage/skriveri/submissions)
├── taxonomies/
│   ├── tags.yaml                        the tags taxonomy (its route and blueprint)
│   └── tags/*.md                        tags with a title or description of their own
└── globals/
    ├── site.yaml                        the site global set: its title
    └── site/values.yaml                 its values: the site's name, tagline, logo, and footer
```

The header and footer of every page come from the `site` global set: `resources/views/layout.html` reads it with `skriveriGlobal "site"`. Change them under Globals in the control panel, with `go run . skriveri:global:set site tagline "Hello" --if-version "$version"`, or by editing `content/globals/site/values.yaml`.

A page has a `blocks` field, a replicator of sections (text, quote, facts, a sign-up form) shown below its text, in the order they are listed. Each block renders with the view of its kind under `resources/views/blocks/`, such as `blocks/quote.html`, and `pages/show.html` draws them all with `skriveriBlocks`. The about page's front matter shows the shape of a block, and a block switched off there stays in the file without reaching the site.

Two posts are deliberately hidden: `rendering-with-go-views.md` is a draft, and `database-driver-preview.md` is published but dated in the future, so it appears by itself on January 14, 2027. Both answer 404 and are left out of every list, and their tags' counts: `/tags/views` and `/tags/database`, which only they use, answer 404 too.

A post's tags are slugs in its `tags` field. A tag needs no file of its own: the others are titled from their slug, and files such as `laravel-go.md` give one a title and a description. The control panel's Tags page renames, merges, and deletes tags across every post.

Edit a file in `content/` while the site runs and reload the page: Skriveri watches the directory, so no restart is needed. Run `go run . skriveri:doctor` to check that every file still reads.

### Routes and files in `public/`

Laravel matches routes before it serves files from `public/`, so the pages collection's `/{slug}` route would answer `/robots.txt` with a 404. `routes/web.go` serves `robots.txt` with a route of its own; keep other static files in subdirectories (`/css/site.css`, `/images/favicon.svg`), which `/{slug}` doesn't match.

## The control panel

Open <http://127.0.0.1:8000/cp> to list, create, edit, and delete entries. Saves are checked against the blueprints and written to the Markdown files, so `git diff` shows exactly what changed.

> [!WARNING]
> The control panel is open to **everyone** while `APP_ENV=local`, as `.env.example` sets it. In any other environment it answers `403 Forbidden` until you decide who may use it with `Authorize`, which needs your application's sign-in (see [Who can use the control panel](../README.md#who-can-use-the-control-panel)):
>
> ```go
> skriveri.New(func(cfg *skriveri.Config) {
>     cfg.Authorize = func(r *web.Request) (bool, error) {
>         return r.User[models.User]().IsAdmin, nil
>     }
> })
> ```

## Console commands

```bash
go build -o app .
./app skriveri:collections          # collections and entry counts
./app skriveri:entries blog         # a collection's entries; --status=draft, --limit=N
./app skriveri:entry <id>           # one entry with its data
./app skriveri:schema blog          # the JSON Schema an entry's data must satisfy
./app skriveri:doctor               # files Skriveri couldn't read, and what to fix
```

Add `--json` to any of them for machine-readable output. `./app list` shows every command.

## Connect an agent

Skriveri includes an MCP server, so an agent such as Claude Code or Cursor can read and write the content under the same rules as the control panel. Over standard input and output it needs no token:

```bash
go build -o app .
./app skriveri:mcp
```

Point your MCP client at the binary, from this directory:

```json
{
  "mcpServers": {
    "skriveri-example": {
      "command": "./app",
      "args": ["skriveri:mcp"],
      "cwd": "/path/to/skriveri/example"
    }
  }
}
```

If your client has no `cwd` setting, use the binary's absolute path and set `"env": {"APP_BASE_PATH": "/path/to/skriveri/example"}` so Skriveri finds `content/`. Add `"--read-only"` to the arguments to leave out the tools that change content.

Then ask the agent to, say, "list the collections and draft a blog post about the console commands". New entries are drafts until someone publishes them.

To let an agent connect over HTTP instead, turn the route on in `.env` with a long random token (`openssl rand -hex 32`):

```ini
SKRIVERI_MCP_ENABLED=true
SKRIVERI_MCP_TOKEN=paste-the-token-here
```

The server then answers at `http://127.0.0.1:8000/skriveri/mcp` and requires `Authorization: Bearer <token>`. See [docs/agents.md](../docs/agents.md) for the tools and their errors.

## Tests

```bash
go test ./...
```

`tests/feature/site_test.go` boots the application with `laraveltest` against the real `content/` directory and checks the pages, that drafts and scheduled posts stay hidden (and that the scheduled one appears after its date, with time travel), and that the control panel is open locally and closed in production. The tests only read content.

## Layout

```text
main.go                  runs the application
bootstrap/app.go         Options(): the Skriveri package, routes, views, head defaults
routes/web.go            the public site's routes
resources/resources.go   embeds resources/views into the binary
resources/views/         layout, home, blog/index, blog/show, pages/show, tags/index, tags/show, errors/404, partials/post-card
public/                  css/site.css, images/favicon.svg, robots.txt
content/                 blueprints, collections, and entries
tests/                   tests.New and the feature tests
```
