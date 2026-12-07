package feature_test

import (
	"testing"
	"time"

	"app/tests"
)

func TestAPostLinksToItsTags(t *testing.T) {
	client := tests.New(t)

	client.Get("/blog/agents-and-mcp").
		AssertOK().
		AssertSee(`<a class="term" href="/tags/laravel-go">Laravel Go</a>`).
		AssertSee(`<a class="term" href="/tags/mcp">MCP</a>`)
}

func TestATagPageListsItsPublishedPosts(t *testing.T) {
	client := tests.New(t)

	client.Get("/tags/laravel-go").
		AssertOK().
		AssertViewIs("tags.show").
		AssertSee("<title>Laravel Go · Skriveri</title>").
		AssertSee("Posts about the framework Skriveri is built for.").
		AssertSee("2 posts").
		AssertSee("Let agents write the first draft").
		AssertSee("Introducing Skriveri").
		AssertDontSee("Rendering pages with Go views").
		AssertDontSee("Coming soon: the database driver")
}

func TestTagsOnlyDraftsOrScheduledPostsUseAreNotFound(t *testing.T) {
	client := tests.New(t)

	client.Get("/tags/views").AssertNotFound()
	client.Get("/tags/database").AssertNotFound()
	client.Get("/tags/no-such-tag").AssertNotFound()

	client.TravelTo(time.Date(2027, time.January, 15, 9, 0, 0, 0, time.UTC))
	client.Get("/tags/database").AssertOK().AssertSee("Coming soon: the database driver")
}

func TestTheTagIndexCountsPublishedPosts(t *testing.T) {
	client := tests.New(t)

	client.Get("/tags").
		AssertOK().
		AssertViewIs("tags.index").
		AssertSee(`<a class="term" href="/tags/laravel-go">Laravel Go <span class="term-count">2</span></a>`).
		AssertSee(`<a class="term" href="/tags/flat-files">Flat Files <span class="term-count">2</span></a>`).
		AssertDontSee(`href="/tags/views"`).
		AssertDontSee(`href="/tags/database"`)
}

func TestTheTagsAreValidContent(t *testing.T) {
	client := tests.New(t)

	client.Command("skriveri:doctor").AssertSuccessful()
	client.Command("skriveri:terms tags --sort=count --desc").
		AssertSuccessful().
		AssertOutputContains("laravel-go")
}
