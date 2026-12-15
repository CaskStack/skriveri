---
title: Six projects with the starter
description: Publish a blog, build a site for visitors, add a manual, test an extension and preview an agent draft.
type: tutorial
audience: developer
since: "0.8.0"
---

# Six projects with the starter

Use a local copy of the [starter](../starter/README.md#install-and-run) with the flat-file driver. Sign in at `/cp`. Each exercise stands alone. Use test data and a local mail sink so no demonstration reaches a customer.

## Publish a blog post and check the archive

1. Open **Blog** and create a post called **A walk through the orchard**. Set the slug to `orchard`, choose a date in the past and set the category to **Editing**.
2. Write an excerpt, for example “How we choose the first image for a story.” Add a paragraph in Content. Publish the post.
3. Visit `/blog/orchard` in a signed-out browser. The excerpt appears under the heading. Follow the Blog link to the archive.
4. Open `resources/views/blog/index.html`. The loop over `.Entries` displays a card for each post on this page. The pager uses `.Paginator.NextPageURL`. Temporarily set `skriveri.PerPage(1)` in the call to `cms.Routes` in `bootstrap/app.go`. Restart the local app with at least two posts published.
5. Follow **Older posts** and check the URL ends in `?page=2`. Restore the original page size and restart. The setting affects every collection using those automatic routes.

If the post is missing, inspect its saved status and date with `go run . skriveri:entry blog orchard --json`.

## Create a landing page and a shared footer

Create a Pages entry called **Visit us** with slug `visit`. Enable **Show in the menu** and set **Menu position** to 1. Add a heading and a text block describing opening hours. Publish and check `/visit`.

To put the same enquiry address on every page, run the following once on a starter without a `contact_info` global.

```bash
go run . skriveri:make:global contact_info
```

Open the new global's blueprint and append this item under `fields`.

```yaml
  - handle: inbox
    type: email
    display: Enquiry address
```

Set the value, then inspect it.

```bash
version=$(go run . skriveri:global contact_info --json | jq -er .version)
go run . skriveri:global:set contact_info inbox visit@example.test --if-version "$version"
go run . skriveri:global contact_info --json
```

Inside the footer in `resources/views/layout.html`, add this fragment.

```html
{{with (skriveriGlobal "contact_info").Get "inbox"}}
  <a href="mailto:{{.}}">Email us</a>
{{end}}
```

Restart to rebuild the embedded view. Check both the landing page and a blog post. Change the address in **Globals** and reload. Both links should now use the updated value.

## Turn a collection into a manual

Create a collection and give its pages a parent and child relationship.

```bash
go run . skriveri:make:collection manual --route '/manual/{slug}'
mkdir -p resources/views/manual
```

Add `tree: true` at the top level in `content/collections/manual.yaml`. The starter registers the nested wildcard for you. Save the following as `resources/views/manual/index.html`.

```html
{{template "layout" .}}
{{define "content"}}
  <h1>Manual</h1>
  <ul>
    {{range .Entries}}
      <li><a href="{{.URL}}">{{.Title}}</a></li>
    {{else}}
      <li>No pages published yet.</li>
    {{end}}
  </ul>
  {{template "pagination::links" .Paginator}}
{{end}}
```

Save the entry view as `resources/views/manual/show.html`.

```html
{{template "layout" .}}
{{define "content"}}
  <nav aria-label="Breadcrumb">
    <a href="/manual">Manual</a>
    {{range .Entry.Breadcrumbs}}
      {{if eq .ID $.Entry.ID}}<span aria-current="page">{{.Title}}</span>
      {{else}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
    {{end}}
  </nav>
  <h1>{{.Entry.Title}}</h1>
  {{.Entry.Content}}
{{end}}
```

Restart, publish **Guide** and **Install** with slugs `guide` and `install`, then open **Page tree**. Move Install immediately below Guide, indent once and save. Follow Install from `/manual`. Its URL should now be `/manual/guide/install`. Check that the breadcrumb links back to Guide.

Add an [ordered sidebar](page-trees.md#render-a-sidebar-and-trail) and try the [public search query](full-text-search.md#query-a-public-site) with collection `manual` and fields `title` and `content`. Search for a word from the body. Unpublish Guide and confirm the nested route no longer serves Install.

## Build a winery visit enquiry page

1. In **Assets**, upload a photo of the tasting room. Describe a useful detail in its alternative text, such as “Entrance beside the oak doors facing the courtyard.”
2. Create a trial form from the application directory. Leave connections empty for this exercise.

   ```bash
   go run . skriveri:make:form visits
   go run . skriveri:form visits --json
   ```

3. In **Pages**, create **Tasting room** with slug `tasting-room`. Set the cover to the photo. Add a text block with the hours and a second block with directions. Choose **Visits** in the Form field and publish.
4. Visit `/tasting-room` signed out. Submit the form with a fictitious name, `guest@example.test` and an enquiry. The form records a request. It does not reserve a time.
5. Check **Forms** for the submission and run `go run . skriveri:submissions visits --json` locally to compare the data. Confirm private values never appear on the public page.

Before accepting real requests, choose a [retention period](forms.md#retention-and-pruning) and test the [connection](forms.md#connections) that delivers each enquiry to staff.

## Test a content freeze extension

Work in the root of a Skriveri source checkout for this exercise. The [freeze example](extensions.md#a-worked-example-a-content-freeze) includes a complete extension and a test in `extension_example_test.go`.

```bash
go test . -run '^TestTheWorkedExampleFreezesContent$' -count=1 -v
```

Look for the named test and a pass. Follow the call to `cms.Extend` and find the authorization hook that refuses edits. For a local application, copy the example's implementation into your own package, import its dependencies, then register `NewFreeze(cms)` after the CMS in the application packages.

Set `SKRIVERI_FREEZE_UNTIL` to a future RFC 3339 timestamp and restart. Reading a page still works. An entry save should be denied, and `go run . skriveri:doctor` should report the freeze. Remove the setting, restart and verify an edit succeeds. This extension is an example supplied by the guide. Installing core alone does not enable it.

## Review an AI draft before saving it

Connect a [local MCP client](agents.md#connecting-a-local-agent-stdio) in the starter directory. Ask it to call `get_collection` for `pages` and inspect the schema. Then request `preview_entry` with these arguments.

```json
{
  "collection": "pages",
  "slug": "reading-room",
  "status": "draft",
  "data": {
    "title": "Reading room",
    "content": "Open on Saturday mornings."
  }
}
```

Resolve any returned problems. Open the returned path on the local site in a browser signed in to the panel. Check the title and hours. A signed-out visitor should see no new page.

Ask the client to call `end_preview` with the returned token. Only after an editor approves saving the draft, call `create_entry` with the same arguments. Reopen the draft in Pages and review it before publishing. The [preview protocol](agents.md#previewing-a-change) explains why a preview link alone never saves a page.
