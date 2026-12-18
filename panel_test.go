package skriveri_test

import (
	"cmp"
	"errors"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
)

// user stands for an application's user model.
type user struct {
	ID      int64
	Name    string
	IsAdmin bool
}

// AuthIdentifier, AuthPassword, and AuthRememberToken make user an
// auth.Authenticatable, as the framework requires of a user type.
func (u user) AuthIdentifier() string    { return strconv.FormatInt(u.ID, 10) }
func (u user) AuthPassword() string      { return "" }
func (u user) AuthRememberToken() string { return "" }

// admins allows users whose IsAdmin is set.
func admins(cfg *skriveri.Config) {
	cfg.Authorize = func(r *web.Request) (bool, error) {
		return r.User[user]().IsAdmin, nil
	}
}

// withLoginPage gives the application a page named login.
var withLoginPage = laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
	options.Routes.Web = func(route *routing.Router, _ *config.Config) {
		route.Get("/login", func(*web.Request) *web.Response { return web.Text("login page") }).Name("login")
	}
})

// withInertia gives the application Inertia pages of its own, with an
// error page.
var withInertia = laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
	options.Middleware = func(m *laravel.Middleware, _ *config.Config) {
		m.Web.Append(inertia.Middleware{ErrorPage: "Error"})
	}
})

func TestByDefaultThePanelIsClosedOutsideLocal(t *testing.T) {
	t.Parallel()

	for _, env := range []string{"testing", "staging", "production", ""} {
		t.Run(cmp.Or(env, "unset"), func(t *testing.T) {
			t.Parallel()
			client := newApp(t, laraveltest.Env(map[string]string{"APP_ENV": env, "APP_DEBUG": "false", "APP_URL": "http://example.com"}))

			client.Get("/cp").AssertForbidden().AssertDontSee("Authorize")
			client.ActingAs(&user{ID: 1, IsAdmin: true}).Get("/cp").AssertForbidden()
		})
	}
}

func TestInDebugModeTheClosedPanelSaysHowToOpenIt(t *testing.T) {
	t.Parallel()
	client := newApp(t)

	client.Get("/cp").AssertForbidden().AssertSee("Set Authorize in skriveri.New")
}

func TestByDefaultThePanelIsOpenInLocal(t *testing.T) {
	t.Parallel()
	client := newApp(t, local)

	client.Get("/cp").AssertOK().AssertInertia("Dashboard").AssertPropMissing("user")
	client.ActingAs(&user{ID: 7}).Get("/cp").AssertOK().AssertProp("user.id", "7")
}

func TestAuthorizeLetsAnAllowedUserIn(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins)

	client.ActingAs(&user{ID: 7, Name: "Ada", IsAdmin: true}).Get("/cp").
		AssertOK().
		AssertInertia("Dashboard").
		AssertProp("user.id", "7").
		AssertPropMissing("user.name")
}

func TestAuthorizeForbidsADeniedUser(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins)

	client.ActingAs(&user{ID: 8}).Get("/cp").AssertForbidden()
}

// Authorize replaces the default, so local is no longer open to guests or
// to users it denies.
func TestAuthorizeDecidesInLocalToo(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins, local)

	client.Get("/cp").AssertUnauthorized()
	client.ActingAs(&user{ID: 8}).Get("/cp").AssertForbidden()
	client.ActingAs(&user{ID: 7, IsAdmin: true}).Get("/cp").AssertOK()
}

func TestAnErrorFromAuthorizeIsAServerError(t *testing.T) {
	t.Parallel()
	failed := errors.New("the roles service is down")
	client := newAppWith(t, func(cfg *skriveri.Config) {
		cfg.Authorize = func(*web.Request) (bool, error) { return false, failed }
	})

	client.ActingAs(&user{ID: 7}).Get("/cp").AssertInternalServerError().AssertReported(failed)
	client.ActingAs(&user{ID: 7}).WithHeader("X-Inertia", "true").Get("/cp").AssertInternalServerError()
}

func TestAuthorizeMayDenyWithAPolicyDenial(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, func(cfg *skriveri.Config) {
		cfg.Authorize = func(*web.Request) (bool, error) { return false, auth.Deny("Editors only.") }
	})

	client.ActingAs(&user{ID: 7}).Get("/cp").AssertForbidden().AssertSee("Editors only.")
}

func TestAGuestIsSentToTheLoginPage(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	client := newAppWith(t, func(cfg *skriveri.Config) {
		cfg.Authorize = func(*web.Request) (bool, error) {
			calls.Add(1)
			return true, nil
		}
	}, withLoginPage)

	client.WithoutRedirects().Get("/cp").AssertRedirect("/login").AssertSessionPresent("url.intended")
	client.GetJSON("/cp").AssertUnauthorized()
	if n := calls.Load(); n != 0 {
		t.Fatalf("Authorize ran %d times for a guest, want 0", n)
	}
}

// Without a page named login, a guest gets the 401 that auth.Authenticate
// gives them.
func TestAGuestIsUnauthorizedWithoutALoginPage(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins)

	client.Get("/cp").AssertUnauthorized()
}

// With auth.Session in the web group, as new applications have it, a guest
// who has never signed in is sent to log in.
func TestAGuestIsSentToLogInBehindTheSessionGuard(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins, withLoginPage, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Middleware = func(m *laravel.Middleware, _ *config.Config) {
			m.Web.Append(auth.Session[user]{})
		}
	}))

	client.WithoutRedirects().Get("/cp").AssertRedirect("/login")
}

// A refused Inertia visit becomes a full page visit, so the browser shows
// the login or error page instead of the panel's client trying to render
// it as one of its own pages.
func TestADeniedInertiaVisitReloadsThePage(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins, withLoginPage, withInertia)
	visit := client.WithHeader("X-Inertia", "true").WithoutRedirects()

	visit.ActingAs(&user{ID: 8}).Get("/cp").
		AssertConflict().
		AssertHeaderContains("X-Inertia-Location", "/cp")
	visit.Get("/cp?tab=recent").
		AssertConflict().
		AssertHeaderContains("X-Inertia-Location", "/cp?tab=recent")

	client.ActingAs(&user{ID: 8}).Get("/cp").AssertStatus(http.StatusForbidden)
	client.WithoutRedirects().Get("/cp").AssertRedirect("/login")
}

func TestTheClosedPanelReloadsAnInertiaVisit(t *testing.T) {
	t.Parallel()
	client := newApp(t)

	client.WithHeader("X-Inertia", "true").Get("/cp").AssertConflict().AssertHeaderPresent("X-Inertia-Location")
}

func TestAnAllowedInertiaVisitInsideTheApplicationsInertia(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins, withInertia)

	client.ActingAs(&user{ID: 7, IsAdmin: true}).WithHeader("X-Inertia", "true").Get("/cp").
		AssertOK().
		AssertInertia("Dashboard").
		AssertProp("user.id", "7")
}

func TestTheAssetsArePublicWhenAuthorizeIsSet(t *testing.T) {
	t.Parallel()
	client := newAppWith(t, admins)

	client.Get("/vendor/skriveri/app.js").AssertOK()
	client.Get("/vendor/skriveri/style.css").AssertOK()
}
