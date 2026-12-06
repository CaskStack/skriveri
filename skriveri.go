// Package skriveri is a content management system for Laravel Go
// applications. Install it by listing it in bootstrap/app.go:
//
//	Packages: []laravel.Package{skriveri.New()},
package skriveri

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/web"
)

// Version is the release of Skriveri an application has installed.
const Version = "0.0.1-dev"

// namespace names Skriveri's views (skriveri::cp) and assets
// (/vendor/skriveri/).
const namespace = "skriveri"

//go:embed views
var views embed.FS

//go:embed all:dist
var dist embed.FS

// Config is Skriveri's settings.
type Config struct {
	// ControlPanel turns the control panel's routes on.
	// SKRIVERI_CP_ENABLED sets it, and it is on unless set.
	ControlPanel bool
	// ControlPanelPath is the path the control panel answers at.
	// SKRIVERI_CP_PATH sets it, and it is /cp unless set.
	ControlPanelPath string
	// Authorize decides whether the request's signed-in user may use the
	// control panel. When it is set, guests are sent to sign in first, as
	// auth.Authenticate sends them (to the route named login, or a 401
	// without one), so the application needs auth.Session in its web
	// middleware. A false result answers 403 Forbidden, and an error fails
	// the request as web.Fail does: a server error unless the error
	// carries a status, like an auth.Deny.
	//
	// When Authorize is nil, the panel is open to every visitor in the
	// local environment (APP_ENV=local) and closed to everyone in any
	// other, so a deploy that forgets to set it is closed, not open. Set it
	// in code:
	//
	//	skriveri.New(func(cfg *skriveri.Config) {
	//		cfg.Authorize = func(r *web.Request) (bool, error) {
	//			return r.User[models.User]().IsAdmin, nil
	//		}
	//	})
	Authorize func(r *web.Request) (bool, error)
}

// CMS is the Skriveri package and its service. Install it with
// laravel.Options.Packages, and reach it from a request, job, or command
// with [From].
type CMS struct {
	configure []func(cfg *Config)
	cfg       Config
}

// New returns the package. Each configure function changes the settings
// that Skriveri read from the environment.
func New(configure ...func(cfg *Config)) *CMS {
	return &CMS{configure: configure}
}

// From returns the CMS that ctx's application installed. It panics if the
// application didn't list Skriveri in its packages.
func From(ctx context.Context) *CMS {
	return laravel.ServicesOf[*CMS](ctx)
}

// Config returns the settings Skriveri runs with.
func (c *CMS) Config() Config {
	return c.cfg
}

// Register installs Skriveri in an application.
func (c *CMS) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		ControlPanel:     env.Bool("SKRIVERI_CP_ENABLED", true),
		ControlPanelPath: env.String("SKRIVERI_CP_PATH", "/cp"),
	}
	for _, change := range c.configure {
		change(&cfg)
	}
	cfg.ControlPanelPath = "/" + strings.Trim(cfg.ControlPanelPath, "/")
	if cfg.ControlPanel && cfg.ControlPanelPath == "/" {
		return fmt.Errorf("skriveri: the control panel can't answer at /: set SKRIVERI_CP_PATH to a path such as /cp")
	}
	c.cfg = cfg

	app.Services(c)

	viewFiles, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}
	app.Views(namespace, viewFiles)

	assetFiles, err := fs.Sub(dist, "dist")
	if err != nil {
		return err
	}
	app.Assets(namespace, assetFiles)

	if cfg.ControlPanel {
		app.Web(c.controlPanelRoutes)
	}

	return nil
}
