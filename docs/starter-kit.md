# Starter kit

The Skriveri starter kit is a complete Laravel Go application with Skriveri installed: a blog and pages website with a theme, example content, a control panel that only signed-in users can open, and an MCP server set up for coding agents. It lives in the [`starter/`](../starter) directory of this repository, and will move to a repository of its own.

## What's in it

- Collections `blog` (dated, at `/blog/{slug}`) and `pages` (at `/{slug}`), with blueprints that use most of Skriveri's field types.
- A contact form at `/contact`, a form file (`content/forms/contact.yaml`) with a name, an email, a subject, and a message, whose messages are kept and emailed. Skriveri takes the post; the page and its styles are the kit's.
- Example content: five posts that double as a short guide to Skriveri, an About page, a draft, and a scheduled post.
- A home page, a paginated blog index, post pages with reading time, a series list and related posts, a themed 404 page, an Atom feed at `/feed.xml`, and `/sitemap.xml`. Titles, descriptions, canonical links, and Open Graph tags come from the framework's head metadata.
- Server-rendered Go templates and one hand-written CSS file, light and dark. There's no JavaScript build: the only requirement is Go.
- SQLite for users and sessions, a sign-in page using the framework's authentication (throttled, with CSRF protection), and a `user:create` command. The control panel's `Authorize` requires a signed-in user in every environment.
- `AGENTS.md`, `CLAUDE.md`, and a `.mcp.json` that starts `skriveri:mcp`.
- Feature tests for every page type, the feed, the sitemap, the contact form, signing in, and the user command.

It requires a published version of Skriveri, not this checkout, so a copy builds on its own. The contact form needs a version that has forms: until one is released and the kit's requirement is updated, the kit's tests pass only with a `go.work` against this checkout.

## Getting it

Until the kit has its own repository, copy the `starter/` directory out of this one. Either with [degit](https://github.com/Rich-Harris/degit), which downloads one directory without Git history:

```bash
npx degit caskstack/skriveri/starter my-site
```

or with a sparse Git checkout:

```bash
git clone --depth 1 --filter=blob:none --sparse https://github.com/caskstack/skriveri
cd skriveri && git sparse-checkout set starter
cp -r starter ../my-site
```

Then follow [`starter/README.md`](../starter/README.md):

```bash
cd my-site
cp .env.example .env
laravel key:generate
laravel migrate
laravel user:create you@example.com
laravel serve
```

## Later: `laravel new`

The Laravel CLI (0.5.1) can't create a Go application from a custom starter kit yet: its `--using` option is for PHP applications only, and `laravel new --go --using ...` answers "the `--using` option only applies to PHP applications". If the CLI gains that for Go, the command would be along the lines of `laravel new my-site --go --using caskstack/skriveri-starter`. **That doesn't work today**, and the repository it names doesn't exist yet.

## Developing the kit

The kit is its own Go module (`app`), pinned to a published Skriveri version. To test it against this checkout's source instead, create a `go.work` in `starter/` (it's ignored by Git):

```bash
cd starter
go work init . ..
gofmt -l . && go vet ./... && go test -race ./...
rm go.work go.work.sum
```

CI runs its tests both ways: as published, then with a generated `go.work`. When Skriveri changes in a way the kit should use, update the kit's requirement with `go get github.com/caskstack/skriveri@<version>` inside `starter/`.
