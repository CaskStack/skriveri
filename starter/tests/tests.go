// Package tests builds the application for tests.
package tests

import (
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

// Now is the time every test starts at, so the example content's scheduled
// post stays scheduled whenever the tests run.
var Now = time.Date(2026, time.December, 15, 12, 0, 0, 0, time.UTC)

// New builds the application from bootstrap.Options for one test, with an
// in-memory SQLite database of its own, and returns a client for it. The
// tests read the real content in content/; they never write to it.
func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_NAME":          "Skriveri Starter",
			"APP_ENV":           "testing",
			"APP_DEBUG":         "true",
			"BCRYPT_ROUNDS":     "4",
			"CACHE_STORE":       "memory",
			"DATABASE_URL":      "sqlite:storage/database.sqlite",
			"MAIL_MAILER":       "log",
			"OTEL_SDK_DISABLED": "true",
			"QUEUE_CONNECTION":  "sync",
			"SESSION_DRIVER":    "memory",
			// No file watcher in tests: each test builds its own application.
			"SKRIVERI_WATCH": "false",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...).TravelTo(Now)
}
