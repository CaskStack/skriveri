package feature_test

import (
	"encoding/xml"
	"slices"
	"testing"

	"app/tests"
)

func TestTheFeedListsOnlyPublicPostsNewestFirst(t *testing.T) {
	client := tests.New(t)

	res := client.Get("/feed.xml").
		AssertOK().
		AssertHeader("Content-Type", "application/atom+xml; charset=utf-8")

	var feed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Title   string   `xml:"title"`
		Entries []struct {
			Title   string `xml:"title"`
			ID      string `xml:"id"`
			Content string `xml:"content"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal([]byte(res.Body), &feed); err != nil {
		t.Fatalf("the feed is not well-formed XML: %v", err)
	}
	if feed.Title != "Skriveri Starter" {
		t.Errorf("the feed's title is %q", feed.Title)
	}
	var titles []string
	for _, e := range feed.Entries {
		titles = append(titles, e.Title)
	}
	want := []string{"Deploying your site", "Working with agents", "Working in the control panel", "Writing content", "Welcome to Skriveri Starter"}
	if !slices.Equal(titles, want) {
		t.Errorf("the feed lists %q, want %q", titles, want)
	}
	if len(feed.Entries) == 0 {
		return
	}
	if got := feed.Entries[0].ID; got != "http://example.com/blog/deploying-your-site" {
		t.Errorf("the first entry's id is %q", got)
	}
	if feed.Entries[0].Content == "" {
		t.Error("the first entry has no content")
	}
}

func TestTheSitemapListsOnlyPublicPages(t *testing.T) {
	client := tests.New(t)

	res := client.Get("/sitemap.xml").
		AssertOK().
		AssertHeader("Content-Type", "application/xml; charset=utf-8")

	var set struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(res.Body), &set); err != nil {
		t.Fatalf("the sitemap is not well-formed XML: %v", err)
	}
	var locs []string
	for _, u := range set.URLs {
		locs = append(locs, u.Loc)
	}
	for _, want := range []string{
		"http://example.com/",
		"http://example.com/blog",
		"http://example.com/blog/welcome-to-skriveri-starter",
		"http://example.com/blog/deploying-your-site",
		"http://example.com/about",
		"http://example.com/contact",
		"http://example.com/building-blocks",
	} {
		if !slices.Contains(locs, want) {
			t.Errorf("the sitemap lacks %s: %q", want, locs)
		}
	}
	for _, hidden := range []string{"http://example.com/blog/notes-on-themes", "http://example.com/blog/a-post-from-the-future"} {
		if slices.Contains(locs, hidden) {
			t.Errorf("the sitemap lists %s, which is not public", hidden)
		}
	}
	if len(locs) != 10 {
		t.Errorf("the sitemap lists %d pages, want 10: %q", len(locs), locs)
	}
}
