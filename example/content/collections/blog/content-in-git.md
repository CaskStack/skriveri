---
id: 01M96QA4GQJ0HFNGQDKXE3S1EE
status: published
date: 2026-10-29
created_at: 2026-12-06T22:22:33Z
updated_at: 2026-12-06T22:22:33Z
title: Your content is a folder of Markdown files
excerpt: With the flat-file driver, every entry is a Markdown file with YAML front matter. Review content changes in pull requests and roll them back with Git.
category: guides
tags:
  - git
  - flat-files
related:
  - 01M96QA4GPQ86YAJCMCJR2AVTS
  - 01M96QA4GTR2G2CR5VTCQZZ96W
---

Open the `content` directory of this site and you'll find everything it shows:

```text
content/
├── blueprints/
│   ├── blog.yaml
│   └── pages.yaml
└── collections/
    ├── blog.yaml
    ├── blog/
    │   └── introducing-skriveri.md
    ├── pages.yaml
    └── pages/
        └── about.md
```

Each entry is one file, and the file name is the slug. The front matter holds the entry's attributes and fields; the body is its `content` field.

## Clean diffs

Skriveri writes the front matter keys in a fixed order, so saving an entry from the control panel changes only the lines you changed. A file you write by hand without an `id` or timestamps gets them added the first time Skriveri reads it.

## Changes show up while the site runs

The flat-file store watches the directory. Edit a file in your editor, or `git pull` a colleague's change, and the next request sees it, with no restart.

## When a file is wrong

A file with broken YAML doesn't take the site down. Skriveri skips it and lists it with what to fix:

```bash
./app skriveri:doctor
```

The control panel's dashboard shows the same list.
