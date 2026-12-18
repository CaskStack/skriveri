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
const Version = "1.0.0-rc.4"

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
	// Redirects enables validation of the redirects global and permits
	// [CMS.RedirectMiddleware] on selected public routes. Off by default,
	// set by SKRIVERI_REDIRECTS_ENABLED.
	Redirects bool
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
	// User describes the control panel's current user, for the panel to
	// show and for revisions to record as the author of their changes. It
	// runs for every panel request that Authorize lets through (in the
	// local environment without Authorize, for guests too), and an error
	// fails the request. Users are the application's: Skriveri never
	// stores them.
	//
	// When User is nil, the panel shows the signed-in user's ID. For
	// example:
	//
	//	cfg.User = func(r *web.Request) (skriveri.User, error) {
	//		u := r.User[models.User]()
	//		return skriveri.User{ID: fmt.Sprint(u.ID), Name: u.Name, Email: u.Email}, nil
	//	}
	User func(r *web.Request) (User, error)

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
	// GitEnabled records local Git commits for writes to the built-in
	// flat-file store. SKRIVERI_GIT_ENABLED sets it, off by default.
	GitEnabled bool
	// StaticCacheTTL opts the HTML routes registered by CMS.Routes into
	// in-process caching for anonymous visitors. Set it only when pages
	// are public and identical for every guest. SKRIVERI_STATIC_CACHE_SECONDS
	// sets the lifetime in seconds, zero by default.
	StaticCacheTTL time.Duration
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

	// FormsEnabled turns on the public site's route that takes form
	// submissions (see FormsPath). SKRIVERI_FORMS_ENABLED sets it, and it
	// is on unless set.
	FormsEnabled bool
	// FormsPath is the path the submit route is below: a form takes its
	// submissions at FormsPath/{form}. SKRIVERI_FORMS_PATH sets it, and it
	// is /skriveri/forms unless set.
	FormsPath string
	// FormsRateLimit is how many submissions a client may post per minute,
	// to all forms together; 0 means no limit. SKRIVERI_FORMS_RATE_LIMIT
	// sets it, and it is 10 unless set.
	FormsRateLimit int
	// SubmissionsPath is the directory where the flat-file driver keeps
	// form submissions, which are runtime data and so outside the content
	// directory. SKRIVERI_SUBMISSIONS_PATH sets it, and it is
	// storage/skriveri/submissions unless set; a relative path is resolved
	// against the application's base path. The database driver keeps
	// submissions in its skriveri_submissions table instead.
	SubmissionsPath string
	// Submissions, when set, is the submission repository Skriveri uses
	// instead of the one the driver chooses.
	Submissions storage.SubmissionRepository
	// FormsSpamDays is how many days submissions marked as spam are kept
	// before PruneSubmissions deletes them; 0 keeps them.
	// SKRIVERI_FORMS_SPAM_DAYS sets it, and it is 30 unless set.
	FormsSpamDays int
	// FormsUploadsDisk names the storage disk (one of
	// config.Filesystems.Disks) that holds the files visitors upload to
	// forms until a form's connections have used them. It must be private.
	// SKRIVERI_FORMS_UPLOADS_DISK sets it, and it is "local" unless set.
	FormsUploadsDisk string
	// FormsUploadsPath is the directory on FormsUploadsDisk where those
	// files are kept. SKRIVERI_FORMS_UPLOADS_PATH sets it, and it is
	// skriveri/form-uploads unless set.
	FormsUploadsPath string
	// FormsUploadMaxSize is the most bytes one file uploaded to a form may
	// have, whatever the form's own limit says.
	// SKRIVERI_FORMS_UPLOAD_MAX_SIZE sets it, and it is 10 MiB unless set.
	FormsUploadMaxSize int64
	// FormsCSVDelimiter separates the cells of a CSV export: one
	// character, or the word "tab". SKRIVERI_FORMS_CSV_DELIMITER sets it,
	// and it is "," unless set.
	FormsCSVDelimiter string
	// FormsCSVHeaders chooses what the first row of a CSV export holds:
	// "handle" (the fields' handles) or "display" (their labels).
	// SKRIVERI_FORMS_CSV_HEADERS sets it, and it is "handle" unless set.
	FormsCSVHeaders string
	// FormsWebhookSecret signs every request the webhook connector sends:
	// when it is not empty, each carries X-Skriveri-Timestamp (Unix
	// seconds) and X-Skriveri-Signature ("sha256=" and the hex
	// HMAC-SHA256 of the timestamp, a dot, and the body, keyed by it).
	// SKRIVERI_FORMS_WEBHOOK_SECRET sets it, and it is empty unless set,
	// so requests are not signed.
	FormsWebhookSecret string
	// FormEmailViews limits the views a form's email connections may name
	// as html_view or text_view. Empty (the default) allows any view of
	// the application, so whoever edits a form's connections can mail
	// themselves any view: set it where that is a delegated role.
	// SKRIVERI_FORMS_EMAIL_VIEWS sets it, as a comma-separated list.
	FormEmailViews []string
	// FormEmailMailers limits the mailers email connections may name.
	// Empty allows any. SKRIVERI_FORMS_EMAIL_MAILERS sets it.
	FormEmailMailers []string
	// FormEmailSenders limits the addresses email connections may use as
	// from (compared without the name, ignoring case). Empty allows any.
	// SKRIVERI_FORMS_EMAIL_SENDERS sets it.
	FormEmailSenders []string
	// FormEmailFixedRecipients, when true, refuses field:<handle> in an
	// email connection's to, cc, and bcc, so a form never mails an address
	// a visitor typed; reply_to and from may still name a field. False
	// (the default) allows it: a visitor can then have the form's email,
	// with their text in it, sent to any address, limited only by the
	// submit route's rate limit. SKRIVERI_FORMS_EMAIL_FIXED_RECIPIENTS
	// sets it.
	FormEmailFixedRecipients bool
	// FormFieldTypes are form field types to register alongside the
	// built-in ones. A type with the name of a built-in type replaces it.
	FormFieldTypes []content.FormFieldType
	// FormConnectors are the connectors, besides the built-in ones, that
	// forms may send their submissions to. A handle used twice, or by a
	// built-in connector, fails the start.
	FormConnectors []FormConnector
	// FormExporters are the export formats, besides csv and json, that
	// submissions may be exported in.
	FormExporters []FormExporter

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
}

// CMS is the Skriveri package and its service. Install it with
// laravel.Options.Packages, and reach it from a request, job, or command
// with [From].
type CMS struct {
	configure []func(cfg *Config)
	cfg       Config
	types     *content.FieldTypes

	// entryMu serializes live writes and working-copy version checks.
	entryMu sync.Mutex

	// storeMu guards the lazily opened store.
	storeMu sync.Mutex
	// readOnlyStore is set by openReadOnly, for a process that serves only
	// the read-only MCP tools. storeMu guards it.
	readOnlyStore bool
	store         storage.Store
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
	// imageOnce, imageSlots, and imageMu limit the memory used by
	// concurrent image transforms: imageSlots has one token per transform
	// allowed at once, and imageFlights has the variants being made, so a
	// cold variant is made once while other requests wait for it. Reads and
	// cache hits take neither.
	imageOnce    sync.Once
	imageSlots   chan struct{}
	imageMu      sync.Mutex
	imageFlights map[string]*imageFlight

	// structureMu serializes catalog version checks and configuration writes.
	structureMu sync.Mutex

	// navigationMu serialises the create-or-edit decision with menu writes.
	navigationMu sync.Mutex

	// pageTreeMu serialises tree edits with deletion of pages.
	pageTreeMu sync.Mutex

	// formMu serialises a form save's version check with its write, and
	// with a form's deletion.
	formMu sync.Mutex

	// site is the public site's state; see site.go.
	site *siteState

	// warn, when set, receives the warnings that are otherwise logged;
	// tests set it.
	warn func(msg string)

	// revs is the revision repository; see revisions.go.
	revs revisionState

	git    gitState
	static pageCache

	// forms is the forms' state: field types, connectors, exporters, and
	// the submission repository; see forms.go.
	forms formState

	// extensions are the installed extensions; see extension.go.
	extensions []Extension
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
	seconds := env.Int("SKRIVERI_STATIC_CACHE_SECONDS", 0)
	if seconds < 0 || int64(seconds) > (1<<63-1)/int64(time.Second) {
		return fmt.Errorf("skriveri: SKRIVERI_STATIC_CACHE_SECONDS must be a nonnegative number of seconds within the Go duration range")
	}
	cfg := Config{
		Redirects:          env.Bool("SKRIVERI_REDIRECTS_ENABLED", false),
		StaticCacheTTL:     time.Duration(seconds) * time.Second,
		ControlPanel:       env.Bool("SKRIVERI_CP_ENABLED", true),
		ControlPanelPath:   env.String("SKRIVERI_CP_PATH", "/cp"),
		GitEnabled:         env.Bool("SKRIVERI_GIT_ENABLED", false),
		Driver:             env.String("SKRIVERI_DRIVER", DriverFlatFile),
		DatabaseConnection: env.String("SKRIVERI_DB_CONNECTION", ""),
		ContentPath:        env.String("SKRIVERI_CONTENT_PATH", "content"),
		Watch:              env.Bool("SKRIVERI_WATCH", true),
		RevisionsPath:      env.String("SKRIVERI_REVISIONS_PATH", DefaultRevisionsPath),

		FormsEnabled:       env.Bool("SKRIVERI_FORMS_ENABLED", true),
		FormsPath:          env.String("SKRIVERI_FORMS_PATH", DefaultFormsPath),
		FormsRateLimit:     env.Int("SKRIVERI_FORMS_RATE_LIMIT", defaultFormsRateLimit),
		SubmissionsPath:    env.String("SKRIVERI_SUBMISSIONS_PATH", DefaultSubmissionsPath),
		FormsSpamDays:      env.Int("SKRIVERI_FORMS_SPAM_DAYS", defaultFormsSpamDays),
		FormsUploadsDisk:   env.String("SKRIVERI_FORMS_UPLOADS_DISK", "local"),
		FormsUploadsPath:   env.String("SKRIVERI_FORMS_UPLOADS_PATH", DefaultFormsUploadsPath),
		FormsUploadMaxSize: int64(env.Int("SKRIVERI_FORMS_UPLOAD_MAX_SIZE", defaultFormsUploadMaxSize)),
		FormsCSVDelimiter:  env.String("SKRIVERI_FORMS_CSV_DELIMITER", ","),
		FormsCSVHeaders:    env.String("SKRIVERI_FORMS_CSV_HEADERS", "handle"),
		FormsWebhookSecret: env.String("SKRIVERI_FORMS_WEBHOOK_SECRET", ""),
		FormEmailViews:     envList(env.String("SKRIVERI_FORMS_EMAIL_VIEWS", "")),
		FormEmailMailers:   envList(env.String("SKRIVERI_FORMS_EMAIL_MAILERS", "")),
		FormEmailSenders:   envList(env.String("SKRIVERI_FORMS_EMAIL_SENDERS", "")),

		FormEmailFixedRecipients: env.Bool("SKRIVERI_FORMS_EMAIL_FIXED_RECIPIENTS", false),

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
	if err := checkForms(&cfg, app.Config().App.BasePath); err != nil {
		return err
	}
	types, err := fieldTypes(cfg.FieldTypes)
	if err != nil {
		return err
	}
	forms, err := newFormState(&cfg)
	if err != nil {
		return err
	}
	if err := c.checkExtensions(); err != nil {
		return err
	}
	c.resetStore(cfg)
	c.cfg = cfg
	c.types = types
	c.basePath = app.Config().App.BasePath
	c.revs.reset()
	c.git.reset()
	c.ClearStaticCache()
	c.forms.reset(forms)
	c.registerForms(app)
	c.registerPublication(app)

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
	c.registerFormsSite(app)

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
	if cfg.GitEnabled && (cfg.Driver != DriverFlatFile || cfg.Store != nil) {
		return fmt.Errorf("skriveri: SKRIVERI_GIT_ENABLED requires the built-in flatfile driver: unset it when using a database or Config.Store")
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

// envList splits a comma-separated setting into its trimmed, non-empty
// items.
func envList(v string) []string {
	var out []string
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}

	return out
}
