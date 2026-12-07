---
id: 01M96QA4GS4M46KEJZK412P880
created_at: 2026-12-06T22:22:33Z
updated_at: 2026-12-06T22:22:33Z
status: published
date: 2026-10-14
title: Introducing Skriveri
excerpt: Skriveri is a content management system for Laravel Go. Install one package and your application gets collections, blueprints, a control panel, and an MCP server for agents.
featured: true
category: product
tags:
  - laravel-go
  - flat-files
---

Most Go web applications eventually need a few pages that someone other than a developer can change: a blog, an about page, release notes. The usual answers are a hosted headless CMS, which adds another service and another bill, or a database table and an admin screen you write yourself.

**Skriveri** is a third answer. It is a package for [Laravel Go](https://laravel.com/go) that brings a content model, a storage layer, and a control panel into the application you already have.

## One line in `bootstrap/app.go`

```go
Packages: []laravel.Package{skriveri.New()},
```

That line gives you:

- **Collections and blueprints.** A collection is a set of entries, such as `blog` or `pages`. A blueprint lists the fields each entry has.
- **A control panel** at `/cp` for listing, creating, editing, and deleting entries.
- **Console commands** such as `skriveri:entries blog` and `skriveri:doctor`, each with `--json` output.
- **Rendering helpers** for your own views: `skriveri.Show`, `skriveri.Index`, and view functions such as `skriveriEntries`.
- **An MCP server**, so an agent can read and write content under the same rules as a person.

## Your routes stay yours

Skriveri doesn't take over your router. You decide which URLs show content and which views render it. This site, for example, is a handful of routes in `routes/web.go` and five HTML views.

The rest of this blog walks through the pieces one at a time.
