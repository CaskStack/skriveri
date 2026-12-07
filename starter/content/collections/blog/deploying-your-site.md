---
id: 01M97R8PX01SPRW2G01YJNRQPA
status: published
date: 2026-11-30
created_at: 2026-12-07T00:00:00Z
updated_at: 2026-12-07T00:00:00Z
title: Deploying your site
excerpt: Your site builds to a single binary. Here's what goes on the server with it, and the settings to check before you go live.
category: deploying
series: guide
related:
  - 01M97R8K001TK0TGSSR4H5XR4V
---

A Laravel Go application compiles to one binary with your Go code and templates inside it. Build it on your machine or in CI:

```bash
go build -o app .
```

If the server runs another system, set `GOOS` and `GOARCH`, such as `GOOS=linux GOARCH=amd64 go build -o app .`.

## What goes on the server

Put these next to the binary, and start it from that directory:

- `public/`, the stylesheet and other static files;
- `content/`, your collections, blueprints, and, with flat files, your entries;
- `storage/`, where the SQLite database lives.

## Settings

Set these in `.env` on the server, or in your host's environment:

```ini
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:...        # ./app key:generate --show
APP_URL=https://example.com
```

Then create the database tables and your first user:

```bash
./app migrate --force
./app user:create you@example.com
```

Serve the site over HTTPS: the session cookie that keeps you signed in to the control panel travels with every request. Usually a reverse proxy or load balancer handles HTTPS in front of the binary.

## Content in production

With flat-file storage, the entries are files on the server. Edits you make in the control panel change those files, so either edit only in production and back the directory up, or edit in Git and deploy, and treat the production panel as read-mostly. For a site edited mostly in the browser, the database driver may suit better: set `SKRIVERI_DRIVER=database` and copy your entries in with `skriveri:import`.

Run `./app` under a process manager such as systemd so it restarts with the machine. The application answers `/up` with a `200` once it has started, for health checks.
