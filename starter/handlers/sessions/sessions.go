// Package sessions signs users in to the control panel and out again.
package sessions

import (
	"errors"
	"strings"

	"github.com/caskstack/skriveri"
	"go.laravel.com/auth"
	"go.laravel.com/head"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// attempts is how many failed sign-ins an email address may have from one
// IP address in a minute.
const attempts = 5

// Login is the sign-in form.
type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

// Rules validates the sign-in form.
func (f *Login) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

// Create shows the sign-in page.
func Create(r *web.Request) *web.Response {
	head.Merge(r, head.Head{Title: "Sign in", Robots: "noindex, nofollow"})

	return web.View("auth.login", nil)
}

// Store signs a user in, then sends them to the page they asked for, or
// else the control panel. Failed attempts are throttled per email address
// and IP address.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}

	limit := rate.PerMinute(attempts)
	key := "login:" + strings.ToLower(form.Email) + "|" + r.IP()
	if _, err := rate.Check(r, key, limit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("email", "Too many sign-in attempts. Please try again in a minute."))
		}

		return web.Fail(err)
	}

	if err := auth.Attempt(r, form.Email, form.Password, form.Remember); err != nil {
		_ = rate.Hit(r, key, limit)

		return web.Fail(err)
	}
	_ = rate.Clear(r, key)

	return auth.RedirectIntended(skriveri.From(r).Config().ControlPanelPath)
}

// Destroy signs the user out and returns them to the home page.
func Destroy(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/")
}
