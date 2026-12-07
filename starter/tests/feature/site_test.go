package feature_test

import (
	"testing"
	"time"

	"app/tests"
)

func TestTheHomePageIntroducesTheSiteAndListsTheLatestPosts(t *testing.T) {
	client := tests.New(t)

	client.Get("/").
		AssertOK().
		AssertViewIs("home").
		AssertTitle("Skriveri Starter").
		AssertSee("Write in Markdown, publish from Git or the browser.").
		AssertSee("Featured").
		AssertSeeInOrder("Deploying your site", "Working with agents", "Working in the control panel").
		AssertSee(`<a href="/about">About</a>`).
		AssertDontSee("Notes on changing the theme").
		AssertDontSee("A post from the future")
}

func TestTheBlogIndexPagesThroughPublicPostsNewestFirst(t *testing.T) {
	client := tests.New(t)

	client.Get("/blog").
		AssertOK().
		AssertViewIs("blog.index").
		AssertTitle("Blog · Skriveri Starter").
		AssertSeeInOrder("Deploying your site", "Working with agents", "Working in the control panel", "Writing content").
		AssertDontSee("Welcome to Skriveri Starter").
		AssertSee("Page 1 of 2").
		AssertSee(`rel="next"`).
		AssertDontSee("Notes on changing the theme").
		AssertDontSee("A post from the future")

	client.Get("/blog?page=2").
		AssertOK().
		AssertSee("Welcome to Skriveri Starter").
		AssertSee(`rel="prev"`)

	client.Get("/blog?page=3").AssertNotFound()
}

func TestAPostShowsItsContentSeriesAndRelatedPosts(t *testing.T) {
	client := tests.New(t)

	client.Get("/blog/writing-content").
		AssertOK().
		AssertViewIs("blog.show").
		AssertTitle("Writing content · Skriveri Starter").
		AssertMeta("description", "Collections, blueprints, and entries: how Skriveri models content, and what an entry looks like on disk.").
		AssertMeta("og:type", "article").
		AssertMeta("article:published_time", "2026-11-09T00:00:00Z").
		AssertLink("canonical", "http://example.com/blog/writing-content").
		AssertSee(`<time datetime="2026-11-09">November 9, 2026</time>`).
		AssertSee("min read").
		AssertSee("<h2>Blueprints</h2>").
		AssertSee("Part of the guide").
		AssertSeeInOrder("Writing content", "Working in the control panel", "Working with agents", "Deploying your site").
		AssertSee("Related posts").
		AssertSee(`href="/blog/working-with-agents"`)
}

func TestAPageRenders(t *testing.T) {
	client := tests.New(t)

	client.Get("/about").
		AssertOK().
		AssertViewIs("pages.show").
		AssertTitle("About · Skriveri Starter").
		AssertMeta("description", "About this site, which is built with Skriveri, a CMS for Laravel Go.").
		AssertSee("<strong>Skriveri Starter</strong>").
		AssertSee(`<a href="/about" aria-current="page">About</a>`)
}

func TestDraftsAndScheduledPostsAreNotOnTheSite(t *testing.T) {
	client := tests.New(t)

	client.Get("/blog/notes-on-themes").AssertNotFound().AssertSee("There's no page here.")
	client.Get("/blog/a-post-from-the-future").AssertNotFound()
}

func TestAScheduledPostAppearsOnceItsDatePasses(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2030, time.January, 1, 9, 0, 0, 0, time.UTC))

	client.Get("/blog/a-post-from-the-future").AssertOK()
	client.Get("/blog").AssertSee("A post from the future")
}

func TestUnknownPagesAreTheThemedNotFoundPage(t *testing.T) {
	client := tests.New(t)

	client.Get("/no-such-page").
		AssertNotFound().
		AssertSee("There's no page here.").
		AssertSee(`class="site-header"`).
		AssertMeta("robots", "noindex, follow")
	client.Get("/blog/no-such-post").AssertNotFound().AssertSee("There's no page here.")
}

func TestFilesInPublicAreServedDespiteThePagesRoute(t *testing.T) {
	client := tests.New(t)

	client.Get("/robots.txt").AssertOK().AssertSee("Disallow: /cp")
	client.Get("/favicon.svg").AssertOK()
	client.Get("/css/site.css").AssertOK()
}
