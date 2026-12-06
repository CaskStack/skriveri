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

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{skriveri.New()},
	}, with...)
}

func TestTheControlPanelRendersTheDashboard(t *testing.T) {
	t.Parallel()
	client := newApp(t)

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
	client := newApp(t)

	client.WithHeader("X-Inertia", "true").Get("/cp").
		AssertOK().
		AssertHeader("X-Inertia", "true").
		AssertInertia("Dashboard")
}

func TestTheControlPanelsAssetsAreServed(t *testing.T) {
	t.Parallel()
	client := newApp(t)

	client.Get("/vendor/skriveri/app.js").AssertOK()
	client.Get("/vendor/skriveri/style.css").AssertOK()
}

func TestTheControlPanelsPathCanChange(t *testing.T) {
	t.Parallel()
	client := newApp(t, laraveltest.Env(map[string]string{"SKRIVERI_CP_PATH": "admin/"}))

	client.Get("/admin").AssertOK().AssertProp("skriveri.path", "/admin")
	client.Get("/cp").AssertNotFound()
}

func TestTheControlPanelCanBeTurnedOff(t *testing.T) {
	t.Parallel()
	client := newApp(t, laraveltest.Env(map[string]string{"SKRIVERI_CP_ENABLED": "false"}))

	client.Get("/cp").AssertNotFound()
}

// An application that renders its own Inertia pages has inertia.Middleware
// in its web group, so the control panel's middleware runs inside it.
func TestThePanelWorksInsideAnApplicationsOwnInertia(t *testing.T) {
	t.Parallel()
	client := newApp(t, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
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
