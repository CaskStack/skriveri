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
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
	"github.com/caskstack/skriveri/storage/database/migrations"
)

// Version is the release of Skriveri an application has installed.
const Version = "0.1.0"

// The content drivers [Config.Driver] chooses between.
const (
	// DriverFlatFile keeps entries as Markdown files under
	// [Config.ContentPath], beside the collections and blueprints.
	DriverFlatFile = "flatfile"
	// DriverDatabase keeps entries in the application's database, in the
	// skriveri_entries table that the migrate command creates, and
	// collections and blueprints in files under [Config.ContentPath].
	DriverDatabase = "database"
)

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
	// User describes the control panel's current user: who they are, for
	// the panel to show, and the roles they hold, which decide what they
	// may do. It runs for every panel request that Authorize lets through
	// (in the local environment without Authorize, for guests too), and an
	// error fails the request. Users are the application's: Skriveri never
	// stores them. A user with Super set may do everything.
	//
	// When User is nil, everyone Authorize lets in may do everything, and
	// the panel shows the signed-in user's ID. For example:
	//
	//	cfg.User = func(r *web.Request) (skriveri.User, error) {
	//		u := r.User[models.User]()
	//		return skriveri.User{ID: fmt.Sprint(u.ID), Name: u.Name, Email: u.Email,
	//			Roles: []string{u.Role}, Super: u.IsAdmin}, nil
	//	}
	User func(r *web.Request) (User, error)
	// Roles is where the roles come from. It is nil unless set, which
	// means the roles.yaml file in ContentPath, reread whenever it
	// changes; see [RoleSource] and [StaticRoles].
	Roles RoleSource

	// Driver chooses where entries are stored: [DriverFlatFile] (Markdown
	// files under ContentPath) or [DriverDatabase] (the application's
	// database). Collections and blueprints are YAML files under
	// ContentPath with either. SKRIVERI_DRIVER sets it, and it is flatfile
	// unless set. Move content between drivers with the skriveri:import and
	// skriveri:export commands.
	Driver string
	// DatabaseConnection names the database connection (one of
	// config.Database.Connections) the database driver stores entries in,
	// instead of the application's default database. SKRIVERI_DB_CONNECTION
	// sets it; it is used only when Driver is database.
	DatabaseConnection string
	// ContentPath is the directory that holds the collections and
	// blueprints, and with the flat-file driver the entries too.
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
	// Store, when set, is the content store Skriveri uses instead of the
	// one Driver chooses. The caller owns it: Skriveri never closes a store
	// it was given.
	Store storage.Store
	// FieldTypes are field types to register alongside the built-in ones.
	// A type with the name of a built-in type replaces it.
	FieldTypes []content.FieldType
	// RevisionsPath is the directory where the flat-file driver keeps
	// revisions, the history of the entries and global sets whose YAML
	// says revisions: true. It is outside the content directory on
	// purpose: revisions are history, which Git already keeps for content
	// files. SKRIVERI_REVISIONS_PATH sets it, and it is
	// storage/skriveri/revisions unless set; a relative path is resolved
	// against the application's base path. The database driver keeps
	// revisions in its skriveri_revisions table instead.
	RevisionsPath string
	// Revisions, when set, is the revision repository Skriveri uses
	// instead of the one the driver chooses.
	Revisions storage.RevisionRepository
	// UnsafeMarkdownHTML lets raw HTML in Markdown fields through to the
	// public site's pages. It is off unless SKRIVERI_MARKDOWN_UNSAFE_HTML
	// turns it on, so content written by agents or untrusted editors cannot
	// inject script; turn it on only when everyone who writes content is
	// trusted.
	UnsafeMarkdownHTML bool

	// AssetsDisk names the storage disk (one of config.Filesystems.Disks)
	// that holds uploaded assets, such as images and PDFs.
	// SKRIVERI_ASSETS_DISK sets it, and it is "public" unless set: the
	// framework's public disk, a directory (storage/app/public) whose files
	// it serves at /storage. The disk must give public URLs, as a local
	// disk with Public set and S3 disks do; skriveri:doctor reports one
	// that doesn't.
	AssetsDisk string
	// AssetsPath is the directory on AssetsDisk that is the assets root.
	// Asset paths, such as the "images/cover.jpg" an assets field stores,
	// are relative to it. SKRIVERI_ASSETS_PATH sets it, and it is "assets"
	// unless set; "" is the disk's root.
	AssetsPath string
	// AssetExtensions lists the extensions, lowercase and without the dot,
	// of the files that may be uploaded. It is
	// content.DefaultAssetExtensions unless set, which leaves out svg,
	// html, js, and other active content on purpose: uploads are served
	// from the site's own origin, where a script in such a file would run
	// with the site's cookies. Images, PDFs, audio, and video must also
	// look like what their extension says.
	AssetExtensions []string
	// AssetMaxSize is the most bytes one uploaded file may have.
	// SKRIVERI_ASSET_MAX_SIZE sets it, and it is 16 MiB unless set. The
	// upload route's request limit follows from it.
	AssetMaxSize int64

	// MCP turns on the MCP server's HTTP route, through which AI agents
	// operate content (see docs/agents.md). SKRIVERI_MCP_ENABLED sets it,
	// and it is off unless set. The skriveri:mcp command serves the same
	// server over standard input and output whatever this says.
	MCP bool
	// MCPPath is the path the MCP server answers at over HTTP.
	// SKRIVERI_MCP_PATH sets it, and it is /skriveri/mcp unless set.
	MCPPath string
	// MCPToken is the secret every HTTP request to the MCP server must
	// send as "Authorization: Bearer <token>". SKRIVERI_MCP_TOKEN sets it;
	// it is required, at least 32 characters, when MCP is on.
	MCPToken string
	// MCPReadOnly leaves out the MCP tools that change content, over HTTP
	// and standard input and output alike. SKRIVERI_MCP_READONLY sets it,
	// and it is off unless set.
	MCPReadOnly bool
	// MCPRateLimit is how many requests a client may make to the MCP
	// server's HTTP route per minute; 0 means no limit.
	// SKRIVERI_MCP_RATE_LIMIT sets it, and it is 300 unless set.
	MCPRateLimit int
	// MCPRole is the handle of the role, from roles.yaml, that every MCP
	// request acts with, over HTTP and standard input and output alike, so
	// agents may do only what it allows. SKRIVERI_MCP_ROLE sets it; unset,
	// agents may do everything (that MCPReadOnly leaves them). A handle
	// that names no role stops the application from starting.
	MCPRole string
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
	// reporter reports the files the store could not read, or is nil.
	reporter problemReporter

	// basePath is the application's base path, which relative paths given
	// to the console commands are resolved against.
	basePath string

	// assetMu serialises the asset changes that choose a free name or
	// check a folder, so two uploads in one process never pick one name.
	assetMu sync.Mutex

	// site is the public site's state; see site.go.
	site *siteState

	// roles is where the roles come from; see roles.go.
	roles RoleSource
	// sites reads sites.yaml; see sites.go.
	sites *sitesFile
	// loggedRoles holds the unknown role handles already logged.
	loggedRoles sync.Map
	// warn, when set, receives the warnings that are otherwise logged;
	// tests set it.
	warn func(msg string)

	// revs is the revision repository; see revisions.go.
	revs revisionState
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
		ControlPanel:       env.Bool("SKRIVERI_CP_ENABLED", true),
		ControlPanelPath:   env.String("SKRIVERI_CP_PATH", "/cp"),
		Driver:             env.String("SKRIVERI_DRIVER", DriverFlatFile),
		DatabaseConnection: env.String("SKRIVERI_DB_CONNECTION", ""),
		ContentPath:        env.String("SKRIVERI_CONTENT_PATH", "content"),
		Watch:              env.Bool("SKRIVERI_WATCH", true),
		RevisionsPath:      env.String("SKRIVERI_REVISIONS_PATH", DefaultRevisionsPath),

		UnsafeMarkdownHTML: env.Bool("SKRIVERI_MARKDOWN_UNSAFE_HTML", false),

		AssetsDisk:      env.String("SKRIVERI_ASSETS_DISK", "public"),
		AssetsPath:      env.String("SKRIVERI_ASSETS_PATH", "assets"),
		AssetExtensions: slices.Clone(content.DefaultAssetExtensions),
		AssetMaxSize:    int64(env.Int("SKRIVERI_ASSET_MAX_SIZE", defaultAssetMaxSize)),

		MCP:          env.Bool("SKRIVERI_MCP_ENABLED", false),
		MCPPath:      env.String("SKRIVERI_MCP_PATH", "/skriveri/mcp"),
		MCPToken:     env.String("SKRIVERI_MCP_TOKEN", ""),
		MCPReadOnly:  env.Bool("SKRIVERI_MCP_READONLY", false),
		MCPRateLimit: env.Int("SKRIVERI_MCP_RATE_LIMIT", 300),
		MCPRole:      env.String("SKRIVERI_MCP_ROLE", ""),
	}
	for _, change := range c.configure {
		change(&cfg)
	}
	cfg.ControlPanelPath = "/" + strings.Trim(cfg.ControlPanelPath, "/")
	if cfg.ControlPanel && cfg.ControlPanelPath == "/" {
		return fmt.Errorf("skriveri: the control panel can't answer at /: set SKRIVERI_CP_PATH to a path such as /cp")
	}
	if err := checkDriver(&cfg, app.Config()); err != nil {
		return err
	}
	if err := resolveContentPath(&cfg, app.Config().App.BasePath); err != nil {
		return err
	}
	resolveRevisionsPath(&cfg, app.Config().App.BasePath)
	if err := checkAssets(&cfg); err != nil {
		return err
	}
	types, err := fieldTypes(cfg.FieldTypes)
	if err != nil {
		return err
	}
	cfg.MCPRole = strings.TrimSpace(cfg.MCPRole)
	c.cfg = cfg
	c.types = types
	c.basePath = app.Config().App.BasePath
	c.roles = roleSource(cfg, c.basePath)
	c.sites = sitesSource(cfg, c.basePath)
	c.revs.reset()
	if err := c.checkMCPRole(); err != nil {
		return err
	}

	app.Services(c)
	app.Commands(c.commands()...)
	// The entries table's migration is registered whichever driver is in
	// use. migrate runs it only when the application has a database, an
	// application without one never runs migrate, and having the table
	// ready lets an application switch to the database driver, and
	// skriveri:import fill it, with no change to its code.
	app.Migrations(migrations.All...)
	if err := c.registerMCP(app, cfg); err != nil {
		return err
	}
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
	c.registerSite(app)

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

// checkDriver checks the driver settings: a known driver, and in database
// mode a database connection the application defines.
func checkDriver(cfg *Config, appCfg *config.Config) error {
	cfg.Driver = strings.ToLower(strings.TrimSpace(cfg.Driver))
	if cfg.Driver == "" {
		cfg.Driver = DriverFlatFile
	}
	if cfg.Driver != DriverFlatFile && cfg.Driver != DriverDatabase {
		return fmt.Errorf("skriveri: SKRIVERI_DRIVER is %q, which is not a content driver: use %s (the default, entries as Markdown files) or %s (entries in the application's database)", cfg.Driver, DriverFlatFile, DriverDatabase)
	}
	cfg.DatabaseConnection = strings.TrimSpace(cfg.DatabaseConnection)
	if cfg.Driver != DriverDatabase || cfg.DatabaseConnection == "" || cfg.Store != nil {
		return nil
	}
	if _, ok := appCfg.Database.Connections[cfg.DatabaseConnection]; !ok {
		names := slices.Sorted(maps.Keys(appCfg.Database.Connections))
		if len(names) == 0 {
			return fmt.Errorf("skriveri: SKRIVERI_DB_CONNECTION is %q, but the application defines no named database connections: add it to config.Database.Connections, or unset SKRIVERI_DB_CONNECTION to use the default database", cfg.DatabaseConnection)
		}
		return fmt.Errorf("skriveri: SKRIVERI_DB_CONNECTION is %q, which is not one of the application's database connections (%s): use one of them, or unset it to use the default database", cfg.DatabaseConnection, strings.Join(names, ", "))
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
