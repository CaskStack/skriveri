---
title: Publish your first page
description: Install Skriveri in the starter or an existing Laravel Go site and verify a public page.
type: tutorial
audience: developer
since: "0.8.0"
---

# Publish your first page

Skriveri is a CMS for Laravel Go. You define what a page contains and how it looks. Editors can then publish pages without changing the templates. With the default driver, you can also review changes to Markdown files in Git.

You'll publish a page called **Visiting hours**. Choose **A** for a working site with sign-in or **B** to add a section to a site you already run. Both paths use Git, Go 1.27.1 or newer and a local terminal. The first build downloads Go modules. Keep the development server on your own computer.

## A. Start with a new site

In an empty directory, check out the public beta. Create a Go workspace so the starter uses the CMS from that same tag.

```bash
git clone --depth 1 --branch v1.0.0-rc.2 https://github.com/CaskStack/skriveri.git
cd skriveri/starter
go work init . ..
cp .env.example .env
go run . key:generate
go run . migrate
go run . user:create editor@example.test
go run . serve
```

Choose a local password of at least eight characters when prompted. Migration creates the SQLite tables for sign-in and sessions. The pages themselves live in files.

1. Visit [the sample page](http://127.0.0.1:8000/about). You should see **About**.
2. Open [the control panel](http://127.0.0.1:8000/cp) and sign in as `editor@example.test`.
3. Open **Pages** and create an entry. Enter **Visiting hours** as the title, use `visiting-hours` as the slug and enter `Open **Saturday** from 10 to 4.` in **Content**.
4. Publish the entry. Open [Visiting hours](http://127.0.0.1:8000/visiting-hours) in a private window. You should see the title and **Saturday** in bold.

The **collection** groups related entries. Its file, `content/collections/pages.yaml`, maps the slug to `/{slug}`. The **blueprint** in `content/blueprints/pages.yaml` defines the fields. The view in `resources/views/pages/show.html` renders the submitted title and Markdown. To see the saved entry, look in `content/collections/pages/visiting-hours.md`.

Skip to [Check your work](#check-your-work).

## B. Add a section to an existing application

Start in a local Laravel Go v0.2.0 application with a working application key, web routes and embedded views. Use a new Git branch. These steps assume the default content path and flat files, an unused `visits` collection and an available `/visits` prefix.

```bash
go get github.com/caskstack/skriveri@v1.0.0-rc.2
```

Import `"github.com/caskstack/skriveri"` in `bootstrap/app.go`. Add `skriveri.New()` to the existing packages in `laravel.Options`. If this is the first package, add this field inside the options literal.

```go
Packages: []laravel.Package{skriveri.New()},
```

Keep the control panel disabled for this file-based exercise by setting `SKRIVERI_CP_ENABLED=false` in your local `.env`. Before enabling it on a shared site, [configure access](../README.md#who-can-use-the-control-panel).

```bash
go mod tidy
go run . skriveri:make:collection visits --route '/visits/{slug}'
```

Inspect `content/collections/visits.yaml` and the generated `content/blueprints/visits.yaml`. The blueprint provides a required title and a Markdown content field. To add an optional field, append these lines under `fields` at the same indentation as the other list items.

```yaml
  - handle: phone
    type: text
    display: Phone
```

Create `content/collections/visits/visiting-hours.md`, making the directory if needed. Use the following contents.

```markdown
---
status: published
title: Visiting hours
phone: "555-0100"
---

Open **Saturday** from 10 to 4.
```

Import `"github.com/caskstack/skriveri"` in `routes/web.go`. Inside the web route function, add this line before any catch-all route. Here `route` is the router argument. If the application already calls `cms.Routes`, skip this line because that call registers the same route.

```go
route.Get("/visits/{slug}", skriveri.Show("visits", "visits.show"))
```

Create `resources/views/visits/show.html` with the following contents.

```html
<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>{{.Entry.Title}}</title></head>
<body>
  <main>
    <h1>{{.Entry.Title}}</h1>
    {{.Entry.Content}}
    {{with .Entry.Get "phone"}}<p>Call {{.}}</p>{{end}}
  </main>
</body>
</html>
```

Run `go run . serve`. Open [the visits page](http://127.0.0.1:8000/visits/visiting-hours). Expect **Visiting hours**, a bold **Saturday** and the phone number. Remove the phone line from the Markdown and reload. The entire call paragraph disappears.

## Check your work

From a second terminal in the application directory, run `go run . skriveri:doctor --json`. Resolve any content errors before continuing. Use `go run . skriveri:entry pages visiting-hours --json` for A or `go run . skriveri:entry visits visiting-hours --json` for B. Look for a published status and the title you entered.

| Symptom | What to check |
| --- | --- |
| Go cannot find the module | Run commands beside the application's `go.mod`. For A this is the `starter` directory. |
| Address already in use | Start with `SERVER_PORT=8080 go run . serve` and use port 8080 in the links. |
| Starter sign-in fails | Check that you migrated the starter database. Rerunning `user:create` for the same email resets its password. |
| Page returns 404 | Check publication status, the filename and route prefix. Restart the application after changing routes. |
| The view cannot be found | Check the plural directory name and that the application's embedded view files include it. Rebuild after editing templates. |

Stop the server with Ctrl+C. Continue with [rendering and layouts](rendering.md), [blueprint editing](structure.md) or [the starter guide](../starter/README.md).

Maintainers can run `bash scripts/check-first-page.sh` from a clean repository checkout to exercise the starter, including a file-based version of the page above. The script needs Bash, Git, OpenSSL and Go.
