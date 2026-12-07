package skriveri_test

import (
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

func newApp(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return newAppWith(t, nil, with...)
}

// newAppWith builds an application whose Skriveri runs with configure.
func newAppWith(t testing.TB, configure func(cfg *skriveri.Config), with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	client, _ := newCMS(t, t.TempDir(), configure, with...)

	return client
}

// newCMS builds an application whose content lives in dir, and returns the
// installed CMS too. Watching is off, so test applications start no file
// watchers; the CMS is closed when the test ends.
func newCMS(t testing.TB, dir string, configure func(cfg *skriveri.Config), with ...laraveltest.Option) (*laraveltest.Client, *skriveri.CMS) {
	t.Helper()

	return newCMSWith(t, dir, configure, nil, with...)
}

// newCMSWith is newCMS that calls prepare with the CMS before the
// application registers it, such as to install extensions.
func newCMSWith(t testing.TB, dir string, configure func(cfg *skriveri.Config), prepare func(*skriveri.CMS) []laravel.Package, with ...laraveltest.Option) (*laraveltest.Client, *skriveri.CMS) {
	t.Helper()

	var cms *skriveri.CMS
	if configure == nil {
		cms = skriveri.New()
	} else {
		cms = skriveri.New(configure)
	}
	pkgs := []laravel.Package{cms}
	if prepare != nil {
		pkgs = append(pkgs, prepare(cms)...)
	}
	t.Cleanup(func() {
		if err := cms.Close(); err != nil {
			t.Errorf("closing the CMS: %v", err)
		}
	})
	with = append([]laraveltest.Option{laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir,
		"SKRIVERI_WATCH":        "false",
	})}, with...)

	return laraveltest.New(t, laravel.Options{
		Packages: pkgs,
	}, with...), cms
}

// local runs the application in the local environment, where the control
// panel is open to everyone unless Authorize is set.
var local = laraveltest.Env(map[string]string{"APP_ENV": "local"})

func TestTheControlPanelRendersTheDashboard(t *testing.T) {
	t.Parallel()
	client := newApp(t, local)

	client.Get("/cp").
		AssertOK().
		AssertInertia("Dashboard").
		AssertProp("skriveri.version", skriveri.Version).
		AssertProp("skriveri.path", "/cp").
		AssertSee(`id="skriveri"`).
		AssertSee("/vendor/skriveri/app.js")
}

func TestAnInertiaVisitReceivesThePageAsJSON(t *testing.T) {
	t.Parallel()
	client := newApp(t, local)

	client.WithHeader("X-Inertia", "true").Get("/cp").
		AssertOK().
		AssertHeader("X-Inertia", "true").
		AssertInertia("Dashboard")
}

// The assets are public static files, so they are served whoever asks,
// even where the panel itself is closed.
func TestTheControlPanelsAssetsAreServed(t *testing.T) {
	t.Parallel()
	client := newApp(t)

	client.Get("/cp").AssertForbidden()

	client.Get("/vendor/skriveri/app.js").AssertOK()
	client.Get("/vendor/skriveri/style.css").AssertOK()
}

func TestTheControlPanelsPathCanChange(t *testing.T) {
	t.Parallel()
	client := newApp(t, local, laraveltest.Env(map[string]string{"SKRIVERI_CP_PATH": "admin/"}))

	client.Get("/admin").AssertOK().AssertProp("skriveri.path", "/admin")
	client.Get("/cp").AssertNotFound()
}

func TestTheControlPanelCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	client := newApp(t, local, laraveltest.Env(map[string]string{"SKRIVERI_CP_ENABLED": "false"}))

	client.Get("/cp").AssertNotFound()
}

// An application that renders its own Inertia pages has inertia.Middleware
// in its web group, so the control panel's middleware runs inside it.
func TestThePanelWorksInsideAnApplicationsOwnInertia(t *testing.T) {
	t.Parallel()
	client := newApp(t, local, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Middleware = func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(inertia.Middleware{})
		}
	}))

	client.Get("/cp").AssertOK().AssertInertia("Dashboard").AssertSee(`id="skriveri"`)
	client.WithHeader("X-Inertia", "true").Get("/cp").AssertOK().AssertInertia("Dashboard")
}

func TestAPanelAtTheRootStopsTheApplication(t *testing.T) {
	t.Parallel()
	_, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Env:    config.NewEnv(nil),
		Packages: []laravel.Package{
			skriveri.New(func(cfg *skriveri.Config) { cfg.ControlPanelPath = "/" }),
		},
	})
	if err == nil || !strings.Contains(err.Error(), "SKRIVERI_CP_PATH") {
		t.Fatalf("got %v, want an error about SKRIVERI_CP_PATH", err)
	}
}
