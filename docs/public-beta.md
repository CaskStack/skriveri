# Skriveri 0.5.0 public beta

> **Historical release guide.** The checkout below installs v0.5.0. For a new site, use the [current starter](../starter/README.md#install-and-run). If you already have the starter running, skip the checkout and follow the numbered asset steps.

This release adds shared alt text and captions, file moves that update content, and cached JPEG and PNG sizes. The starter adds a **Cover image** field to pages. Existing sites can keep their blueprints and templates.

## Try it on a fresh site

Use Git and Go 1.27.1 or newer. The starter includes the built panel, sign-in, example pages and SQLite. Run these commands in a new directory. The Go workspace selects the CMS source from the same checkout as the starter.

```bash
git clone --depth 1 --branch v0.5.0 https://github.com/CaskStack/skriveri.git
cd skriveri/starter
go work init . ..
cp .env.example .env
go run . key:generate
go run . migrate
go run . user:create editor@example.test
go run . serve
```

Choose a local password when prompted. Open [the panel](http://127.0.0.1:8000/cp) and sign in. Keep this development server local. For a standalone site, see the [starter guide](../starter/README.md).

1. In **Assets**, upload a JPEG or PNG. Open its details, describe the image in **Alt text**, add a caption and choose **Save details**. These details apply immediately wherever a view uses them.

   ![Asset details for ridge.png with the alt text, caption and new path fields](screenshots/asset-details.png)

2. Open **Pages → About**. Change the title, leave the slug as `about`, and use **Choose a file** under **Cover image**. Select your upload and choose **Add file**.
3. Choose **Preview**. Compare the unsaved title and cover with [the public page](http://127.0.0.1:8000/about) in another tab. Visitors should still see the previous page.

   ![Unsaved page and its preview showing the new title, cover image and caption](screenshots/page-preview.png)

4. Leave the page published and choose **Save**. Refresh the public page to see the changes. In **Assets**, give the file a new lowercase name with its original extension and choose **Move file**. Refresh the page again and check the image's new URL.

## Upgrade from v0.4.0

1. Back up your application, module files, content directory, database, uploads and private storage together. See the [backup guide](reliability-0.3.2.md). Content export alone omits uploads, asset metadata and submissions.
2. For a staging copy without a Go workspace, clone the source alongside the app as `../skriveri`. Run `go work init . ../skriveri` in the app to test the checkout, then run the tests and doctor below. For a pinned upgrade to v0.5.0, start in a clean staging copy outside that workspace and run all four commands.

   ```bash
   go get github.com/caskstack/skriveri@v0.5.0
   go mod tidy
   go test ./...
   go run . skriveri:doctor
   ```

3. Rebuild and restart your app. No new database migration is required from v0.4.0. Confirm existing images load and check a test move before opening editing. When upgrading from v0.3.x, custom stores also need the [navigation](navigation.md) and [page tree](page-trees.md) repositories introduced in v0.4.0.
4. The application needs write access to `asset-metadata/` under its content directory, even with the database driver. Share this directory across instances and back it up with the assets disk. Metadata files are YAML keyed by a hash of the asset path. Existing assets start with empty descriptions.

To roll back, pause writes and restore the previous build and module files. If paths or content changed, restore matching content, database and media snapshots together. Verify the original pages and file URLs before resuming edits.

## Using shared descriptions

For a single-image field named `cover`, the starter's [page view](../starter/resources/views/pages/show.html) uses the original image and the shared text.

```html
{{with .Entry.Asset "cover"}}{{if .IsImage}}
<figure>
    <img src="{{.URL}}" alt="{{.Alt}}">
    {{with .Caption}}<figcaption>{{.}}</figcaption>{{end}}
</figure>
{{end}}{{end}}
```

The console accepts the same paths as the panel. For a file named `ridge.png` in the assets root, try these commands in the starter directory.

```bash
go run . skriveri:asset:metadata ridge.png --alt="Four ridges beneath a pale sun" --caption="Evening on the coast range" --json
go run . skriveri:asset:move ridge.png --to=evening.png --json
go run . skriveri:asset:variant evening.png --width=960 --height=540 --json
```

Supply both text values on every edit. Use an empty string to clear one. Alt text accepts up to 512 characters and captions up to 4,096. Agents can use [the MCP tools](agents.md) `set_asset_metadata`, `move_asset` and `asset_variant`. All three are omitted in read-only mode.

## Image limits and cache behaviour

- A JPEG or PNG can be up to 16 MiB, 16 million pixels and 16,384 pixels per side for resizing. Other upload types can still use their original URLs.
- `{{skriveriAssetVariant "evening.png" 960 540}}` fits the image within the requested bounds, preserving its proportions without enlargement. Give one or both dimensions in pixels, up to 2,048 each. Use zero to omit one dimension. Panel thumbnails fit within 320 × 240. Choose fixed sizes in the template to limit cache growth.
- Live previews use the original asset URL and skip the variant cache. The first regular request writes a copy on the assets disk under `.skriveri-variants/`. Skriveri reads and hashes the source bytes even on a cache hit. Replacing a file with different bytes produces a new URL. Older copies can remain publicly accessible. Include them and any CDN caches in takedowns. Keep the original path in content.

## Move limits and recovery

A move requires permission to view, upload and delete assets, manage folders when changing directories, and edit affected content. Choose a free destination with the same extension. Skriveri checks current `assets` fields in entries, global sets and terms, including nested fields. Review URLs in Markdown, templates and external links yourself. Restoring a historical revision can bring an old path back.

A move spans the disk and the content store. Avoid concurrent edits during moves, especially across servers. If recovery is incomplete, keep both copies, inspect the references and metadata at each path, and verify the affected pages before removing either copy. See [other beta limitations](architecture.md#known-limits).

## Report a problem

[Search or open a GitHub issue](https://github.com/CaskStack/skriveri/issues). Include the module version or Git commit, Go version, driver, assets disk, steps to reproduce and what you expected. For an image problem, include its format, dimensions and file size. Remove credentials, preview URLs, private content and personal information.
