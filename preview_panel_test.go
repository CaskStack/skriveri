package skriveri_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// previewAnswer is what the preview routes answer.
type previewAnswer struct {
	Token     string              `json:"token"`
	URL       *string             `json:"url"`
	ExpiresAt *string             `json:"expires_at"`
	Problems  map[string][]string `json:"problems"`
}

// decodeAnswer reads a preview route's answer.
func decodeAnswer(t *testing.T, res *webtest.Response) previewAnswer {
	t.Helper()
	var a previewAnswer
	if err := json.Unmarshal([]byte(res.Body), &a); err != nil {
		t.Fatalf("the answer is not JSON: %v\n%s", err, res.Body)
	}

	return a
}

// decodeErrors reads the errors of a 422 or the code of any other JSON
// error.
func decodeErrors(t *testing.T, res *webtest.Response) (code string, errs map[string][]string) {
	t.Helper()
	var body struct {
		Code   string              `json:"code"`
		Errors map[string][]string `json:"errors"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatalf("the answer is not JSON: %v\n%s", err, res.Body)
	}

	return body.Code, body.Errors
}

// previewBody is a preview route's body for the news collection.
func previewBody(entry string, data map[string]any) map[string]any {
	body := map[string]any{"collection": "news", "slug": nil, "status": "published", "date": nil, "data": data}
	if entry != "" {
		body["entry"] = entry
	}

	return body
}

func TestThePanelStartsUpdatesAndEndsAPreview(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, secret, _ := newsContent(t, s)
		cp := s.cp()

		// Start, for a stored entry.
		body := previewBody(first.ID, map[string]any{"title": "First, revised", "summary": "S", "views": 3})
		body["slug"], body["date"] = "first", first.Date.Format(time.RFC3339)
		a := decodeAnswer(t, cp.PostJSON("/cp/preview", body).AssertOK())
		if len(a.Token) != 43 || a.URL == nil || !strings.HasPrefix(*a.URL, "/news/first?"+skriveri.PreviewParameter+"="+a.Token) || a.Problems == nil || len(a.Problems) != 0 {
			t.Fatalf("answer = %+v", a)
		}
		if want := day.Add(skriveri.PreviewLifetime).Format(time.RFC3339); a.ExpiresAt == nil || *a.ExpiresAt != want {
			t.Fatalf("expires_at = %v, want %s", a.ExpiresAt, want)
		}

		// The URL shows the values to the signed-in user, the stored page
		// to a guest.
		assertPreviewed(t, "the editor", cp.Get(*a.URL).AssertOK().AssertSeeHTML(`<h1>First, revised</h1>`))
		assertSameResponse(t, "a guest", s.Get(*a.URL), s.Get("/news/first"))

		// An update replaces the values and extends the preview.
		s.Travel(10 * time.Minute)
		body = previewBody("", map[string]any{"title": "First, again", "summary": "S"})
		body["slug"], body["date"] = "first", first.Date.Format(time.RFC3339)
		u := decodeAnswer(t, cp.PutJSON("/cp/preview/"+a.Token, body).AssertOK())
		if u.Token != a.Token || u.URL == nil || *u.URL != *a.URL {
			t.Fatalf("update answer = %+v, want the same token and URL as %+v", u, a)
		}
		if want := day.Add(10*time.Minute + skriveri.PreviewLifetime).Format(time.RFC3339); *u.ExpiresAt != want {
			t.Fatalf("expires_at = %s, want %s", *u.ExpiresAt, want)
		}
		cp.Get(*u.URL).AssertSeeHTML(`<h1>First, again</h1>`)
		// It lived past the first 30 minutes because of the update.
		s.Travel(25 * time.Minute)
		cp.Get(*u.URL).AssertSeeHTML(`<h1>First, again</h1>`)

		// A body may name the entry, if it is the preview's.
		cp.PutJSON("/cp/preview/"+a.Token, previewBody(first.ID, map[string]any{"title": "Same entry"})).AssertOK()
		code, errs := decodeErrors(t, cp.PutJSON("/cp/preview/"+a.Token, previewBody(secret.ID, nil)).AssertUnprocessable())
		if errs["id"] == nil {
			t.Errorf("another entry: code %q, errors %v, want one keyed id", code, errs)
		}

		// End.
		ended := decodeAnswer(t, cp.Delete("/cp/preview/"+a.Token).AssertOK())
		if ended.Token != a.Token || ended.URL != nil || ended.ExpiresAt != nil || ended.Problems == nil || len(ended.Problems) != 0 {
			t.Errorf("end answer = %+v", ended)
		}
		assertSameResponse(t, "an ended preview", cp.Get(*a.URL), s.Get("/news/first"))
		cp.PutJSON("/cp/preview/"+a.Token, body).AssertNotFound()
		cp.Delete("/cp/preview/" + a.Token).AssertNotFound()

		// An entry that was never saved.
		a = decodeAnswer(t, cp.PostJSON("/cp/preview", previewBody("", map[string]any{"title": "Brand new"})).AssertOK())
		if !strings.HasPrefix(*a.URL, "/news/brand-new?") {
			t.Fatalf("URL = %q", *a.URL)
		}
		cp.Get(*a.URL).AssertSeeHTML(`<h1>Brand new</h1>`)
	})
}

func TestPreviewProblemsAreKeyedAndWordedLikeSaveErrors(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		newsContent(t, s)
		cp := s.cp()
		data := map[string]any{"title": "T", "summary": "S", "views": "many", "blocks": []any{
			map[string]any{"type": "text", "body": "ok"},
			map[string]any{"type": "quote", "words": "w", "rank": "high"},
		}}

		a := decodeAnswer(t, cp.PostJSON("/cp/preview", previewBody("", data)).AssertOK())
		saved := s.Client.WithHeader("Accept", "application/json").ActingAs(admin).WithHeader("X-Roles", "writer")
		save := previewBody("", data)
		save["slug"] = "x"
		_, errs := decodeErrors(t, saved.PostJSON("/cp/collections/news", save).AssertUnprocessable())

		for _, key := range []string{"data.views", "data.blocks.1.rank", "label.data.blocks.1.rank"} {
			if len(a.Problems[key]) == 0 {
				t.Fatalf("problems = %v, want %s", a.Problems, key)
			}
			if fmt.Sprint(a.Problems[key]) != fmt.Sprint(errs[key]) {
				t.Errorf("%s: preview says %q, save says %q", key, a.Problems[key], errs[key])
			}
		}
		if _, ok := a.Problems["data.summary"]; ok {
			t.Errorf("problems = %v: required is not enforced", a.Problems)
		}
		// The preview still shows what is valid.
		cp.Get(*a.URL).AssertOK().AssertSeeHTML(`<h1>T</h1>`)
	})
}

func TestAPreviewRefusesABadSlugStatusOrDate(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	newsContent(t, s)
	cp := s.cp()
	body := previewBody("", map[string]any{"title": "T"})
	body["slug"], body["status"] = "Bad Slug", "live"

	_, errs := decodeErrors(t, cp.PostJSON("/cp/preview", body).AssertUnprocessable())
	if errs["slug"] == nil || errs["status"] == nil {
		t.Errorf("errors = %v, want slug and status", errs)
	}
	// A date that cannot be read is reported alone.
	body["slug"], body["status"], body["date"] = "good", "draft", "yesterday"
	_, errs = decodeErrors(t, cp.PostJSON("/cp/preview", body).AssertUnprocessable())
	if errs["date"] == nil || errs["date"][0] != "Enter a valid date." {
		t.Errorf("errors = %v, want a date message", errs)
	}
	// No slug and no title.
	body["date"], body["slug"], body["data"] = nil, nil, map[string]any{}
	if _, errs = decodeErrors(t, cp.PostJSON("/cp/preview", body).AssertUnprocessable()); len(errs["slug"]) != 1 || errs["slug"][0] != "Add a title or a slug to see a preview." {
		t.Errorf("errors = %v, want the slug worded for an editor", errs)
	}
	for _, title := range []any{"", nil, "!!!"} {
		body["data"] = map[string]any{"title": title}
		if _, errs = decodeErrors(t, cp.PostJSON("/cp/preview", body).AssertUnprocessable()); len(errs["slug"]) != 1 || errs["slug"][0] != "Add a title or a slug to see a preview." {
			t.Errorf("title %v: errors = %v, want the slug worded for an editor", title, errs)
		}
	}
	// A slug typed by hand with an empty title previews: required is not enforced.
	body["slug"], body["data"] = "by-hand", map[string]any{"title": ""}
	cp.PostJSON("/cp/preview", body).AssertOK()
	body["slug"] = nil
	cp.PostBody("/cp/preview", "application/json", []byte(`[1`)).AssertStatus(400)
}

func TestPreviewRoutesAnswerUnknownThings(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	newsContent(t, s)
	cp := s.cp()

	for _, token := range []string{strings.Repeat("A", 43), "not-a-token"} {
		code, _ := decodeErrors(t, cp.PutJSON("/cp/preview/"+token, previewBody("", map[string]any{"title": "T"})).AssertNotFound())
		if code != skriveri.CodePreviewNotFound {
			t.Errorf("update code = %q", code)
		}
		code, _ = decodeErrors(t, cp.Delete("/cp/preview/"+token).AssertNotFound())
		if code != skriveri.CodePreviewNotFound {
			t.Errorf("end code = %q", code)
		}
	}
	// An expired token.
	a := decodeAnswer(t, cp.PostJSON("/cp/preview", previewBody("", map[string]any{"title": "T"})).AssertOK())
	s.Travel(skriveri.PreviewLifetime + time.Second)
	cp.PutJSON("/cp/preview/"+a.Token, previewBody("", nil)).AssertNotFound()

	// Someone who may do everything is told which of these is missing.
	root := s.ActingAs(admin).WithHeader("X-Roles", "super")
	body := previewBody("", map[string]any{"title": "T"})
	body["collection"] = "nope"
	if code, _ := decodeErrors(t, root.PostJSON("/cp/preview", body).AssertNotFound()); code != "collection_not_found" {
		t.Errorf("collection code = %q", code)
	}
	missing := previewBody("01HZY3N7Q8V9W0X1Y2Z3A4B5C6", map[string]any{"title": "T"})
	if code, _ := decodeErrors(t, cp.PostJSON("/cp/preview", missing).AssertNotFound()); code != "entry_not_found" {
		t.Errorf("entry code = %q", code)
	}
}

func TestPreviewRoutesRefuseWhoMaySaveNothing(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	first, _, _, _ := newsContent(t, s)
	a := decodeAnswer(t, s.cp().PostJSON("/cp/preview", previewBody(first.ID, map[string]any{"title": "T"})).AssertOK())
	body := previewBody(first.ID, map[string]any{"title": "T"})

	// May view only.
	reader := s.ActingAs(admin).WithHeader("X-Roles", "reader")
	code, _ := decodeErrors(t, reader.PostJSON("/cp/preview", body).AssertForbidden())
	if code != content.CodeForbidden {
		t.Errorf("code = %q", code)
	}
	// May not publish an entry that is published.
	drafter := s.ActingAs(admin).WithHeader("X-Roles", "drafter")
	drafter.PostJSON("/cp/preview", body).AssertForbidden()
	// Another user who may not save the entry may not touch the preview.
	other := s.ActingAs(&user{ID: 9, IsAdmin: true}).WithHeader("X-Roles", "reader")
	other.PutJSON("/cp/preview/"+a.Token, body).AssertForbidden()
	other.Delete("/cp/preview/" + a.Token).AssertForbidden()
	// Nor may a user the panel's gate refuses, or a guest.
	s.ActingAs(&user{ID: 8}).PostJSON("/cp/preview", body).AssertForbidden()
	if res := s.PostJSON("/cp/preview", body); res.Status < 300 {
		t.Errorf("a guest got %d", res.Status)
	}
}

func TestAPreviewOfACollectionWithoutARouteIsUnprocessable(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	newsContent(t, s)
	cp := s.ActingAs(admin).WithHeader("X-Roles", "super")

	body := map[string]any{"collection": "pages", "status": "draft", "data": map[string]any{"title": "About"}}
	res := cp.PostJSON("/cp/preview", body).AssertUnprocessable()
	if code, _ := decodeErrors(t, res); code != skriveri.CodePreviewNoRoute {
		t.Errorf("code = %q", code)
	}
	res.AssertSee("no public page")
	// A route that cannot give the entry a URL.
	body["collection"] = "archive"
	if code, _ := decodeErrors(t, cp.PostJSON("/cp/preview", body).AssertUnprocessable()); code != skriveri.CodePreviewNoURL {
		t.Errorf("code = %q", code)
	}
}

func TestAPreviewTakesTheLargestBodyASaveTakes(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	newsContent(t, s)
	blocks := make([]any, content.MaxListItems)
	for i := range blocks {
		blocks[i] = map[string]any{"type": "quote", "words": fmt.Sprint("w", i), "rank": i}
	}
	a := decodeAnswer(t, s.cp().PostJSON("/cp/preview", previewBody("", map[string]any{"title": "Many", "blocks": blocks})).AssertOK())
	if len(a.Problems) != 0 {
		t.Errorf("problems = %v", a.Problems)
	}
}

func TestTheEditPagesSayWhetherAPreviewIsAvailable(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, _, _ := newsContent(t, s)
		visit := asInertia(s.cp())
		want := map[string]any{
			"available": true, "reason": nil,
			"start_url": "/cp/preview", "update_url": "/cp/preview/{token}", "end_url": "/cp/preview/{token}",
			"parameter": "skriveri_preview", "lifetime_seconds": 1800,
		}
		visit.Get("/cp/collections/news/create").AssertInertia("Entries/Edit").AssertProp("preview", want)
		visit.Get("/cp/collections/news/"+first.ID).AssertInertia("Entries/Edit").AssertProp("preview", want)

		// A collection without a route.
		asInertia(s.ActingAs(admin).WithHeader("X-Roles", "super")).Get("/cp/collections/pages/create").
			AssertProp("preview.available", false).
			AssertProp("preview.start_url", "/cp/preview").
			AssertProp("preview.reason", "This collection has no public page, so there is nothing to preview. A developer can give it one by adding a route to its collection file.")

		// Someone who may view but not save.
		asInertia(s.ActingAs(admin).WithHeader("X-Roles", "reader")).Get("/cp/collections/news/"+first.ID).
			AssertProp("preview.available", false).
			AssertProp("preview.reason", "You don't have permission to save entries in this collection, so you can't preview them.")
	})
}

func TestThePreviewRoutesAreClosedWithThePanel(t *testing.T) {
	t.Parallel()
	s := previewSite(t, func(cfg *skriveri.Config) { cfg.ControlPanel = false })
	body := previewBody("", map[string]any{"title": "T"})
	s.cp().PostJSON("/cp/preview", body).AssertNotFound()
	s.cp().PutJSON("/cp/preview/"+strings.Repeat("A", 43), body).AssertNotFound()
	s.cp().Delete("/cp/preview/" + strings.Repeat("A", 43)).AssertNotFound()
}
