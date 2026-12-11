# Skriveri Starter

A ready-to-run [Laravel Go](https://laravel.com/go) application with [Skriveri](https://github.com/caskstack/skriveri), a CMS, installed. It's a blog and pages website with a theme, example content, a control panel you sign in to, and an MCP server for AI agents.

- Posts at `/blog/{slug}`, a paginated blog index, pages at `/{slug}`, a home page, an Atom feed at `/feed.xml`, and `/sitemap.xml`.
- A contact form at `/contact`: its fields, and where messages go, are in `content/forms/contact.yaml`. Messages are kept and emailed.
- Content in Markdown files under `content/`, checked against blueprints, editable in the control panel, from the console, or by an agent.
- A control panel at `/cp` that only signed-in users can open, in every environment.
- Server-rendered Go templates and one CSS file. No JavaScript build, no external fonts or scripts. Light and dark themes follow the visitor's system.
- SQLite for users and sessions, so the only requirement is Go.

Skriveri and Laravel Go are both in beta, so expect changes. Skriveri is not affiliated with or endorsed by Laravel.

## Requirements

- Go 1.27 or later.
- Optionally, the [Laravel CLI](https://laravel.com/go/docs/installation#installing-the-laravel-cli) (`laravel`). Every command below also works as `go run . <command>`.

## Install and run

Copy this directory to wherever your project lives, then, from inside it:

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
| The look | `public/css/site.css`: colours and fonts are custom properties at the top |
| The templates | `resources/views/`: `layout.html`, `home.html`, `blog/`, `pages/`, `auth/login.html`, `errors/` |
| The home page's text | `resources/views/home.html` |
| The contact form | `content/forms/contact.yaml` (its fields, success message, and the `to:` address), or the control panel's Forms page. The page is `resources/views/contact.html` and its route is in `routes/web.go`. |
| The menu | Pages with "Show in the menu" switched on appear in it, ordered by "Menu position" |
| Routes | `routes/web.go`, and the `route:` of each collection |
| Description and social tags | `Head` in `bootstrap/app.go`, and `site/site.go` for posts and pages |

Each entry is a Markdown file with YAML front matter; the file name is its slug. Drafts (`status: draft`) and posts dated in the future (scheduled) aren't shown on the site, in the feed, or in the sitemap. The example content includes one of each.

After editing content files by hand, check them:

```bash
laravel skriveri:doctor
```

## The contact form

`content/forms/contact.yaml` is the form at `/contact`: a name, an email, an optional subject, and a message. The page draws it with `{{template "skriveri::form" (skriveriForm "contact")}}`, and Skriveri's own route takes the post (`/skriveri/forms/contact`), so there is no handler to write. Each message is kept as a file under `storage/skriveri/submissions` (outside `content/`, and ignored by Git), shown in the control panel's Forms page, and emailed.

Before it can reach you:

1. **Set the recipient.** The email connection's `to:` in `content/forms/contact.yaml` is `hello@example.com`, a placeholder: a form file names its recipients, and doesn't read `.env`. Change it, here or in the control panel (Forms, Contact, Connect).
2. **Set up mail.** `MAIL_MAILER` is `log` in `.env.example`, which writes messages to the log instead of sending them. Set a real mailer (see the framework's mail guide) and `MAIL_FROM_ADDRESS`, the sender.
3. **Run the queue.** Each email is a queued job. With `QUEUE_CONNECTION=database`, run `laravel queue:work` beside `laravel serve`, or set `QUEUE_CONNECTION=sync` to send inside the request while you try it out. Messages are kept either way.

The form has a honeypot and a limit of 10 submissions a minute for each visitor. Add a field, change the success message, or close the form on a date in the file or the panel; `laravel skriveri:forms`, `skriveri:submissions contact`, and `skriveri:submissions:export contact` work from the console. To style it, edit the `.skriveri-form` rules in `public/css/site.css`, or copy the form's views from Skriveri's module into `resources/views/vendor/skriveri/` and change them. Skriveri's [forms guide](https://github.com/caskstack/skriveri/blob/main/docs/forms.md) has the rest.

## Storing entries in the database

Entries are files by default, which suits content you keep in Git. To keep them in the SQLite database instead (collections and blueprints stay files):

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
- [ ] `storage/` (the SQLite database and, with flat files, the contact form's submissions in `storage/skriveri/submissions`) and, with flat files, `content/` backed up. Control panel edits change the files on the server, so decide whether content is edited in production or in Git and deployed.
- [ ] The contact form's `to:` address set, a real `MAIL_MAILER` and `MAIL_FROM_ADDRESS` in `.env`, and `./app queue:work` running under the process manager (or `QUEUE_CONNECTION=sync`).
- [ ] Health checks pointed at `/up`.
- [ ] The `Sitemap:` line in `public/robots.txt` set to your domain.

Run the binary under a process manager, such as systemd, so it restarts with the machine. The framework's [deployment guide](https://laravel.com/go/docs/deployment) covers the rest.

## Licence

MIT. See [LICENSE](LICENSE). The application skeleton this kit starts from is Copyright (c) Laravel Holdings Inc., also under the MIT licence.
