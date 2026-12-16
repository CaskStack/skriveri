# Starter kit

The Skriveri starter kit is a complete Laravel Go application with Skriveri installed: a blog and pages website with a theme, example content, a control panel that only signed-in users can open, and an MCP server set up for coding agents. It lives in the [`starter/`](../starter) directory of this repository, and will move to a repository of its own.

For a new editorial, software or hospitality site, [install a starter kit](starter-kits.md). This page describes the original example app in the checkout.

## What's in it

- Collections `blog` (dated, at `/blog/{slug}`) and `pages` (at `/{slug}`), with blueprints that use most of Skriveri's field types.
- Example content: five posts that double as a short guide to Skriveri, an About page, a Contact page, a page of blocks, a draft, and a scheduled post.
- A home page, a paginated blog index, post pages with reading time, a series list and related posts, a themed 404 page, an Atom feed at `/feed.xml`, and `/sitemap.xml`. Titles, descriptions, canonical links, and Open Graph tags come from the framework's head metadata.
- A contact page at `/contact`. Its form is an ordinary Skriveri form, `content/forms/contact.yaml`, that an editor changes in the control panel like any form they create; the page shows it because its `form` field picks it, and the page view draws it with the form partial. Submissions are kept under `storage/skriveri/submissions` and need no mail setup. The file has no email connection until you add one.
- Pages with a `blocks` replicator (text, image, quote, and form blocks), one view for each in `resources/views/blocks/`, and a Building blocks page that uses them.
- Server-rendered Go templates and [Classic and Nord design presets](../starter/README.md#change-the-design) with light and dark colors. There's no JavaScript build: the only requirement is Go.
- SQLite for users and sessions, a sign-in page using the framework's authentication (throttled, with CSRF protection), and a `user:create` command. The control panel's `Authorize` requires a signed-in user in every environment.
- `AGENTS.md`, `CLAUDE.md`, and a `.mcp.json` that starts `skriveri:mcp`.
- Feature tests for every page type, the contact form (shown, submitted, invalid, honeypot), the blocks, the feed, the sitemap, signing in, and the user command.

It requires a published version of Skriveri, not this checkout, so a copy builds on its own.

## The contact form and blocks

The form and the blocks use Skriveri's own features, so the kit has no code for them: no handler, no route of its own.

- **The form.** `content/forms/contact.yaml` holds its fields and success message. The Contact page (`content/collections/pages/contact.md`) has `form: contact`, and `resources/views/pages/show.html` draws the chosen form with `{{with .Entry.Form "form"}}{{template "skriveri::form" .}}{{end}}`. Skriveri's route takes the post at `/skriveri/forms/contact`. To change it, edit the form in the panel (Forms) or the file. To show another form on the page, pick it in the page's Form field. To remove it, delete the `contact` page and the form (and its `form` line wherever else it is used, such as the form block on Building blocks).
- **Email.** Nothing is emailed by default; messages are kept and shown in the panel. To turn email on, add a connection to the form (Forms, Contact, Connect, or the file), set a real `MAIL_MAILER` and `MAIL_FROM_ADDRESS`, and run `queue:work` (or use `QUEUE_CONNECTION=sync`):

  ```yaml
  connections:
    email:
      - id: contact-email
        reply_to:
          - field:email
        subject: New message from {{name}}
        to:
          - you@example.com
  ```
- **Blocks.** The `blocks` field in `content/blueprints/pages.yaml` has four types, `text`, `image`, `quote`, and `form`; each is drawn by `resources/views/blocks/<type>.html`, and the page view renders them all with `{{skriveriBlocks (.Entry.Blocks "blocks")}}`. A block switched off in the panel (or `enabled: false` in the file) is left out. To add a type, add a set to the blueprint and a view with its handle. To remove blocks, delete the field from the blueprint and that line from the view and the `blocks:` of the entry files that have them, then run `skriveri:doctor`.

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
