# Writing Skriveri documentation

Choose one primary reader and one outcome. A tutorial teaches by building something, a how-to solves one problem, a reference describes an interface and an explanation describes why a mechanism works. Link to related pages instead of duplicating instructions.

## Article metadata

Use YAML front matter for new public articles under `docs/`. Existing documents without metadata remain valid. Indexes, historical notes and contributor material can omit it.

```yaml
---
title: Publish a page
description: Create a page and check its public URL in another browser.
type: tutorial
audience: editor
since: "0.8.0"
---
```

- Match the title to one level-one heading. Use a unique lowercase kebab-case filename.
- Describe the result in one sentence. Choose `tutorial`, `how-to`, `reference` or `explanation` for type.
- Choose `developer`, `editor`, `agent` or `contributor` for audience.
- Quote the earliest supported release for these instructions in `since`. Preserve the original version in historical guides.

## Write and verify

1. Start with the outcome, prerequisites, working directory and version. Name the required permissions and storage driver when they matter.
2. Use numbered steps, exact **control labels**, inline `paths` and fenced examples with a language. Mark fragments clearly. Include imports for complete programs and a visible success check after changes.
3. Explain what visitors see, what stays private, and how to undo changes. Show a common failure and its remedy. Use fictional data and redact credentials and private URLs.
4. Give screenshots descriptive alternative text. Keep the steps readable without images, color or a mouse.
5. Use relative Markdown links and stable headings. Test the instructions on a clean checkout, check any affected examples, and record the commands and results in the pull request.
6. Link the article from the [index](README.md), update [coverage](coverage.md), and add upgrade steps when configuration, data or defaults change. Include the public page in the site's AI index when publishing.

## Review an existing page

Check commands, defaults and version pins against the release being documented. Keep old upgrade commands in their historical guide and link new users to the current starter. Preserve existing anchors or update every inbound link.
