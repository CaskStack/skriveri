# Navigation menus

On the development branch for v0.4.0, choose **Navigation → New menu** in the control panel. Give the menu a title and a stable handle such as `main`. Add links, arrange them and choose **Create menu**. A saved change is visible the next time the site renders that menu. Adding a menu does not change collection routes or entry URLs.

## Arrange links

Choose **Entry** to follow a page when its slug changes. Leave the label blank to use its current title. Choose **URL** for a fixed destination and supply its label. Use a root-relative path, a fragment or an explicit HTTP, HTTPS, mailto or tel link.

Use the drag handle or the Move up, Move down, Indent and Outdent buttons. Keyboard users can tab to a button and press Enter or Space. Moving a parent carries its children with it. A menu can contain 500 links across eight levels. **Extra fields** accepts a JSON object such as `{"badge":"New","button":true}`. These fields are public template data. Keep private values out of them.

## Files and rendering

Both entry drivers store menus as configuration in `content/navigation/{handle}.yaml`. Non-default sites use `content/navigation/{site}/{handle}.yaml`. The path determines the handle and site. Here is a complete `main.yaml` for a site with a blog.

```yaml
title: Main
items:
  - label: Home
    url: /
  - label: Blog
    url: /blog
    children:
      - label: Archive
        url: /blog/archive
        data:
          badge: New
```

To link an entry, replace the item's `url` with `entry` and its 26-character ID. The control panel offers a picker. In a view, render a recursive partial, for example `resources/views/partials/menu.html`.

```html
<ul>
  {{range .}}
    <li>
      <a href="{{.URL}}">{{.Label}}{{with .Data.badge}} · {{.}}{{end}}</a>
      {{with .Children}}{{template "partials.menu" .}}{{end}}
    </li>
  {{end}}
</ul>
```

Call the partial from the layout.

```html
{{with skriveriNavigation "main"}}
  <nav aria-label="Main">{{template "partials.menu" .}}</nav>
{{end}}
```

A missing menu renders nothing. Draft, scheduled, deleted, cross-site or unroutable entries hide their entire branch until available. A fixed URL has no publication checks. Deleting a menu leaves its entries intact. Import and export copy all sites' menus, preserving the original YAML when the configuration directory is shared.

## Console and Go

```sh
go run . skriveri:navigation:save footer --title=Footer --items='[{"label":"Contact","url":"/contact"}]' --json
go run . skriveri:navigations --json
go run . skriveri:navigation footer --json
go run . skriveri:navigation:delete footer --yes --json
```

Use `cms.Navigations(ctx)` and `cms.Navigation(ctx, handle)` to read definitions and `cms.PublicNavigation(ctx, handle)` for resolved links. `cms.CreateNavigation` refuses duplicates. `cms.SaveNavigation` replaces a complete menu or creates a new one. Fetch the current tree before editing and send all links to retain. Without a version the latest save wins; pass the `storage.NavigationVersion` of the menu you read with `skriveri.WithExpectedVersion` to fail with a `*storage.VersionConflictError` instead, as the control panel does. `cms.DeleteNavigation(ctx, handle)` removes the active site's menu with that handle. It needs delete access to the menu and does not check a version, so a menu edited elsewhere is removed without warning. Its entries are unaffected. See [agent tools](agents.md) and [extension permissions](extensions.md).
