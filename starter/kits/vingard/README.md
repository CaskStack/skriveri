# Vingård

A hospitality website built with [Skriveri](https://github.com/caskstack/skriveri), a CMS for [Laravel Go](https://laravel.com/go). It has a blog, pages, a contact form, a control panel at `/cp`, and an MCP server for AI agents. Skriveri and Laravel Go are both in beta.

## Run it

You need Go 1.27.1 or later. SQLite is included. From this directory:

```bash
cp .env.example .env
go run . key:generate
go run . migrate
go run . user:create you@example.com
go run . serve
```

Open <http://127.0.0.1:8000> for the site and <http://127.0.0.1:8000/cp> for the control panel. There is no sign-up page: `user:create` makes the users who may sign in. If you have the [Laravel CLI](https://laravel.com/go/docs/installation#installing-the-laravel-cli), `laravel <command>` works in place of `go run . <command>`.

## Where things are

| To change | Edit |
| --- | --- |
| Posts and pages | The control panel, or `content/collections/` |
| The fields of a post or page | `content/blueprints/` |
| The contact form | `content/forms/contact.yaml`, or Forms in the control panel |
| The templates | `resources/views/` |
| The look | `public/css/site.css`, and the preset in `themes/` |
| The site's name | `APP_NAME` in `.env` |

Each entry is a Markdown file with YAML front matter. Drafts and posts dated in the future are not shown on the site. After editing content files by hand, run `go run . skriveri:doctor`.

## Design presets

```sh
go run ./cmd/theme list
go run ./cmd/theme check vingard
go run ./cmd/theme activate vingard
```

Append `--json` for machine-readable output. Activation rewrites only `public/css/theme.css`. Keep your own rules in `public/css/site.css`.

## Connecting an agent

`.mcp.json` starts Skriveri's MCP server with `go run . skriveri:mcp`, so a coding agent that reads it, such as Claude Code, can list collections, read their JSON Schema, and read, create, update and delete entries as soon as you open the project. Agents create drafts unless asked to publish. `AGENTS.md` describes the project for coding agents, and the skills under `.agents/skills/` point them to the framework's docs. See Skriveri's [agents guide](https://github.com/caskstack/skriveri/blob/main/docs/agents.md).

## Deploying

```bash
go build -o app .
```

Put `public/`, `content/` and `storage/` next to the binary and start it from that directory. Before going live, set `APP_ENV=production`, `APP_DEBUG=false`, a new `APP_KEY` (`./app key:generate --show`) and `APP_URL`; run `./app migrate --force` and `./app user:create`; put HTTPS in front; and back up `storage/` and `content/`. The framework's [deployment guide](https://laravel.com/go/docs/deployment) has the rest.

## Licence

MIT. See [LICENSE](LICENSE).
