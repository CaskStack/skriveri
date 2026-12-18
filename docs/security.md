---
title: Skriveri deployment safeguards
description: Check access, private data and dependency boundaries before deploying a site.
type: reference
audience: developer
since: "0.19.0"
---

# Skriveri deployment safeguards

Review the deployed host with its actual configuration. The starter’s local example enables debugging. Set `APP_ENV=production`, disable debugging and generate a separate application key before serving a public site. For a suspected defect, use the [private reporting process](../SECURITY.md).

| Boundary | Expected behavior and operator check |
| --- | --- |
| Panel | Core denies access outside local mode when the host supplies no authorization callback. The starter supplies one and allows every signed-in user. Restrict it before provisioning unrelated accounts. Check anonymous and denied users separately. |
| [Agent access](agents.md) | HTTP MCP is off even with a token configured. Enabling it requires a bearer token of at least 32 bytes. Set `SKRIVERI_MCP_READONLY=true` to omit built-in write tools on both transports. A reader can still see private data including form submissions when authorized. Restrict process access, token distribution and extension permissions. |
| [Forms](forms.md) | Visitor uploads default to the local disk. Keep it private and outside the web root. A field configured to store files as assets can change their visibility. Review recipients and webhook destinations before enabling delivery. Use synthetic submissions and verify failed deliveries omit field values from diagnostics. |
| Rate limits | The MCP route and form submissions count guests by the client IP address that Laravel Go reports, which comes from `X-Forwarded-For` only through trusted proxies. Behind a load balancer or reverse proxy, list its addresses in `m.Proxies` in `bootstrap/app.go`; without that, every guest shares one bucket, so one client can exhaust the limit for all. The counts are kept in the application's cache, so use a shared store such as `database` or `redis` in production. |
| [Rendering](static-caching.md) | Raw Markdown HTML and shared static HTML caching start off. When opting into caching, test previews with a separate signed-out browser. Preview responses must remain uncached by the host and any CDN. |

## Review dependencies

Run these checks from a clean checkout on Go 1.27.5 or a later patched 1.27 release with Node 22 and registry access. Repeat for the actual deployed application when its dependency graph differs.

```sh
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
export GOWORK=off
go mod download && go mod verify && govulncheck ./...
(cd starter && go mod download && go mod verify && govulncheck ./...)
(cd example && go mod download && go mod verify && govulncheck ./...)
(cd resources && npm audit --omit=dev --ignore-scripts)
```

The [dependency workflow](../.github/workflows/security.yml) checks the core, starter and example separately and reviews the control panel runtime lockfile. Module verification checks local downloads against recorded hashes. Advisory checks depend on database coverage, build tags and the versions selected on the runner. They do not cover every platform or development tool. Review the complete panel toolchain separately with `npm audit` in `resources`.

Review changes to Laravel Go routing and session behavior, MCP SDK transports, Markdown and YAML parsing and the panel’s React, Inertia and ProseMirror packages. Rebuild the panel after a frontend dependency change. Reproduce failures privately, distinguish registry failures from advisory matches and retest the affected paths before upgrading.
