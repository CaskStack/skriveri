---
id: 01M96QA4GTR2G2CR5VTCQZZ96W
status: draft
date: 2026-12-04
created_at: 2026-12-06T22:22:33Z
updated_at: 2026-12-06T22:22:33Z
title: Rendering pages with Go views
excerpt: Skriveri's Show and Index handlers render your own html/template views. A look at the view model and the view functions.
category: guides
tags:
  - views
  - laravel-go
---

*Draft: still being written.*

`skriveri.Show("blog", "blog.show")` renders a view with the entry whose slug the route names. A missing, draft, or scheduled entry answers `404`.
