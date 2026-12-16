# Skriveri Starter

A ready-to-run [Laravel Go](https://laravel.com/go) application with [Skriveri](https://github.com/caskstack/skriveri), a CMS, installed. It's a blog and pages website with a theme, example content, a control panel you sign in to, and an MCP server for AI agents.

- Posts at `/blog/{slug}`, a paginated blog index, pages at `/{slug}`, a home page, an Atom feed at `/feed.xml`, and `/sitemap.xml`.
- A contact page at `/contact` with a form an editor can change in the control panel, and pages built from blocks (text, image, quote, form). Messages are kept, and can be emailed.
- Content in Markdown files under `content/`, checked against blueprints, editable in the control panel, from the console, or by an agent.
- A control panel at `/cp` that only signed-in users can open, in every environment.
- Server-rendered Go templates and local CSS. No JavaScript build, no external fonts or scripts. Light and dark themes follow the visitor's system.
- SQLite for users and sessions, so the only requirement is Go.

Skriveri and Laravel Go are both in beta, so expect changes. Skriveri is not affiliated with or endorsed by Laravel.

## Requirements

- Go 1.27.5 or a later patched release in the 1.27 line for deployment. CI also checks source compatibility with 1.27.1.
- Optionally, the [Laravel CLI](https://laravel.com/go/docs/installation#installing-the-laravel-cli) (`laravel`). Every command below also works as `go run . <command>`.

## Start with a design

From a clean checkout of this directory, run `go run ./cmd/kit` to choose Nord for editorial work, Fjord for software or Vingård for hospitality. Review the file list and choose a new directory. Follow the [designer guide](../docs/starter-kits.md) to publish a page, switch presets and add a custom block. To use the original example app in place, continue below.

## Install and run

The standalone starter uses the published Skriveri v1.0.0-rc.1 release candidate. [Enable visual editing](../docs/visual-editing.md) for individual Markdown fields. [Practice the editor workflow](../docs/editor-pilot.md) on an isolated copy. [Plan the upgrade and rehearse a restore](../docs/operations.md#upgrade-to-v0140). [Review concurrent edits and upgrade clients](../docs/content-integrity.md) before updating an existing site. [Set up redirects and SEO fields](../docs/redirects-seo.md) to manage old links and search metadata. Follow the [Content API guide](../docs/content-api.md) to serve selected fields as JSON. To work on Skriveri itself, run `go work init . ..` here in a full checkout to use the local package. Try [full-text search](../docs/full-text-search.md). See [working copies and scheduling](../docs/working-copies.md). Try the [Structure walkthrough](../docs/structure.md) to build a reusable fieldset or the [asset steps from v0.5.0](../docs/public-beta.md#try-it-on-a-fresh-site) to edit a page cover using your current installation.

From this directory, run the following commands.

```bash
cp .env.example .env
laravel key:generate                     # sets APP_KEY in .env
laravel migrate                          # creates storage/database.sqlite and its tables
laravel user:create you@example.com      # asks for a password (8 characters or more)
laravel serve
```

Open <http://127.0.0.1:8000> for the site, and <http://127.0.0.1:8000/cp> for the control panel, which asks you to sign in with the user you created. To serve on another port, set `SERVER_PORT` (`SERVER_PORT=8080 laravel serve`).

Without the Laravel CLI, run the same commands with `go run .`, such as `go run . key:generate` and `go run . serve`.

The first command downloads the Go modules, so it takes a little longer than the rest.

### Users

There is no sign-up page. Create users, and change passwords, with `user:create`:

```bash
laravel user:create you@example.com                       # asks for the password
laravel user:create you@example.com --password=... --name="Your Name"
laravel user:create you@example.com --password=... --json # {"id", "name", "email", "created"}
```

Run it again with an existing email address to set a new password. Every user may use the control panel. To limit who may, change `Authorize` in `bootstrap/app.go`.

### While you develop

`laravel serve` rereads views from `resources/views/` while `APP_DEBUG` is true, serves `public/` from disk, and picks up content changes as soon as their files change. Only Go code and `.env` need a restart. To rebuild and restart automatically when they change, run [Air](https://github.com/air-verse/air), which `.air.toml` configures:

```bash
go run github.com/air-verse/air@v1.67.4
```

Run the tests with:

```bash
gofmt -l . && go vet ./... && go test -race ./...
```

## Where things are

| To change | Edit |
| --- | --- |
| Posts and pages | The control panel, or `content/collections/blog/` and `content/collections/pages/` |
| The fields of a post or page | `content/blueprints/blog.yaml`, `content/blueprints/pages.yaml` |
| A collection's address, sorting, or dating | `content/collections/blog.yaml`, `content/collections/pages.yaml` (restart afterwards) |
| The site's name | `APP_NAME` in `.env` |
| The look | [Design presets](#change-the-design) and base rules in `public/css/site.css` |
| The templates | `resources/views/`: `layout.html`, `home.html`, `blog/`, `pages/`, `auth/login.html`, `errors/` |
| The home page's text | `resources/views/home.html` |
| The contact form | `content/forms/contact.yaml`, or the control panel's Forms page. The contact page (`content/collections/pages/contact.md`) shows it through its Form field. |
| Blocks | The `blocks` field of `content/blueprints/pages.yaml`, and one view for each block type in `resources/views/blocks/` |
| The menu | Pages with "Show in the menu" switched on appear in it, ordered by "Menu position" |
| Routes | `routes/web.go`, and the `route:` of each collection |
| Description and social tags | `Head` in `bootstrap/app.go`, and `site/site.go` for posts and pages |

Each entry is a Markdown file with YAML front matter; the file name is its slug. Drafts (`status: draft`) and posts dated in the future (scheduled) aren't shown on the site, in the feed, or in the sitemap. The example content includes one of each.

After editing content files by hand, check them:

```bash
laravel skriveri:doctor
```

## Change the design

### Editor appearance

Set `APP_URL` to the exact public origin including a nonstandard port. Set `SKRIVERI_APPEARANCE_EDITOR` to one trusted existing account email and restart the starter. Leave the variable unset to deny all access. Sign in and open **Appearance** in the public footer or visit `/manage/appearance`. Keep the application on a single trusted host with its own storage directory. A multisite host needs a separate policy and store per site before enabling this feature.

Try light and dark accent colors, headings, reading width, spacing, logo and icon treatments, and header and footer alignment. Check **Phone** and **Full** widths before choosing **Apply to site**. The sandboxed preview never writes a file. An invalid color pair shows contrast feedback. Reload and reconcile if another session has changed the design.

**Reset to original** returns to the current developer stylesheet. **Restore previous** swaps the active design and its last saved state. Both affect the live site. An applied editor design takes precedence over the CLI preset. Back up `storage/appearance.json` privately alongside the CLI files. Use one writer process. Existing applications must integrate the starter routes, service registration, templates, handlers and assets together. Route `/design/theme.css` to the Go app and honor its no-store response so cached pages pick up changes on reload.

### Developer presets

See [scaffolding, installation, local preview and rollback](cmd/theme/README.md) and [template overrides](../docs/theme-templates.md).

Classic is the default. Nord uses teal links, serif headings, a wider reading column and smaller corners. In a local copy of the starter, run these commands from the directory containing `go.mod`.

```sh
go run ./cmd/theme list
go run ./cmd/theme check nord
go run ./cmd/theme activate nord
```

Reload the site and check a post, the contact form and a missing page in light and dark mode. Tab through the links. To restore the original design, run `go run ./cmd/theme activate classic`. Append `--json` to any command for machine-readable output.

To design a preset, copy `themes/nord/theme.yaml` to `themes/my-site/theme.yaml`. Keep version 1 and set the following values.

| Setting | Allowed values |
| --- | --- |
| `accent`, `dark_accent` | Quoted six-digit hex colors for light and dark backgrounds. The check requires 4.5 to 1 contrast against the starter's default surfaces and button text. Recheck manually if you change those surfaces. |
| `headings` | `sans` or `serif` using the local font stacks |
| `measure` | Reading width in whole rem units, 32 through 52 |
| `radius` | Corner radius in rem units, 0 through 2 |

Run `go run ./cmd/theme check my-site` before activation. Validation does not write files. Activation replaces only the generated `public/css/theme.css`. Keep custom rules in `public/css/site.css` and design choices in the manifest. Commit the manifest and generated CSS together. Deploy the public files and refresh any cached stylesheet. No server rebuild is needed for subsequent preset changes.

Presets share templates and content. Change markup in `resources/views/` and rebuild the binary for those changes. The control panel has its own styles.

## The contact form and blocks

**The form.** `content/forms/contact.yaml` is an ordinary Skriveri form: a name, an email, an optional subject, and a message. The Contact page (`content/collections/pages/contact.md`) shows it because its **Form** field is `contact`; `resources/views/pages/show.html` draws whatever form a page picks with `{{with .Entry.Form "form"}}{{template "skriveri::form" .}}{{end}}`. Skriveri's own route takes the post (`/skriveri/forms/contact`), so there is no handler to write. Edit the form in the control panel (Forms), or the file. To show a different form on the page, pick another in the page's Form field; to remove the contact page, delete the `contact` entry (and the form, if you don't want it).

Each message is kept as a file under `storage/skriveri/submissions` (outside `content/`, and ignored by Git) and shown in the control panel's Forms page. Nothing is emailed until you turn it on: add a connection to `content/forms/contact.yaml`, or use Forms, Contact, Connect in the panel.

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

A form file names its recipients and doesn't read `.env`. Sending also needs a real `MAIL_MAILER` and `MAIL_FROM_ADDRESS` (`MAIL_MAILER=log` only writes to the log), and each email is a queued job: with `QUEUE_CONNECTION=database`, run `laravel queue:work` beside `laravel serve`, or use `QUEUE_CONNECTION=sync` while you try it. Messages are kept either way. The form has a honeypot and a limit of 10 posts a minute for each visitor. Its styles are the `.skriveri-form` rules in `public/css/site.css`. Skriveri's [forms guide](https://github.com/caskstack/skriveri/blob/main/docs/forms.md) has the rest.

**Blocks.** Pages have a **Blocks** field: sections an editor adds, reorders, and switches off in the control panel, drawn below the page's text. The starter has four types, `text`, `image`, `quote`, and `form`, defined in `content/blueprints/pages.yaml`, each drawn by `resources/views/blocks/<type>.html`; `resources/views/pages/show.html` renders them with `{{skriveriBlocks (.Entry.Blocks "blocks")}}`. The Building blocks page (`/building-blocks`) uses them. To add a type, add a set to the blueprint and a view with its handle; to drop one, remove both. To stop using blocks, remove the `blocks` field and that line of the view. Skriveri's [rendering guide](https://github.com/caskstack/skriveri/blob/main/docs/rendering.md#structured-content) has the details.

## Storing entries in the database

The starter can [cache public HTML](../docs/static-caching.md) for anonymous visits. Follow the tagged workspace instructions in the guide to try the optional cache.

Entries are files by default. [Git integration](../docs/git-integration.md) can commit each content change locally with the signed-in editor’s name and email. Use the workspace instructions in the guide when trying a release tag. To keep them in the SQLite database instead (collections and blueprints stay files):

```bash
# 1. In .env, uncomment SKRIVERI_DRIVER=database
laravel migrate                            # the skriveri_entries table (already there if you migrated before)
laravel skriveri:import content --dry-run  # see what would be copied
laravel skriveri:import content            # copy the entries into the database
```

`laravel skriveri:export content-export` writes them back out as files. PostgreSQL works too: add `postgres.Driver` from `go.laravel.com/db/postgres` to `Drivers` in `bootstrap/app.go`, run `go mod tidy`, and set `DATABASE_URL`.

## Connecting an agent

`.mcp.json` starts Skriveri's MCP server over standard input and output with `go run . skriveri:mcp`, so a coding agent that reads it, such as Claude Code, can use the CMS tools as soon as you open the project: list collections, read a collection's JSON Schema, and read, create, update, and delete entries. Agents create drafts unless asked to publish. `AGENTS.md` (and `CLAUDE.md`, which points to it) describes the project for coding agents.

For a client that has no project file, configure the same command:

```json
{
  "mcpServers": {
    "skriveri": { "command": "go", "args": ["run", ".", "skriveri:mcp"], "cwd": "/path/to/your/site" }
  }
}
```

Add `"--read-only"` to the arguments to leave out the tools that change content. For a faster start, build the binary (`go build -o app .`) and use `"command": "./app", "args": ["skriveri:mcp"]`.

An agent that doesn't run on your machine can connect over HTTP. The route is off by default; turn it on with `SKRIVERI_MCP_ENABLED=true` and a token of at least 32 characters in `SKRIVERI_MCP_TOKEN` (`openssl rand -hex 32`). See Skriveri's [agents guide](https://github.com/caskstack/skriveri/blob/main/docs/agents.md).

The `skriveri:*` console commands print JSON with `--json`, such as `laravel skriveri:entries blog --json`.

## Deploying

Build one binary, with your Go code and templates inside:

```bash
go build -o app .                              # or GOOS=linux GOARCH=amd64 go build -o app .
```

Put `public/`, `content/`, and `storage/` next to it on the server and start it from that directory (or set `APP_BASE_PATH`). It listens on `127.0.0.1:8000`; set `SERVER_HOST=0.0.0.0` to accept connections from other machines, such as behind a reverse proxy.

Production checklist:

- [ ] `APP_ENV=production` and `APP_DEBUG=false`.
- [ ] `APP_KEY` set to a new key for production: `./app key:generate --show`.
- [ ] `APP_URL` set to the site's address, such as `https://example.com`. In production Laravel answers only requests for that host and its subdomains.
- [ ] Tables created: `./app migrate --force`.
- [ ] A user created: `./app user:create you@example.com`. Without one, nobody can open the control panel.
- [ ] HTTPS in front of the application, usually from a reverse proxy or load balancer; if one sits in front, list it in `m.Proxies` in `bootstrap/app.go` so the application builds `https://` URLs.
- [ ] `storage/` (the SQLite database, uploaded assets, and the contact form's submissions in `storage/skriveri/submissions`) and, with flat files, `content/` backed up. Control panel edits change the files on the server, so decide whether content is edited in production or in Git and deployed.
- [ ] Health checks pointed at `/up`.
- [ ] The `Sitemap:` line in `public/robots.txt` set to your domain.

Run the binary under a process manager, such as systemd, so it restarts with the machine. The framework's [deployment guide](https://laravel.com/go/docs/deployment) covers the rest.

## Licence

MIT. See [LICENSE](LICENSE). The application skeleton this kit starts from is Copyright (c) Laravel Holdings Inc., also under the MIT licence.
