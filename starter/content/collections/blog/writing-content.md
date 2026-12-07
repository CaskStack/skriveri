---
id: 01M97R8KZ8QT0D7WX3HK199Z3R
status: published
date: 2026-11-09
created_at: 2026-12-07T00:00:00Z
updated_at: 2026-12-07T00:00:00Z
title: Writing content
excerpt: 'Collections, blueprints, and entries: how Skriveri models content, and what an entry looks like on disk.'
category: basics
series: guide
related:
  - 01M97R8MYGFRY2ZWAVD49CJGDH
  - 01M97R8NXR9FWB7S4AR5ZRQ6TR
---

Skriveri organises content in three layers, and each is a file you can read.

## Collections

A **collection** is a set of entries, like this site's `blog` and `pages`. Its settings are a YAML file in `content/collections/`. The blog's says it has a title, that its entries are dated, and which URL each one gets:

```yaml
# content/collections/blog.yaml
title: Blog
route: /blog/{slug}
dated: true
```

The `route` is what puts a post on your site. When the application starts, it adds a page for every collection that has one.

## Blueprints

A **blueprint** lists the fields an entry has, in order. This site's blog posts have a title, an excerpt, the Markdown content, a category, a series, a featured switch, related posts, and an optional revision date. Each field has a type, which decides how the control panel shows it and what values are valid:

| Type | Holds | Used here for |
| --- | --- | --- |
| `text` | One line | The title |
| `textarea` | Plain paragraphs | The excerpt |
| `markdown` | Formatted text | The post itself |
| `select` | One of a list | The category |
| `slug` | A URL-safe name | The series, such as `guide` |
| `toggle` | Yes or no | Featured on the home page |
| `entries` | Links to entries | Related posts |
| `date` | A day | Revised on |
| `integer` | A whole number | A page's place in the menu |

Add a field by adding it to `content/blueprints/blog.yaml`; existing posts simply have no value for it. To see what a valid post must contain, run:

```bash
laravel skriveri:schema blog
```

## Entries

An **entry** is one Markdown file, named after its slug. The YAML front matter holds the entry's attributes and fields; the body below it is the `content` field:

```markdown
---
id: 01M97R8KZ8QT0D7WX3HK199Z3R
status: published
date: 2026-11-09
title: Writing content
category: basics
---

Skriveri organises content in three layers...
```

You can write a file like that by hand. Leave out the `id` and the timestamps, and Skriveri adds them the first time it reads the file. Then check that everything still reads:

```bash
laravel skriveri:doctor
```

## Drafts and scheduled posts

An entry's `status` is `draft` or `published`. Drafts never appear on the site. A published post dated in the future is **scheduled**: it appears by itself once its date passes. This blog has one of each, and neither shows up here; you can see both in the control panel.
