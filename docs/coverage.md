# Documentation coverage

This inventory covers the v1.0.0-rc.3 release candidate. **Guide** means a reader can follow a worked task. **Reference** means behavior is described but a standalone walkthrough is missing. **Partial** identifies missing instructions. These labels measure coverage, not the outcome of a test run.

| Capability | Status and source | Next evidence to add |
| --- | --- | --- |
| Compatibility and stability | [Supported contracts](compatibility.md), [Go changes](../scripts/compat-go/README.md), [wire examples](../scripts/compat-wire/README.md) | Recheck compiler and framework versions at RC |
| Deployment safeguards | [Reference](security.md) and [private reports](../SECURITY.md) | Recheck advisories before every release |
| Performance | [SQLite measurements](performance.md) | Repeat flagged comparisons on a dedicated runner |
| Appearance controls | [Editor and developer guide](../starter/README.md#change-the-design), [template fallback](theme-templates.md) | Observe a theme change and restore with a screen reader |
| Installation and registration | [Guide](../starter/README.md), [package reference](../README.md#install) | Time a fresh install through publication |
| Starter kits and onboarding | [Designer guide and notice block](starter-kits.md) | Observe first-time editors customizing a kit |
| Starter layouts, feeds and sitemap | [Guide](starter-kit.md), [minimal example](../example/README.md) | Rebuild a feed from scratch |
| Configuration, control panel access and actors | [Reference](../README.md#settings), [access](../README.md#who-can-use-the-control-panel) | Show denied and allowed sign-ins |
| Collections, entries, routes and status | [Guide](../README.md#quick-start) | Explain draft visibility with two browsers |
| Blueprint editor, schema and reusable fieldsets | [Guide](structure.md) | Include a rejected schema change |
| Scalar fields, references, groups, grids and blocks | [Reference](../README.md#structured-content) | Field-by-field validation examples |
| Concurrent edits | [Guide](content-integrity.md) | Demonstrate custom repository integration |
| Redirects and SEO fields | [Guide](redirects-seo.md) | Show a custom site router |
| Content API | [Guide](content-api.md) | Walk through an authenticated client |
| Static caching and invalidation | [Guide](static-caching.md) | Check the lifetime across multiple instances |
| Visual Markdown editing | [Guide](visual-editing.md) | Record real paste sessions and screen-reader results |
| Live preview | [Guide](public-beta.md) | Refresh screenshots on current release |
| Drafts, working copies, scheduling and revision comparison | [Guide](working-copies.md) | Show editor conflict recovery |
| Revision restore and retention | [Reference](../README.md#revisions) | Walk through a restore |
| Navigation menus | [Guide](navigation.md) | Demonstrate an external link |
| Page trees, breadcrumbs and nested URLs | [Guide](page-trees.md) | Demonstrate redirects after a move |
| Taxonomies and terms | [Reference](../README.md#taxonomies) | Build a tag archive |
| Global sets | [Reference](../README.md#global-sets) | Edit a site footer |
| Uploads, metadata, moves, references and image variants | [Guide](public-beta.md), [reference](../README.md#assets) | Explain interrupted moves to editors |
| Forms, uploads, spam, delivery, exports and retention | [Guide](forms.md) | Show the submission inbox |
| Flat-file Git history and commit recovery | [Guide](git-integration.md) | Review attribution before sharing history |
| Substring and full-text search, filters and reindexing | [Guide](full-text-search.md) | Build a public search form |
| Templates, Inertia, pagination and public rendering | [Guide](rendering.md) | Show a complete docs layout |
| Flat files, database, imports and exports | [Reference](../README.md#storage-drivers) | Validate a full migration round trip |
| Backup and recovery | [Guide](operations.md#restore-a-backup) | Measure a production-sized recovery |
| Console commands and diagnostics | [Reference](../README.md#console-commands) | Check against command registration |
| Go services and storage contracts | [Partial](../README.md#using-content-from-go), [architecture](architecture.md) | Index the exported API |
| Extensions, hooks, abilities and custom fields | [Guide](extensions.md) | Compile a sample extension |
| MCP transports, tools, resources and read-only use | [Guide](agents.md) | Add client-specific setup checks |
| Control panel data and validation | [Reference](control-panel-contract.md) | Separate editor tasks from wire formats |
| Production operations | [Guide](operations.md) | Rehearse a production restore |

## Editor workflow evidence

The [browser job](../.github/workflows/editor.yml) exercises the published dependency and source checkout on flat files and SQLite. Each run requires an executed journey with two editors and a signed-out visitor. See the [editor handbook](editor-handbook.md) for conflict resolution and recovery.

### Validation focus

In [Chromium 141.0.7390.37 on the published SQLite starter](https://github.com/CaskStack/skriveri/actions/runs/49646236039/job/152906360718), a submission with an empty text block displayed the error summary but focus did not reach it. This affects focus order and error identification (WCAG 2.2 criteria 2.4.3 and 3.3.1). Skriveri v0.15.0 moves focus when the summary mounts in entry and global editors. A regression test checks that clearing one error while correcting another does not steal focus. The browser check activates the error link by keyboard and verifies that the nested field receives focus, has `aria-invalid="true"` and references a nonempty error through `aria-describedby`.

### Keyboard and zoom

After moving Blog above About with the keyboard, the [editor journey](../scripts/editor/journey.cjs) checks that focus follows Blog and a status region reports its new position and level. At 200% browser zoom it checks that the next Tab stop after the title has visible keyboard focus, that its center is unobscured and that Save can receive a click.

**[Candidate evidence and remaining tasks](rc3.md).** Record three first-time editor sessions, fixes and retests, and a [screen-reader walkthrough](editor-pilot.md#screen-reader-and-keyboard-walkthrough) at normal and 200% browser zoom. The Chromium job checks actual tab zoom through a temporary extension in its disposable test profile. A human still needs to check visibility, reading order and spoken feedback.

## Developer paths

Use the [field and API reference](developer-reference.md) to find a specific interface. The [project guides](project-guides.md) cover six builds from a blog to an agent-assisted preview. For a deployment, follow [the recovery guide](operations.md).

## Inventory boundaries

The [documentation index](README.md) links the release guides, task guides, engineering references, starter and example READMEs. [Writing conventions](writing.md) and this inventory are contributor material. The [roadmap](plans/roadmap.md) is planning material. Agent instruction files, framework skills, license files and sample entries under the example and starter content trees belong to their respective projects. Keep them out of the public manual.

For each release, compare this table with the package settings, field registry, control panel, public handlers, console commands and MCP tools. Add new rows, check the links and record remaining gaps in the same pull request.
