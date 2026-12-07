package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestUserCreateMakesAUserWhoCanSignIn(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create Editor@Example.com --password=correct-horse").
		AssertSuccessful().
		AssertErrorOutputContains("Created editor@example.com.")
	client.AssertDatabaseHas("users", db.Values{"email": "editor@example.com", "name": "editor"})

	client.Post("/login", url.Values{"email": {"editor@example.com"}, "password": {"correct-horse"}}).
		AssertRedirect("/cp").
		AssertAuthenticated()
}

func TestUserCreateAsksForTheEmailAndPassword(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create --name=Ada",
		laraveltest.Answer("Email address", "ada@example.com"),
		laraveltest.Answer("Password", "correct-horse"),
	).AssertSuccessful()

	client.AssertDatabaseHas("users", db.Values{"email": "ada@example.com", "name": "Ada"})
}

func TestUserCreateChangesAnExistingUsersPassword(t *testing.T) {
	client := tests.New(t)
	client.Command("user:create editor@example.com --password=first-password").AssertSuccessful()

	client.Command("user:create editor@example.com --password=second-password --json").
		AssertSuccessful().
		AssertOutputContains(`"email": "editor@example.com"`).
		AssertOutputContains(`"created": false`)

	client.Post("/login", url.Values{"email": {"editor@example.com"}, "password": {"first-password"}}).AssertGuest()
	client.Post("/login", url.Values{"email": {"editor@example.com"}, "password": {"second-password"}}).AssertAuthenticated()
}

func TestUserCreatePrintsJSON(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create editor@example.com --password=correct-horse --json").
		AssertSuccessful().
		AssertOutputContains(`"id": 1`).
		AssertOutputContains(`"name": "editor"`).
		AssertOutputContains(`"created": true`)
}

func TestUserCreateRejectsBadInput(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create not-an-email --password=correct-horse --json").
		AssertExitCode(2).
		AssertOutputContains(`"code": "invalid_arguments"`).
		AssertOutputContains("is not an email address")
	client.Command("user:create editor@example.com --password=short").
		AssertExitCode(2).
		AssertErrorOutputContains("at least 8 characters")
	client.AssertDatabaseMissing("users", db.Values{"email": "editor@example.com"})
}
