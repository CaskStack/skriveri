package feature_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"

	"app/tests"
)

func TestTheHomePageListsPublishedPosts(t *testing.T) {
	client := tests.New(t)

	client.Get("/").
		AssertOK().
		AssertViewIs("home").
		AssertSee("Featured").
		AssertSee("Introducing Skriveri").
		AssertSee("Let agents write the first draft").
		AssertDontSee("Rendering pages with Go views").
		AssertDontSee("Coming soon: the database driver")
}

func TestTheBlogIndexListsOnlyPublicPosts(t *testing.T) {
	client := tests.New(t)

	client.Get("/blog").
		AssertOK().
		AssertViewIs("blog.index").
		AssertSee("Blueprints describe your content").
		AssertDontSee("Rendering pages with Go views").
		AssertDontSee("Coming soon: the database driver")
}

func TestAPostRendersItsMarkdownAndRelatedPosts(t *testing.T) {
	client := tests.New(t)

	client.Get("/blog/blueprints-describe-your-content").
		AssertOK().
		AssertViewIs("blog.show").
		AssertSee("<title>Blueprints describe your content · Skriveri</title>").
		AssertSee("<h2>Field types</h2>").
		AssertSee("<td><code>toggle</code></td>").
		AssertSee("Related posts").
		AssertSee(`href="/blog/agents-and-mcp"`)
}

func TestRelatedPostsSkipDrafts(t *testing.T) {
	client := tests.New(t)

	// content-in-git links to a published post and to the draft.
	client.Get("/blog/content-in-git").
		AssertOK().
		AssertSee(`href="/blog/blueprints-describe-your-content"`).
		AssertDontSee(`href="/blog/rendering-with-go-views"`)
}

func TestDraftsAndScheduledPostsAreNotFound(t *testing.T) {
	client := tests.New(t)

	client.Get("/blog/rendering-with-go-views").AssertNotFound().AssertSee("This page isn't here.")
	client.Get("/blog/database-driver-preview").AssertNotFound()
}

func TestAScheduledPostAppearsOnceItsDatePasses(t *testing.T) {
	client := tests.New(t)
	client.TravelTo(time.Date(2027, time.January, 15, 9, 0, 0, 0, time.UTC))

	client.Get("/blog/database-driver-preview").AssertOK()
	client.Get("/blog").AssertSee("Coming soon: the database driver")
}

func TestTheAboutPageRenders(t *testing.T) {
	client := tests.New(t)

	client.Get("/about").
		AssertOK().
		AssertViewIs("pages.show").
		AssertSee("About this site").
		AssertSee("<strong>Skriveri</strong>")
}

func TestUnknownPathsAreNotFound(t *testing.T) {
	client := tests.New(t)

	client.Get("/no-such-page").AssertNotFound().AssertSee("This page isn't here.")
	client.Get("/blog/no-such-post").AssertNotFound()
}

func TestRootFilesAreServedDespiteThePagesRoute(t *testing.T) {
	client := tests.New(t)

	client.Get("/robots.txt").AssertOK().AssertSee("Disallow: /cp")
	client.Get("/css/site.css").AssertOK()
}

func TestTheControlPanelIsOpenLocally(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_ENV": "local"}))

	client.Get("/cp").AssertOK()
}

func TestTheControlPanelIsClosedElsewhere(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_ENV": "production",
		"APP_URL": "http://example.com", // production answers only its own host
	}))

	client.Get("/cp").AssertForbidden()
}

func TestUploadedAssetsAreServedFromThePublicDisk(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	cms := skriveri.From(client.Context())

	asset, err := cms.StoreAsset(client.Context(), "images", "Cover Photo.txt", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if asset.Path != "images/cover-photo.txt" || !strings.HasSuffix(asset.URL, "/storage/assets/images/cover-photo.txt") {
		t.Fatalf("asset = %+v", asset)
	}
	client.Get("/storage/assets/images/cover-photo.txt").AssertOK().AssertSee("hello")
	client.Command("skriveri:doctor").AssertSuccessful()
}

func TestTheLayoutShowsTheSiteGlobals(t *testing.T) {
	client := tests.New(t)

	client.Get("/").
		AssertOK().
		AssertSee(`<span>Skriveri</span>`).
		AssertSee(`<span class="brand-tagline">A CMS for Laravel Go</span>`).
		AssertSee("<p>Content lives in <code>content/</code> as Markdown files.</p>")
	client.Get("/no-such-page").AssertNotFound().AssertSee("<p>An example site for Skriveri, a CMS for Laravel Go.</p>")
}

func TestAChangedGlobalShowsOnEveryPage(t *testing.T) {
	// A copy of the content, so the test never writes to content/.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../content")); err != nil {
		t.Fatal(err)
	}
	client := tests.New(t, laraveltest.Env(map[string]string{"SKRIVERI_CONTENT_PATH": dir}))
	cms := skriveri.From(client.Context())

	if _, err := cms.UpdateGlobal(client.Context(), "site", map[string]any{"site_name": "Acme", "tagline": nil, "footer": "Made by **Acme**."}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/blog", "/about"} {
		client.Get(path).
			AssertOK().
			AssertSee("<span>Acme</span>").
			AssertDontSee("brand-tagline").
			AssertSee("<p>Made by <strong>Acme</strong>.</p>")
	}
	client.Command("skriveri:doctor").AssertSuccessful()
}
