# Manage starter themes

Run these commands from the starter application root using a developer account. File permissions govern access. Give readers access to the manifests and reserve write access to themes, storage and public CSS for trusted developers. These commands are local and do not create panel routes or agent permissions.

```sh
go run ./cmd/theme scaffold harbor
go run ./cmd/theme check harbor --json
go run ./cmd/theme preview harbor --json
go run ./cmd/theme activate harbor
go run ./cmd/theme rollback
```

Edit `themes/harbor/theme.yaml` after scaffolding. Choose a name of up to 48 lowercase ASCII letters, digits and hyphens beginning with a letter. To install a reviewed local manifest instead, place it in `incoming/theme.yaml` inside the application and run `go run ./cmd/theme install orchard incoming/theme.yaml`. The installer copies only that file and refuses existing names, absolute paths, parent segments and symlinks. Keep the source directory trusted throughout the operation.

Run `go run ./cmd/theme list` to check all installed presets. The version 1 format allows a single YAML document up to 16 KiB. It accepts quoted six-digit hex colors for accent and dark_accent, sans or serif headings, a measure of 32–52 rem and a radius of 0–2 rem. Both accents need 4.5 to 1 contrast against the starter surfaces. Unknown keys fail validation.

Open the private preview at `storage/theme-preview/harbor.html` locally. This self-contained sample uses the generated styles without loading application data, scripts or remote resources. Check the actual site separately in staging, including dark mode and mobile layouts.

Activation replaces `public/css/theme.css` by rename. Publish that file with your application and purge any caches serving the previous asset. Run one activation at a time. The prior generated CSS stays in `storage/theme-rollback.css` for one-step rollback. Activating identical CSS preserves the existing backup. Rollback swaps the two stylesheets and requires a valid generated backup. Keep backups across deployments if rollback is needed on another host. The CLI does not change content, routes or templates.

Both files are staged before activation. If a write or rename fails, the command preserves the rollback file and attempts to restore the active CSS. Each rename is atomic on supported filesystems, but the pair can be interrupted. If the command stops unexpectedly or reports a failed restore, check `public/css/theme.css`, `storage/theme-rollback.css` and their `.tmp` siblings before retrying. Once you confirm that no activation is running, save copies of all four files that exist. The staged `storage/theme-rollback.css.tmp` can contain the last active design. Check its contents against a trusted copy before restoring it. Move leftover temporary files aside before trying again.

Append `--json` last for machine output. Successful commands exit 0 with an action and theme names on stdout. Preview also returns the relative HTML path. Errors exit 1 and emit a single JSON error on stderr when running the compiled command. Go's launcher can add its own diagnostics, so use `go build -o theme-tool ./cmd/theme` for scripted use.
