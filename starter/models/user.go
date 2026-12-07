// Package models holds the application's database models.
package models

import (
	"context"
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

// CurrentUser returns the signed-in user, or nil for a guest.
func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
