// Package tests builds the application for tests.
package tests

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

// New builds the application from bootstrap.Options for one test and returns
// a client for it. The tests read the real content in content/; they never
// write to it.
func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_NAME":         "Skriveri",
			"APP_ENV":          "testing",
			"APP_DEBUG":        "true",
			"CACHE_STORE":      "memory",
			"SESSION_DRIVER":   "memory",
			"QUEUE_CONNECTION": "sync",
			"MAIL_MAILER":      "log",
			// No file watcher in tests: each test builds its own application.
			"SKRIVERI_WATCH": "false",
			// A test that submits a form keeps its submissions to itself.
			"SKRIVERI_SUBMISSIONS_PATH": t.TempDir(),
			// Revisions, should a test write, go to a directory of its own.
			"SKRIVERI_REVISIONS_PATH": t.TempDir(),
		}),
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}
