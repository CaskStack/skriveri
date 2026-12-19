# Skriveri documentation

Skriveri runs inside a Laravel Go application. The starter includes sign-in, sample content and views. Use the package directly if you already have an application.

## Start here

- [Evaluate RC.4 and record the release decision](rc3.md).
- [Override a public template](theme-templates.md) or [change site appearance](../starter/README.md#editor-appearance).

- [Choose Nord, Fjord or Vingård](starter-kits.md), publish a page and add a custom block.
- [Publish your first page](getting-started.md) in the starter or your own Laravel Go site.
- [Run the starter](../starter/README.md#install-and-run) and explore [what it includes](starter-kit.md).
- [Install in an existing app](../README.md#install), then [publish a blog post](../README.md#quick-start).
- Compare the starter with the [small example site](../example/README.md) to see a minimal setup.

## Edit a site

- [Enable visual editing](visual-editing.md) on individual Markdown fields.
- [Follow the illustrated editor handbook](editor-handbook.md) to practice on a training site. Site owners can [prepare an isolated editor session](editor-pilot.md).
- [Protect edits and review public fields](content-integrity.md).
- [Redirect old links and set search and sharing metadata](redirects-seo.md).
- [Arrange pages in a tree](page-trees.md) to change their hierarchy or [edit a navigation menu](navigation.md) to change the links visitors see.
- [Find an entry by its words](full-text-search.md), [preview unsaved changes](../README.md#live-preview) and [schedule a working copy](working-copies.md).
- [Manage uploads](../README.md#assets), [compare revisions](working-copies.md#compare-revisions) and [manage forms and submissions](forms.md).

## Build a site

- [Choose a starter project](project-guides.md), [look up fields and commands](developer-reference.md) or [deploy and recover a site](operations.md).

- [Define content files](../README.md#content-files), [edit blueprints and fieldsets](structure.md) and [model nested content](../README.md#structured-content).
- [Group entries with taxonomies](../README.md#taxonomies) and [share values across pages](../README.md#global-sets).
- [Render public pages](rendering.md), [query published content](full-text-search.md#query-a-public-site) and [connect an extension](extensions.md).
- [Configure the package](../README.md#settings), [control panel access](../README.md#who-can-use-the-control-panel) and [storage](../README.md#storage-drivers).
- [Use Go](../README.md#using-content-from-go), [run console commands](../README.md#console-commands) or [connect an MCP client](agents.md).
- [Publish a JSON feed](content-api.md) with selected fields from a collection.
- [Cache public HTML](static-caching.md) and verify that publishing refreshes the page.
- [Record local Git commits](git-integration.md) for flat-file changes and recover a missed commit.
- [Check production defaults](security.md) and [report a security concern privately](../SECURITY.md).
- [Check downstream integrations](downstream.md) against a candidate and the published module.
- [Reproduce the SQLite performance measurements](performance.md) before sizing a deployment.
- [Deploy the starter](../starter/README.md#deploying). Check [known limits](architecture.md#known-limits) before accepting writes.

## Upgrade an existing installation

Check the [compatibility matrix](compatibility.md) before upgrading. The starter pins the last published version until the next tag is available.

Read each applicable step in order. Use the version in your application's `go.mod` as the starting point. Test on a copy, including uploads and private storage.

| Target | Changes and migration notes |
| --- | --- |
| 0.3.2 | [Reliability and recovery](reliability-0.3.2.md) |
| 0.4.0 | [Navigation](navigation.md) and [page trees](page-trees.md) |
| 0.5.0 | [Asset metadata, moves and image sizes](public-beta.md) |
| 0.6.0 | [Blueprints and reusable fieldsets](structure.md) |
| 0.7.0 | [Working copies and scheduling](working-copies.md) |
| 0.8.0 | [Search migration and reindexing](full-text-search.md#upgrade-from-v070) |
| 0.9.0 | [Optional Git history and transaction fix](git-integration.md#upgrade-from-v080) |
| 0.10.0 | [Static caching, off by default](static-caching.md#upgrade-from-v090) |
| 0.11.0 | [Read-only Content API, off by default](content-api.md#upgrade-from-v0100) |
| 0.12.0 | [Optional redirects and SEO fields](redirects-seo.md#upgrade-from-v0110) |
| 0.13.0 | [Required write versions and explicit nested feed fields](content-integrity.md#upgrade-from-v0120) |
| 0.14.0 | [Upgrade and restore a populated site](operations.md#upgrade-to-v0140) and [recover an interrupted import](transfer-recovery.md) |
| 0.15.0 | [Practice the editor workflow](editor-pilot.md) |
| 0.17.1 | [Enable visual editing](visual-editing.md) |
| 0.18.0 | [Install a starter kit in a new directory](starter-kits.md) |
| 0.19.0 | [Review the candidate contracts](compatibility.md) |
| 1.0.0-rc.1 | [Rehearse the candidate upgrade](rc1.md) |
| 1.0.0-rc.2 | [Upgrade from RC.1](rc2.md#upgrade-from-rc1) |
| 1.0.0-rc.3 | [Upgrade from RC.2](rc3.md#upgrade-from-rc2) |
| 1.0.0-rc.4 | [Upgrade from RC.2](rc3.md#upgrade-from-rc2). RC.3 cannot be installed. |

If you installed the v0.17.0 beta, it includes visual editing but identifies itself as 0.15.0 in the panel and MCP. For the correction, run `go get github.com/caskstack/skriveri@v0.17.1` in your application, run its tests and rebuild the binary to include the updated panel. This release adds no migrations. Existing sites retain their settings. Use the [optional practice site](editor-pilot.md) to try the [editor workflow](editor-handbook.md) in isolation. The [screen-reader walkthrough and pilot observations](coverage.md#editor-workflow-evidence) remain pending.

## Contribute

Read the [architecture](architecture.md) and [control panel contract](control-panel-contract.md) for implementation details. The [v1.0.0 roadmap](plans/roadmap.md) proposes release criteria and preserves the [beta release history](plans/roadmap.md#beta-release-milestones). Use the [coverage inventory](coverage.md) to find gaps and the [writing guide](writing.md) to submit a change.
