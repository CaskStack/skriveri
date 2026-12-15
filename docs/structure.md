# Blueprint editor and reusable fieldsets

In Skriveri v0.6.0, **Structure** lets you edit the fields on an entry or global set without opening a YAML file. A blueprint describes a complete editing form. A reusable fieldset contributes fields to one or more blueprints. Each entry or global set stores its own values.

## Try it in the starter

Use Git and Go 1.27.1 or newer. Run these commands in a new directory. The workspace uses the package from the same tag as the starter.

```bash
git clone --depth 1 --branch v0.6.0 https://github.com/CaskStack/skriveri.git
cd skriveri/starter
go work init . ..
cp .env.example .env
go run . key:generate
go run . migrate
go run . user:create editor@example.test
go run . serve
```

Sign in at [the local panel](http://127.0.0.1:8000/cp) and open **Structure**.

1. Choose **Fieldsets** and **New fieldset**. Name it **Metadata**. Choose **Add field**, enter **Summary** as its label and keep the text type. Choose **Create fieldset**.
2. Choose **Blueprints** and **New blueprint**. Name it **Stories**. Select **Metadata** and choose **Import**. Add a local text field labelled **Title**. Choose **Create blueprint**.
3. Under **Collections**, create **Articles** using the **Stories** blueprint. You can choose a sort field and set revision history here. Leave the public route blank for this exercise.
4. Under **Global sets**, create **Contact** using the same blueprint. Open the new entry page for Articles, then the Contact global set. Both show Summary followed by Title.
5. Edit Metadata and change the label of Summary. Reopen both forms to see the shared change.

![The Stories blueprint with Metadata imported and a local Title field](screenshots/blueprint-editor.png)

Use the arrow buttons to reorder local fields, imported fieldsets, blocks or sort rules. Group and grid fields accept nested fields. Replicators have named block types with their own fields. Removing a block from a definition can invalidate stored content. Use a migration when a change requires rewriting values.

## Files on disk

The default configuration root is `content/`. Both drivers use the same files. In `fieldsets/metadata.yaml` the field is defined once.

```yaml
title: Metadata
fields:
  - handle: summary
    type: text
    display: Summary
```

In `blueprints/stories.yaml`, imports are handles in display order.

```yaml
title: Stories
imports: [metadata]
fields:
  - handle: title
    type: text
    display: Title
```

Skriveri expands imports before local fields. An imported group, grid or replicator keeps its children. A fieldset must contain at least one field and cannot import another fieldset. Missing or repeated imports and duplicate field handles are errors. The configuration check runs against every blueprint that imports a changed fieldset. The entry schema, validation, panel and public rendering all use the expanded fields.

## Access and safe changes

Structure reads and writes require the `manage blueprints` ability. With no authorizer, anyone admitted to the panel can change structure. Restrict panel access to trusted administrators. Skriveri Pro requires super access for this ability. Site membership of existing definitions stays in configuration files.

Each save replaces one definition. The editor checks the catalog version and rejects stale saves. Copy your pending changes before reloading. Writes through one CMS instance are serialized for structure changes. Coordinate edits across servers, direct YAML changes and concurrent content writes. The check is not a distributed lock.

Before saving, Skriveri validates affected entries, global values and stored terms. A stricter requirement or removing a populated field can block a save. For a new required field, first add it as optional, fill it on existing records, then enable **Required**. Scans can take time on large collections. Repair unreadable files before saving. Use `go run . skriveri:doctor` to find problems.

Existing handles are fixed. Rename and deletion of entire definitions require a separate migration. The editor writes canonical YAML, so preserve comments separately or use version control. A new public route needs a matching application view and a restart. Check application-defined routes for conflicts. Reindex database search after changing searchable fields with `go run . skriveri:search:reindex`.

## Go, console and MCP

Use `cms.Structure(ctx)` to read the source catalog, then `cms.SaveStructure(ctx, change)` to save a complete definition. Set `change.Version` to the current catalog version and `change.Create` to true only for new definitions. Use the returned version for the next write.

The [agent guide](agents.md#blueprints-and-fieldsets) shows the JSON format and examples for `skriveri:structure`, `skriveri:structure:save`, `get_structure` and `save_structure`. Read-only MCP servers omit the save tool.

## Upgrade from v0.5.0

Back up the content directory, database and uploads together. In a staging copy of a standalone app, run the following commands.

```bash
go get github.com/caskstack/skriveri@v0.6.0
go mod tidy
go test ./...
go run . skriveri:doctor
```

No database migration is required. Existing blueprints without imports continue to work. Custom blueprint repositories can implement `storage.BlueprintSources` to support Structure. Use its `Sources` method for editing because `Find` and `All` return expanded definitions.

Export and import preserve fieldset files and source imports. Older versions cannot read blueprints with imports. Before rolling back, pause edits and restore matching configuration and content backups, or expand imports into local fields and remove the imports key. Test the restored forms before resuming editing.

[Report a problem](https://github.com/CaskStack/skriveri/issues) with the Go version, storage driver, affected field types and a small example without private content.
