# Skriveri

A content management system for [Laravel Go](https://laravel.com/go) applications: flat-file or database content, blueprints, and a control panel, installed as one package.

> **Status: early skeleton.** The package installs and serves an empty control panel. Collections, blueprints, and entries are not built yet. See [docs/architecture.md](docs/architecture.md) for the plan.

Skriveri is not affiliated with or endorsed by Laravel.

## Install

Skriveri needs Go 1.27 or later and a Laravel Go application.

```bash
go get github.com/caskstack/skriveri
```

List the package in `bootstrap/app.go`:

```go
import "github.com/caskstack/skriveri"

func Options() laravel.Options {
    return laravel.Options{
        Packages: []laravel.Package{skriveri.New()},
        // ...
    }
}
```

Start your application with `APP_ENV=local` and visit `/cp`.

## Who can use the control panel

Out of the box, the control panel is open to everyone in the `local` environment and closed to everyone in every other environment, so a deploy that forgets to configure access answers `403 Forbidden` rather than opening the panel.

To decide who may use it, set `Authorize`. Skriveri then sends guests to sign in first, through your application's route named `login` (as `auth.Authenticate` does; without that route they get a `401`), and lets a signed-in user in only when `Authorize` returns true. Anyone else gets a `403`. It needs the `auth.Session` middleware in your `web` group, which new applications have:

```go
import (
    "github.com/caskstack/skriveri"
    "go.laravel.com/web"

    "app/models"
)

skriveri.New(func(cfg *skriveri.Config) {
    cfg.Authorize = func(r *web.Request) (bool, error) {
        return r.User[models.User]().IsAdmin, nil
    }
})
```

`Authorize` replaces the default in every environment, `local` included. An error it returns fails the request as a server error. The panel's assets under `/vendor/skriveri/` are public static files and are served to anyone.

## Settings

| Variable | Default | What it does |
| --- | --- | --- |
| `SKRIVERI_CP_ENABLED` | `true` | Turns the control panel's routes on or off. |
| `SKRIVERI_CP_PATH` | `/cp` | The path the control panel answers at. |

To set a value in code, pass a function to `skriveri.New`:

```go
skriveri.New(func(cfg *skriveri.Config) {
    cfg.ControlPanelPath = "/admin"
})
```

## Developing

```bash
go test ./...
```

The control panel is a React and Inertia application in `resources/js`. Its build output in `dist/` is committed and embedded in the Go package, so applications that install Skriveri don't need Node. After changing the frontend, rebuild and commit `dist/`:

```bash
npm install
```

```bash
npm run build
```

## License

MIT. See [LICENSE](LICENSE).
