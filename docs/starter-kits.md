---
title: Design and publish a site with a starter kit
description: Install a standalone site, replace sample content, switch its theme and build a reusable notice block.
type: tutorial
audience: developer
since: "0.18.0"
---

# Design and publish a site with a starter kit

Start with a clean Skriveri checkout, Go 1.27.1 or later in the 1.27 line and a writable parent directory. The first build needs access to download Go modules. The generated Laravel Go app uses the published Skriveri version in its own `go.mod`, flat files for content and SQLite for accounts and sessions. No frontend build is required.

| Kit | Command name | Starting point |
| --- | --- | --- |
| Nord | `nord` | An editorial site with a reading list |
| Fjord | `fjord` | A software site with product updates |
| Vingård | `vingard` | A hospitality site with visitor information |

## Install a separate site

From the repository root, start the guided installer.

```sh
cd starter
go run ./cmd/kit
```

Choose `vingard` and enter `../my-site`. Review the destination, requirements and file list before confirming. To repeat the same install from a script, use these commands **instead** from `starter/`.

```sh
go run ./cmd/kit --kit vingard --dest ../my-site --dry-run --json
go run ./cmd/kit --kit vingard --dest ../my-site
```

The parent must exist. An existing destination, even an empty directory, stops the install. If interrupted, check whether the destination appeared. Retry the same command if it is absent. Otherwise inspect it and use a fresh name for a second copy. If a source file fails verification, start from a fresh checkout. Make design changes in the generated site.

From `starter/`, move into your new site. Replace the email with yours and enter a unique password when prompted.

```sh
cd ../my-site
cp .env.example .env
go run . key:generate
go run . migrate
go run . user:create editor@example.com
go run . serve
```

Open [the public site](http://127.0.0.1:8000/) and [sign in to the panel](http://127.0.0.1:8000/cp). Keep the server local. Each site needs its own key and account. Keep `.env`, the SQLite database and private form submissions out of shared templates.

## Publish your first page

1. Under **Pages**, open the page at `/about`. Replace **Description** with a sentence about your site. Preserve its slug and save the live page. Check the new introduction on the home page.
2. Create a page titled `Opening hours` with slug `hours`. In **Content**, enter `Open Saturday from 10 am to 4 pm.` Add a **Text** block with arrival instructions. Turn on **Show in the menu** and set **Menu position** to `5`.
3. Save as a draft. Check that a signed-out visitor gets a 404 at [the new address](http://127.0.0.1:8000/hours). Preview the draft, enable publication and save. Reload the same address signed out and check the hours, instructions and menu link.
4. Replace the sample blog post and review `/contact`. Submit a fictional message locally and find it under **Forms**. Check [delivery settings](forms.md) before promising a reply.

On a narrow screen, check that long menu titles wrap and the form fits. Use Tab and Shift+Tab to reach the skip link, navigation and form fields. Check visible focus and activate links with Enter. Repeat in light and dark modes.

## Switch the public design

Stop the server before backing up. For this local flat-file exercise, copy the whole generated directory, including hidden files and storage, to a **new private location**. Keep the backup outside the web root. See [operations](operations.md) for production backups.

From the generated site, try another preset.

```sh
go run ./cmd/theme list
go run ./cmd/theme check nord
go run ./cmd/theme activate nord
```

Restart the server and reload `/hours`. The preset changes colors, heading font, line length and corners. The page, its menu position, the kit illustration and the control panel remain intact. Return with `go run ./cmd/theme activate vingard`. To restore the entire exercise, stop the server, copy the private backup to a fresh directory, start it there and verify the page and sign-in before retiring the other copy.

| To change | Edit in the generated site |
| --- | --- |
| Brand name | `APP_NAME` in `.env`, then restart |
| Home layout and decorative art | `resources/views/home.html`, `public/kit.svg` and `public/css/kit.css` |
| Header, navigation and footer | `resources/views/layout.html` |
| Preset values | `themes/<name>/theme.yaml`, then check and activate the preset to regenerate `public/css/theme.css` |
| Page sections | `content/blueprints/pages.yaml` and `resources/views/blocks/` |

## Extend the kit with a notice block

Give editors a reusable section for changes to opening hours. Stop the server. Append this fragment to the existing `blocks` field's `sets` list in `content/blueprints/pages.yaml`, aligned with `- handle: quote`.

```yaml
      - handle: notice
        display: Notice
        fields:
          - handle: message
            type: text
            display: Message
            required: true
```

Create `resources/views/blocks/notice.html` with this complete template.

```html
<aside class="block" aria-label="Notice">
    <p><strong>Notice</strong> {{.Get "message"}}</p>
</aside>
```

The page view passes enabled blocks to `skriveriBlocks`. The handle selects the template, and Go's HTML template escaping keeps the message plain text. No new route or panel component is needed.

Run `go run . skriveri:doctor` and restart the server. Edit **Opening hours**, choose **Add block** → **Notice**, enter `Last entry at 3 pm.` and save. Confirm the notice appears once on `/hours`. Switch it off, save and check that the message disappears. To remove this extension, delete all notice instances from content before removing the set and template. See [structured rendering](rendering.md) for more examples.

## Maintain the distributed samples

For contributors changing the installer itself, `starter/cmd/kit/files.sha256` lists the permitted source files and their SHA-256 digests. Paths under `kits/vingard/`, for example, lose that prefix in the output. All three theme manifests travel with every site. A shared file and a kit file cannot target the same output path.

Review each change in a clean checkout. For a new file, add a line with a hyphen, two spaces and the path relative to `starter/`. Never include live content, credentials, private uploads or submissions. From `starter/`, run `go generate ./cmd/kit`, review the manifest diff and run `go test ./cmd/kit`. Repeat the dry run for each design before shipping.
