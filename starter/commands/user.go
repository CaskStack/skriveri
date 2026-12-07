package commands

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/mail"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/models"
)

// minPassword is the shortest password CreateUser accepts. Bcrypt reads at
// most 72 bytes, so that is the longest.
const (
	minPassword = 8
	maxPassword = 72
)

// CreateUser creates a user who may sign in to the control panel, or sets
// the name and password of the user who has the email address already.
type CreateUser struct {
	name     string
	password string
	json     bool
}

// Name is the command's name.
func (*CreateUser) Name() string { return "user:create" }

// Description is the command's summary in `list`.
func (*CreateUser) Description() string {
	return "Create a user for the control panel, or change an existing user's password"
}

// Flags declares the command's options.
func (u *CreateUser) Flags(flags *flag.FlagSet) {
	flags.StringVar(&u.name, "name", "", "The user's `name` (default: the part of the email address before @)")
	flags.StringVar(&u.password, "password", "", "The `password`, at least 8 characters; asked for when not given")
	flags.BoolVar(&u.json, "json", false, `Print {"id", "name", "email", "created"} as JSON; an error is {"error": {"code", "message"}}`)
}

// Arguments describes the command's arguments.
func (*CreateUser) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "EMAIL", Description: "The user's email address; asked for when not given"}}
}

// userJSON is what --json prints.
type userJSON struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Created bool   `json:"created"`
}

// Run creates or updates the user.
func (u *CreateUser) Run(ctx context.Context, c *console.Console) error {
	user, created, err := u.save(ctx, c)
	if err != nil {
		return u.fail(c, err)
	}
	if u.json {
		return writeJSON(c, userJSON{ID: user.ID, Name: user.Name, Email: user.Email, Created: created})
	}
	if created {
		c.Successf("Created %s. Sign in at /login to use the control panel.", user.Email)
	} else {
		c.Successf("Updated %s.", user.Email)
	}

	return nil
}

// save reads the email address and password, then creates the user or
// updates the one with that email address.
func (u *CreateUser) save(ctx context.Context, c *console.Console) (*models.User, bool, error) {
	if len(c.Args) > 1 {
		return nil, false, usageError{"Give one email address."}
	}
	var email string
	if len(c.Args) == 1 {
		email = c.Args[0]
	} else {
		answer, err := c.Ask(ctx, "Email address", console.Required(), console.Validate(checkEmail))
		if err != nil {
			return nil, false, err
		}
		email = answer
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if err := checkEmail(email); err != nil {
		return nil, false, usageError{err.Error()}
	}

	password := u.password
	if password == "" {
		answer, err := c.Secret(ctx, "Password", console.Required(), console.Validate(checkPassword))
		if err != nil {
			return nil, false, err
		}
		password = answer
	}
	if err := checkPassword(password); err != nil {
		return nil, false, usageError{err.Error()}
	}
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return nil, false, err
	}

	user, err := model.Query[models.User]().Where("email", "=", email).First(ctx)
	switch {
	case db.IsNotFound(err):
		user = models.User{Name: u.name, Email: email, Password: hashed}
		if user.Name == "" {
			user.Name, _, _ = strings.Cut(email, "@")
		}

		return &user, true, model.Create(ctx, &user)
	case err != nil:
		return nil, false, err
	}
	values := db.Values{"password": hashed}
	if u.name != "" {
		values["name"] = u.name
	}

	return &user, false, model.Update(ctx, &user, values)
}

// fail reports err, as JSON with --json, and exits with status 2 for a
// mistake in the arguments or 1 for anything else.
func (u *CreateUser) fail(c *console.Console, err error) error {
	code, status := "failed", 1
	var usage usageError
	if errors.As(err, &usage) {
		code, status = "invalid_arguments", 2
	}
	if !u.json {
		if status == 2 {
			c.Error(err.Error())

			return console.Exit(status)
		}

		return err
	}
	if werr := writeJSON(c, map[string]any{"error": map[string]string{"code": code, "message": err.Error()}}); werr != nil {
		return werr
	}

	return console.Exit(status)
}

// usageError is a mistake in the command's arguments.
type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

func checkEmail(email string) error {
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != strings.TrimSpace(email) {
		return fmt.Errorf("%q is not an email address, such as you@example.com", email)
	}

	return nil
}

func checkPassword(password string) error {
	switch {
	case len(password) < minPassword:
		return fmt.Errorf("the password must be at least %d characters", minPassword)
	case len(password) > maxPassword:
		return fmt.Errorf("the password must be at most %d bytes", maxPassword)
	}

	return nil
}

func writeJSON(c *console.Console, v any) error {
	enc := json.NewEncoder(c.Stdout())
	enc.SetIndent("", "  ")

	return enc.Encode(v)
}
