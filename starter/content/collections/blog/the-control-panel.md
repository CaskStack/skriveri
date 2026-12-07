---
id: 01M97R8MYGFRY2ZWAVD49CJGDH
status: published
date: 2026-11-16
created_at: 2026-12-07T00:00:00Z
updated_at: 2026-12-07T00:00:00Z
title: Working in the control panel
excerpt: Sign in at /cp to write, edit, and publish posts and pages in the browser, with the same validation as every other way in.
category: editing
series: guide
related:
  - 01M97R8KZ8QT0D7WX3HK199Z3R
---

The control panel is at [/cp](/cp). It's the friendliest way to edit content, and it works the same whether your entries are files or rows in a database.

## Signing in

Only signed-in users can open the panel, in every environment, including on your own machine. There's no sign-up page: you create users from the command line.

```bash
laravel user:create you@example.com
```

The command asks for a password (at least 8 characters). Run it again with the same email address to change the password. Then visit `/login`, or go straight to `/cp` and you'll be sent to sign in first.

## Writing and publishing

The dashboard lists your collections. Open **Blog** to see every post, including drafts and scheduled ones, and search them by title. **Create** opens an empty post with the fields from the blueprint: the title, the excerpt, a Markdown editor for the content, and so on.

When you save, Skriveri checks the post against its blueprint. A missing title or an excerpt that's too long is reported next to the field, and nothing is saved until it's fixed.

Set the status to **published** to put the post on the site. Give it a future date to schedule it instead.

## What the panel writes

With the default flat-file storage, saving a post writes its Markdown file under `content/collections/blog/`. Commit it like any other change. Edits made in the panel and edits made in a text editor are the same thing, so use whichever suits the moment.
