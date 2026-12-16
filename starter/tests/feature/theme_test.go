package feature_test

import (
	"testing"

	"app/tests"
)

func TestThemeStylesheetFollowsTheBaseStyles(t *testing.T) {
	client := tests.New(t)
	for _, path := range []string{"/", "/blog", "/blog/writing-content", "/contact", "/login", "/missing-page"} {
		page := client.Get(path)
		if path == "/missing-page" {
			page.AssertNotFound()
		} else {
			page.AssertOK()
		}
		page.AssertSeeInOrder("/css/site.css", "/design/theme.css")
	}
	client.Get("/css/theme.css").AssertOK().AssertSee("prefers-color-scheme: dark")
	client.Get("/design/theme.css").AssertOK().AssertSee("prefers-color-scheme: dark")
}
