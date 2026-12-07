---
id: 01M96QA4GPQ86YAJCMCJR2AVTS
created_at: 2026-12-06T22:22:33Z
updated_at: 2026-12-06T22:22:33Z
status: published
date: 2026-11-12
title: Blueprints describe your content
excerpt: A blueprint lists the fields an entry has, in order. Skriveri validates every save against it and exports it as JSON Schema for agents and scripts.
featured: true
category: guides
tags:
  - blueprints
  - json-schema
related:
  - 01M96QA4GMS53DY9R9YWW60PDZ
  - 01M96QA4GQJ0HFNGQDKXE3S1EE
---

A blueprint is a YAML file that lists fields. This blog's blueprint, trimmed:

```yaml
title: Blog post
fields:
  - handle: title
    type: text
    required: true
  - handle: category
    type: select
    config:
      options: [product, guides, agents]
  - handle: related
    type: entries
    config:
      collection: blog
```

## Field types

| Type | Holds |
| --- | --- |
| `text`, `textarea` | A line, or several lines, of text |
| `markdown` | Markdown, rendered to HTML on the site |
| `toggle` | `true` or `false` |
| `select` | One of a list of options |
| `date`, `integer`, `slug` | What their names say |
| `entries` | Links to other entries, by ID |

## Errors that say what to fix

Every save goes through the blueprint, whether it comes from the control panel, the console, or an agent. A failed save names each field and what a valid value looks like, such as *"must be one of product, guides, agents"*, so the person or agent can correct it in one go.

## A schema for machines

`skriveri:schema blog` prints the blueprint as JSON Schema (draft 2020-12), which is what an agent reads before it writes an entry.
