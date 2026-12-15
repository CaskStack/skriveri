---
title: Git integration
description: Record flat-file edits in a local Git checkout and recover an unsuccessful commit.
type: how-to
audience: developer
since: "0.9.0"
---

# Git integration

Skriveri v0.9.0 can record each flat-file content change in a local Git commit. An editor can publish a page, inspect the exact Markdown change and share it through the site's usual review process. The setting starts off. Skriveri never pushes, pulls or creates a remote.

## Try it in the starter

Use Go 1.27.1 or newer and Git. Create a local branch because checking out a release tag leaves Git in detached HEAD mode. The Go workspace uses the package from the same checkout.

```bash
git clone --depth 1 --branch v0.9.0 https://github.com/CaskStack/skriveri.git
cd skriveri
git switch -c editorial
cd starter
go work init . ..
cp .env.example .env
echo 'SKRIVERI_GIT_ENABLED=true' >> .env
go run . key:generate
go run . migrate
go run . user:create editor@example.test
go run . skriveri:doctor
go run . serve
```

Open the [control panel](http://127.0.0.1:8000/cp), sign in and open **Pages → About**. Change the title and save. In a second terminal in the starter directory, check the author and the changed file.

```bash
git log -1 --format='%an <%ae> %s'
git show HEAD -- content/collections/pages/about.md
git status --short
```

Try **Work on a copy** next. Saving the copy leaves Git history alone. **Publish now** commits the updated page.

## Upgrade from v0.8.0

```bash
go get github.com/caskstack/skriveri@v0.9.0
go mod tidy
go test ./...
```

There is no new database migration or content format. This version also fixes full-text searches inside application-default transactions on MySQL and MariaDB. Database sites and applications that supply a custom store must leave the Git setting off.

For a flat-file site, use a trusted, writable Git checkout on a local branch. Install Git on the application process's PATH. Check the working tree and commit the existing content you want as a baseline. Set `SKRIVERI_GIT_ENABLED=true` in the application's environment or set `cfg.GitEnabled = true` in Go. Restart long-running processes and run `go run . skriveri:doctor`.

## What enters history

- Each changed repository operation creates a commit. A slug move includes both paths. An action that writes several entries or definitions can create several commits.
- Ordinary entries **including drafts**, terms, globals, menus, page trees, blueprints, fieldsets, collections, taxonomies and form definitions can enter history. Review the content and Git authors before sharing a repository.
- Private working copies, revisions, submission data and uploaded assets are outside this integration. External filesystem edits and watcher reloads create no commits.
- The panel uses the editor supplied by `Config.User`. The starter supplies name and email. Set a privacy-safe address in your application if needed. The signed-in ID is the fallback when available. The console uses `console` and MCP uses `MCP`. Go callers can use `WithActor` or override attribution with `WithRevisionAuthor`. Anonymous writes use `Skriveri`. The fallback email is `skriveri@localhost`.
- Commits are local and unsigned. Git receives the complete bytes of the affected files, including any manual edits still present in those files. Use plain files without clean filters or Git LFS. Skriveri bypasses hooks and preserves unrelated staged and unstaged changes.

## Operating safely

Use a single writer per checkout. The application serializes writes within a store. Separate processes, including console commands, scheduler processes and manual Git operations, can still race between a save and the commit. Pause editing during deployment, branch changes and maintenance. Use a persistent checkout and back up runtime data separately.

If Git fails, **the saved content remains on disk**. On an Inertia save the panel tells the editor that content was saved and asks them to contact an administrator without repeating the save. Operators can see the affected paths in the application log and the dashboard's content problems. Each process remembers its ten most recent Git failures until restart. The doctor checks the current checkout, but a separate command cannot see another process's warning history.

Pause writers. Check `git log -1 --stat`, `git status --short`, `git diff` and `git diff --cached`. If the warning says Git committed but could not refresh the index, verify the commit and reconcile the index before continuing. Do not commit the change twice. Resolve any active Git operation, staged change to the same path, ignore rule or permissions problem. Review and commit the affected paths manually, including both sides of a move. For example, from the checkout root, recover a new page after checking that no other change touches the same file.

```bash
git add -- content/collections/pages/about.md
git diff --cached -- content/collections/pages/about.md
git commit --only -m "Recover saved About page" -- content/collections/pages/about.md
git show --stat HEAD
git status --short
```

Use the paths from the warning relative to your checkout. The `--only` option leaves unrelated staged files out of the commit. Confirm the saved page matches the commit and resume writers. Saving unchanged content does not retry a missed commit. Run the doctor again and verify the next edit with `git show`.

To disable automatic commits, unset `SKRIVERI_GIT_ENABLED` and restart the application. Existing commits and files remain intact. To roll back the package, restore the previous module files and deploy v0.8.0.

[Report a problem](https://github.com/CaskStack/skriveri/issues) with the Git version, operating system and steps to reproduce. Remove private content and author details first.
