# Visual Markdown editing

Visual editing is optional in Skriveri v0.17.0 and later. The original v0.17.0 release reports 0.15.0 in the panel and MCP. Use v0.17.1 for the corrected version. If you copied the starter from an earlier tag, run `go get github.com/caskstack/skriveri@v0.17.1` from the starter directory and rebuild. See the [starter instructions](../starter/README.md#install-and-run).

## Enable one field

In **Structure**, choose a Markdown field, turn on **Enable visual editor** and save the blueprint. Or add the setting below to an existing field, preserving its other settings.

```yaml
- handle: content
  display: Content
  type: markdown
  config:
    visual: true
```

Start with a new draft. Select **Visual editor**, enter some text and select a few words. Choose **Bold** or **Italic**, or use Ctrl+B and Ctrl+I (Command on Mac). Try a heading, quote or list. Use **Paragraph** to return to regular text. For a link, select the words first, choose **Link**, enter a site path such as `/visit`, a fragment or an HTTP or HTTPS URL, then choose **Set link**. A path is a literal URL. It will need updating when the destination moves.

Use **Review Markdown** to see exactly what will replace the field. **Apply changes** updates only the form. Check the live preview and save the entry separately. **Cancel** or Escape offers a discard choice after a change. Undo and redo apply to this editing session. Plain-text paste drops formatting and images. Add images with alt text and captions using the existing [asset and block fields](starter-kit.md#the-contact-form-and-blocks).

## Preserve existing content

Write and Preview remain available. The visual editor accepts single-line paragraphs separated by one blank line, ATX headings, simple quotes, flat dash lists and consecutive ordered lists starting at 1, asterisk emphasis and simple links. It opens a document only when reserialization reproduces its source. Code fences, image syntax, raw HTML, tables and other unsupported constructs stay in Write. Nothing is converted on open. If Apply is unavailable, review the message and generated source. Remove extra blank lines, undo mixed formatting or copy your work back to Write. A changed underlying field must be reviewed before replacing it.

**Disabling the setting** removes the visual button. No migration or export is needed. The existing Markdown string, character limit, public renderer, revisions, CLI and agent tools continue to use the same contract. Keep the default safe Markdown renderer enabled. This editor is a convenience for authors and is not a substitute for server validation.

## Implementation and checks

ProseMirror provides structured selections, transactions, keyboard commands, lists and history in the panel. The site needs no editor runtime. Skriveri uses a restricted schema, plain-text clipboard input and a Markdown serializer. ProseMirror JSON and pasted HTML are never saved. Before applying, the editor parses its output again and checks that it reproduces the edited document. It also compares the underlying field with its opening value. No partial update is sent on failure.

The [control-panel tests](../resources/js/fields/VisualEditor.test.tsx) cover opt-in behavior, validation and discard. The [browser journey](../scripts/editor/journey.cjs) uses an isolated practice blueprint and checks the version in the panel against the installed module on published builds.

[Cross-client tests](../visual_markdown_test.go) exercise the same Markdown through CLI and MCP updates, length limits, full-text search, rendering, API reads and export to a fresh installation from both stores.

Still open for this milestone are richer block and asset integration, reference-aware internal links, real Word and Google Docs paste sessions, and human keyboard and screen-reader evaluation. Record human results with the [pilot guide](editor-pilot.md).
