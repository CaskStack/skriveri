---
id: 01M97R8K001TK0TGSSR4H5XR4V
status: published
date: 2026-11-02
created_at: 2026-12-07T00:00:00Z
updated_at: 2026-12-07T00:00:00Z
title: Welcome to Skriveri Starter
excerpt: This site is a Laravel Go application with Skriveri installed, a theme, and a handful of posts. Here's what's in it and where to start.
category: basics
featured: true
related:
  - 01M97R8KZ8QT0D7WX3HK199Z3R
  - 01M97R8MYGFRY2ZWAVD49CJGDH
---

You're looking at the Skriveri starter kit: a complete [Laravel Go](https://laravel.com/go) application with [Skriveri](https://github.com/caskstack/skriveri), a content management system, already installed. It has a blog, pages, a control panel you sign in to, and an MCP server for AI agents. Everything you see is yours to change.

## What's in the box

- **A blog and pages.** Posts live at `/blog/{slug}` and pages at `/{slug}`, like the [About](/about) page. The blog has an index with pagination, an [Atom feed](/feed.xml), and every public page is listed in the [sitemap](/sitemap.xml).
- **Content in plain files.** Every post and page is a Markdown file under `content/collections/`, so your content is in Git with your code.
- **A control panel** at `/cp`, for writing and publishing without touching a file. Only users you create can sign in.
- **An MCP server**, so a coding agent such as Claude Code can read and write content through the same rules as the control panel.
- **A theme** made of Go HTML templates and local CSS. No JavaScript build, no external fonts.

## Where things are

| You want to change | Edit |
| --- | --- |
| Posts and pages | `content/collections/` or the control panel |
| The fields a post has | `content/blueprints/blog.yaml` |
| The site's look | `themes/` and `public/css/site.css` |
| The page templates | `resources/views/` |
| The site's name | `APP_NAME` in `.env` |

## Read on

The next four posts form a short guide. Start with [writing content](/blog/writing-content), then [the control panel](/blog/the-control-panel), [working with agents](/blog/working-with-agents), and [deploying your site](/blog/deploying-your-site).
