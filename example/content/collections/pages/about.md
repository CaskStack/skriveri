---
id: 01M96QA4GTR2G2CR5VTDPXWHSH
created_at: 2026-12-06T22:22:33Z
updated_at: 2026-12-06T22:22:33Z
status: published
title: About this site
---

This is the example site for **Skriveri**, a content management system for [Laravel Go](https://laravel.com/go). It's a deliberately small application: five HTML views, one stylesheet, and a `content` directory of Markdown files.

## What's inside

- The home page lists the latest posts with the `skriveriEntries` view function, and highlights the featured ones.
- `/blog` and `/blog/{slug}` use Skriveri's `Index` and `Show` handlers.
- This page is an entry in the `pages` collection, served at `/{slug}`.
- The control panel is at [/cp](/cp). It's open while `APP_ENV` is `local`; in production it stays closed until you configure who may use it.

## Editing the content

Change a file in `content/` and reload the page. Or open the control panel, or connect an agent with `./app skriveri:mcp`. All three go through the same rules.
