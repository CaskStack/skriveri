---
id: 01M96QA4GTR2G2CR5VTDPXWHSH
created_at: 2026-12-06T22:22:33Z
updated_at: 2026-12-06T22:22:33Z
status: published
title: About this site
blocks:
  - type: text
    body: |
      Every section below this text is a **block** in the page's `blocks` field. Each block is written in the control panel, and each one renders with its own view in `resources/views/blocks/`.
  - type: quote
    text: Content should live in plain files that a person can read, edit, and compare in Git.
    cite: The Skriveri design notes
  - type: facts
    heading: Skriveri at a glance
    items:
      - label: Framework
        value: Laravel Go
      - label: Storage
        value: Markdown files, or a database
      - label: Views
        value: Plain HTML templates
  - type: text
    enabled: false
    body: |
      This block is switched off. It stays in the file, but it never reaches the site.
---

This is the example site for **Skriveri**, a content management system for [Laravel Go](https://laravel.com/go). It's a deliberately small application: five HTML views, one stylesheet, and a `content` directory of Markdown files.

## What's inside

- The home page lists the latest posts with the `skriveriEntries` view function, and highlights the featured ones.
- `/blog` and `/blog/{slug}` use Skriveri's `Index` and `Show` handlers.
- This page is an entry in the `pages` collection, served at `/{slug}`.
- The control panel is at [/cp](/cp). It's open while `APP_ENV` is `local`; in production it stays closed until you configure who may use it.

## Editing the content

Change a file in `content/` and reload the page. Or open the control panel, or connect an agent with `./app skriveri:mcp`. All three go through the same rules.
