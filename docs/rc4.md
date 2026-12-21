---
title: Evaluate Skriveri 1.0.0-rc.4
description: Upgrade from RC.3, verify panel contrast and repeat the accessibility and recovery checks.
type: how-to
audience: developer
since: "1.0.0-rc.4"
---

# Evaluate Skriveri 1.0.0-rc.4

RC.4 improves light-mode control panel contrast, including the **Visual editor** button on the Markdown toolbar. The previous light accent measured 4.37 to 1 on the recessed background. The panel tests now require a ratio of at least 4.5 to 1 for accent text on all three standard backgrounds in both color schemes.

## Upgrade from RC.3

Use a [backup copy](operations.md#back-up-the-site) and keep the previous binary and its assets available. For earlier versions, complete the [RC.3 upgrade](rc3.md#upgrade-from-rc2) first. Laravel Go remains at v0.4.0. This update adds no schema migration or public API change.

```sh
go get github.com/caskstack/skriveri@v1.0.0-rc.4
go mod tidy
go list -m github.com/caskstack/skriveri go.laravel.com
go test ./...
go build -o site .
./site skriveri:doctor --json
```

Use the application's usual entry point if it differs. Restart the application with the rebuilt binary and refresh any cached panel assets. Check the reported version and open a Markdown field with visual editing enabled. Verify the button in both color schemes and check keyboard focus when opening and closing the dialog.

The [starter](../starter/README.md) pins RC.4. Existing sites can update the dependency without copying starter content. The [recovery drill](operations.md#rehearse-the-upgrade-from-source) exercises upgrades from RC.3 and earlier releases and reopens each upgraded site in a fresh process.

## Before stable

Repeat the [editor walkthrough](editor-pilot.md) on the exact candidate, including spoken feedback, keyboard operation and 200% zoom. Record three first-time editor observations, two consenting site pilots, production-sized recovery and operator handoff. See the [remaining decisions](plans/roadmap.md#remaining-release-decisions) and [reporting policy](../SECURITY.md). Automated tests alone cannot establish accessibility conformance.
