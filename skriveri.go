// Package skriveri is a content management system for Laravel Go
// applications. Install it by listing it in bootstrap/app.go:
//
//	Packages: []laravel.Package{skriveri.New()},
package skriveri

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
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

	// ContentPath is the directory the flat-file store keeps content in.
	// SKRIVERI_CONTENT_PATH sets it, and it is "content" unless set. A
	// relative path is resolved against the application's base path
	// (config.App.BasePath, the directory that holds go.mod while you
	// develop, or APP_BASE_PATH); after Register, [CMS.Config] reports the
	// absolute path.
	ContentPath string
	// Watch keeps the flat-file store's index fresh by watching
	// ContentPath for changes made outside the application, such as a git
	// pull. SKRIVERI_WATCH sets it, and it is on unless set.
	Watch bool
	// Store, when set, is the content store Skriveri uses instead of
	// opening the flat-file store at ContentPath. The caller owns it:
	// Skriveri never closes a store it was given.
	Store storage.Store
	// FieldTypes are field types to register alongside the built-in ones.
	// A type with the name of a built-in type replaces it.
	FieldTypes []content.FieldType
}

// CMS is the Skriveri package and its service. Install it with
// laravel.Options.Packages, and reach it from a request, job, or command
// with [From].
type CMS struct {
	configure []func(cfg *Config)
	cfg       Config
	types     *content.FieldTypes

	// storeMu guards the lazily opened store.
	storeMu sync.Mutex
	store   storage.Store
	// ownsStore is true when Skriveri opened the store and must close it.
	ownsStore bool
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
		ContentPath:      env.String("SKRIVERI_CONTENT_PATH", "content"),
		Watch:            env.Bool("SKRIVERI_WATCH", true),
	}
	for _, change := range c.configure {
		change(&cfg)
	}
	cfg.ControlPanelPath = "/" + strings.Trim(cfg.ControlPanelPath, "/")
	if cfg.ControlPanel && cfg.ControlPanelPath == "/" {
		return fmt.Errorf("skriveri: the control panel can't answer at /: set SKRIVERI_CP_PATH to a path such as /cp")
	}
	if err := resolveContentPath(&cfg, app.Config().App.BasePath); err != nil {
		return err
	}
	types, err := fieldTypes(cfg.FieldTypes)
	if err != nil {
		return err
	}
	c.cfg = cfg
	c.types = types

	app.Services(c)
	app.Commands(c.commands()...)
	// Packages get no shutdown hook of their own, but a tick marked
	// RunOnShutdown runs once when a server, queue worker, or long-running
	// command stops. Its interval is so long that it never runs otherwise.
	app.Ticks(laravel.Tick{
		Name:          closeTick,
		Every:         time.Duration(math.MaxInt64),
		RunOnShutdown: true,
		Run:           func(context.Context) error { return c.Close() },
	})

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

// closeTick names the tick that closes the content store when the process
// hosting the application shuts down.
const closeTick = "skriveri:close-store"

// resolveContentPath checks the settings that choose the content store and
// makes ContentPath absolute.
func resolveContentPath(cfg *Config, base string) error {
	cfg.ContentPath = strings.TrimSpace(cfg.ContentPath)
	if cfg.Store != nil {
		return nil
	}
	if cfg.ContentPath == "" {
		return errors.New("skriveri: the content path is empty: set SKRIVERI_CONTENT_PATH to a directory such as content")
	}
	if !filepath.IsAbs(cfg.ContentPath) {
		cfg.ContentPath = filepath.Join(base, cfg.ContentPath)
	}
	cfg.ContentPath = filepath.Clean(cfg.ContentPath)
	if fi, err := os.Stat(cfg.ContentPath); err == nil && !fi.IsDir() {
		return fmt.Errorf("skriveri: the content path %s is a file, not a directory: set SKRIVERI_CONTENT_PATH to a directory", cfg.ContentPath)
	}

	return nil
}

// fieldTypes returns a new registry holding the built-in field types and
// extra. A new registry on each call keeps Register repeatable.
func fieldTypes(extra []content.FieldType) (*content.FieldTypes, error) {
	types := content.NewFieldTypes()
	for i, t := range extra {
		if t == nil {
			return nil, fmt.Errorf("skriveri: field type %d in Config.FieldTypes is nil", i)
		}
		if !content.ValidHandle(t.Name()) {
			return nil, fmt.Errorf("skriveri: field type %d in Config.FieldTypes has the name %q, which is invalid: %s", i, t.Name(), content.HandleRule)
		}
		types.Register(t)
	}

	return types, nil
}
