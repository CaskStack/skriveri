package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestTheControlPanelSendsGuestsToSignIn(t *testing.T) {
	// Even locally: the control panel needs a signed-in user everywhere.
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))

	client.Get("/cp").
		AssertRedirect("/login").
		AssertOK().
		AssertViewIs("auth.login").
		AssertTitle("Sign in · Skriveri Starter").
		AssertSee(`name="_token"`)
}

func TestSigningInReturnsToTheControlPanel(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) { u.Email = "editor@example.com" })

	client.Get("/cp").AssertRedirect("/login")
	client.Post("/login", url.Values{"email": {"Editor@Example.com"}, "password": {"password"}}).
		AssertRedirect("/cp").
		AssertAuthenticatedAs(&user)

	client.Get("/cp").AssertOK().AssertSee(`id="skriveri"`)
	client.Get("/cp/collections/blog").AssertOK()
}

func TestSigningInWithoutAnIntendedPageOpensTheControlPanel(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(u *models.User) { u.Email = "editor@example.com" })

	client.WithoutRedirects().
		Post("/login", url.Values{"email": {"editor@example.com"}, "password": {"password"}}).
		AssertRedirect("/cp")
}

func TestBadCredentialsAreRejected(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(u *models.User) { u.Email = "editor@example.com" })

	client.From("/login").
		Post("/login", url.Values{"email": {"editor@example.com"}, "password": {"wrong-password"}}).
		AssertRedirectBackWithErrors("email").
		AssertGuest().
		AssertSee("These credentials do not match our records.")

	client.Get("/cp").AssertRedirect("/login")
}

func TestSignInAttemptsAreThrottled(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(u *models.User) { u.Email = "editor@example.com" })
	wrong := url.Values{"email": {"editor@example.com"}, "password": {"wrong-password"}}

	for range 5 {
		client.From("/login").Post("/login", wrong).AssertInvalidMessage("email", "These credentials do not match our records.")
	}
	client.From("/login").
		Post("/login", url.Values{"email": {"editor@example.com"}, "password": {"password"}}).
		AssertInvalidMessage("email", "Too many sign-in attempts. Please try again in a minute.").
		AssertGuest()
}

func TestSignedInUsersSkipTheSignInPage(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Get("/login").AssertRedirect("/")
}

func TestSigningOut(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User, func(u *models.User) { u.Email = "editor@example.com" })

	client.Post("/login", url.Values{"email": {"editor@example.com"}, "password": {"password"}}).AssertAuthenticatedAs(&user)
	client.Get("/").AssertSee("Sign out")

	client.Post("/logout", nil).AssertRedirect("/").AssertGuest()
	client.Get("/cp").AssertRedirect("/login")
}

func TestTheControlPanelNeedsASignedInUserInProduction(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV":   "production",
		"APP_DEBUG": "false",
		"APP_URL":   "http://example.com", // production answers only its own host
	}))
	user := client.Create(factories.User)

	client.Get("/cp").AssertRedirect("/login")
	client.ActingAs(&user).Get("/cp").AssertOK()
}
