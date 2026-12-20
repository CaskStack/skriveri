// Package feed serves the blog's Atom feed at /feed.xml.
package feed

import (
	"encoding/xml"
	"time"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// Size is how many of the latest posts the feed holds.
const Size = 20

// Atom is an Atom 1.0 feed (RFC 4287).
type Atom struct {
	XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
	Title   string   `xml:"title"`
	Links   []Link   `xml:"link"`
	ID      string   `xml:"id"`
	Updated string   `xml:"updated"`
	Author  Person   `xml:"author"`
	Entries []Entry  `xml:"entry"`
}

// Link is an Atom link.
type Link struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
}

// Person is an Atom author.
type Person struct {
	Name string `xml:"name"`
}

// Entry is one post in the feed.
type Entry struct {
	Title     string `xml:"title"`
	Link      Link   `xml:"link"`
	ID        string `xml:"id"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
	Summary   string `xml:"summary,omitempty"`
	Content   Text   `xml:"content"`
}

// Text is an Atom text construct holding HTML.
type Text struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

// Show answers the feed of the latest public posts, newest first. Drafts
// and scheduled posts are never in it.
func Show(r *web.Request) *web.Response {
	cms := skriveri.From(r)
	posts, _, err := cms.Published(r, content.NewQuery("blog").
		OrderBy(content.AttrDate, content.Desc).
		WithLimit(Size))
	if err != nil {
		return web.Fail(err)
	}

	feed := Atom{
		Title: config.From(r).App.Name,
		Links: []Link{
			{Href: urls.To(r, "/feed.xml"), Rel: "self", Type: "application/atom+xml"},
			{Href: urls.To(r, "/"), Rel: "alternate", Type: "text/html"},
		},
		ID:     urls.To(r, "/"),
		Author: Person{Name: config.From(r).App.Name},
	}
	// The feed changed when its latest post did; with no posts, now.
	var updated time.Time
	paths, err := cms.EntryURLs(r, posts)
	if err != nil {
		return web.Fail(err)
	}
	for i, post := range posts {
		path := paths[i]
		body, _ := post.Data["content"].(string)
		html, err := cms.Markdown(body)
		if err != nil {
			return web.Fail(err)
		}
		title, _ := post.Data["title"].(string)
		summary, _ := post.Data["excerpt"].(string)
		link := urls.To(r, path)
		feed.Entries = append(feed.Entries, Entry{
			Title:     title,
			Link:      Link{Href: link, Rel: "alternate", Type: "text/html"},
			ID:        link,
			Published: stamp(post.Date),
			Updated:   stamp(post.UpdatedAt),
			Summary:   summary,
			Content:   Text{Type: "html", Body: string(html)},
		})
		if post.UpdatedAt.After(updated) {
			updated = post.UpdatedAt
		}
	}
	if updated.IsZero() {
		updated = date.Now(r)
	}
	feed.Updated = stamp(updated)

	out, err := xml.MarshalIndent(feed, "", "  ")
	if err != nil {
		return web.Fail(err)
	}
	res := web.Text(xml.Header + string(out) + "\n")
	res.Header.Set("Content-Type", "application/atom+xml; charset=utf-8")

	return res
}

func stamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
