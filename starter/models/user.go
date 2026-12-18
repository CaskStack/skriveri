// Package models holds the application's database models.
package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
)

// User is someone who may sign in to the control panel. Create one with
// the user:create command.
type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// AuthIdentifier returns the user's ID as text, for sessions and remember
// cookies.
func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

// AuthPassword returns the user's password hash.
func (u User) AuthPassword() string {
	return u.Password
}

// AuthRememberToken returns the user's remember token, or "" if they have
// none.
func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}

	return *u.RememberToken
}

// CurrentUser returns the signed-in user, or nil for a guest.
func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
