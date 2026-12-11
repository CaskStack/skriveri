package skriveri_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestUpdatingAPreviewByTokenKeepsWhatTheCallerLeavesOut(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewMCPSite(t, "writer", driver...)
		newsContent(t, s)
		cp := s.cp()
		published := `<p class="status">published</p>`

		// An agent starts a preview with its own slug, status, and date.
		out, isErr := mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "slug": "custom-slug", "status": "published", "date": "2024-05-01",
			"data": map[string]any{"title": "Custom", "summary": "One"},
		})
		if isErr {
			t.Fatalf("preview_entry = %v", out)
		}
		token, url := out["token"].(string), out["url"].(string)
		if !strings.HasPrefix(url, "/news/custom-slug?") {
			t.Fatalf("url = %q", url)
		}
		cp.Get(url).AssertOK().AssertSeeHTML(published)

		// It changes only the values: the slug, status, and date stay.
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "token": token, "data": map[string]any{"title": "Custom again", "summary": "Two"},
		})
		if isErr || out["url"] != url {
			t.Fatalf("an update = %v", out)
		}
		cp.Get(url).AssertOK().AssertSeeHTML(`<h1>Custom again</h1>`).AssertSeeHTML(published)

		// What it passes does change: the status, and then the slug.
		out, _ = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "token": token, "status": "draft", "data": map[string]any{"title": "Custom again"},
		})
		cp.Get(out["url"].(string)).AssertOK().AssertSeeHTML(`<p class="status">draft</p>`)
		out, _ = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "news", "token": token, "slug": "renamed", "data": map[string]any{"title": "Custom again"},
		})
		if got := out["url"].(string); !strings.HasPrefix(got, "/news/renamed?") {
			t.Errorf("a new slug: url = %q", got)
		}
		cp.Get(out["url"].(string)).AssertOK().AssertSeeHTML(`<p class="status">draft</p>`)

		// The date is kept too, which the archive's address depends on; an
		// empty date clears it.
		out, _ = mcpCall(t, s, "preview_entry", map[string]any{
			"collection": "archive", "status": "draft", "date": "2023-02-03", "data": map[string]any{"title": "Old"},
		})
		archive, url := out["token"].(string), out["url"].(string)
		if !strings.HasPrefix(url, "/archive/2023/old?") {
			t.Fatalf("archive url = %q", url)
		}
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{"collection": "archive", "token": archive, "data": map[string]any{"title": "Older"}})
		if isErr || out["url"] != url {
			t.Errorf("an update that leaves the date out = %v", out)
		}
		out, isErr = mcpCall(t, s, "preview_entry", map[string]any{"collection": "archive", "token": archive, "date": "", "data": map[string]any{"title": "Older"}})
		if !isErr || out["code"] != skriveri.CodePreviewNoURL {
			t.Errorf("an update with an empty date = %v (error %v)", out, isErr)
		}
	})
}

func TestUpdatingAPreviewWithTheCommandKeepsWhatItLeavesOut(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		newsContent(t, s)
		cp := s.cp()
		run := func(args ...string) map[string]any {
			t.Helper()
			return decode[map[string]any](t, s.CommandArgs(append([]string{"skriveri:entry:preview", "--json"}, args...)).AssertSuccessful())
		}

		got := run("news", "--slug", "custom-slug", "--status", "published", "--date", "2024-05-01", "--data", `{"title": "Custom", "summary": "One"}`)
		token, url := got["token"].(string), got["url"].(string)
		if !strings.HasPrefix(url, "/news/custom-slug?") {
			t.Fatalf("url = %q", url)
		}

		got = run("--token="+token, "--data", `{"title": "Custom again", "summary": "Two"}`)
		if got["url"] != url {
			t.Errorf("an update changed the url to %v", got["url"])
		}
		cp.Get(url).AssertOK().AssertSeeHTML(`<h1>Custom again</h1>`).AssertSeeHTML(`<p class="status">published</p>`)

		got = run("--token="+token, "--status", "draft", "--data", `{"title": "Custom again"}`)
		cp.Get(got["url"].(string)).AssertOK().AssertSeeHTML(`<p class="status">draft</p>`)

		// The date, on a collection whose address needs one; "none" clears it.
		got = run("archive", "--status", "draft", "--date", "2023-02-03", "--data", `{"title": "Old"}`)
		archive, aurl := got["token"].(string), got["url"].(string)
		if got = run("--token="+archive, "--data", `{"title": "Older"}`); got["url"] != aurl {
			t.Errorf("an update that leaves the date out: url = %v, want %s", got["url"], aurl)
		}
		failure := decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", "--json", "--token=" + archive, "--date", "none", "--data", `{"title": "Older"}`}).AssertExitCode(1))["error"]
		if failure["code"] != skriveri.CodePreviewNoURL {
			t.Errorf("an update with --date none = %v", failure)
		}
	})
}

func TestThePreviewServiceKeepsWhatAnUpdateAsksToKeep(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	newsContent(t, s)
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)

	p, err := s.cms.StartPreview(s.editor("writer"), skriveri.PreviewInput{Collection: "archive", Slug: "kept", Status: content.StatusDraft, Date: day, Values: map[string]any{"title": "Old"}})
	if err != nil {
		t.Fatal(err)
	}
	// Without the flags an update sets what it is given, as the panel's
	// always does: a missing date here is none.
	_, err = s.cms.UpdatePreview(s.editor("writer"), p.Token, skriveri.PreviewInput{Slug: "kept", Status: content.StatusDraft, Values: map[string]any{"title": "Old"}})
	var unavailable *skriveri.PreviewUnavailableError
	if !errors.As(err, &unavailable) || unavailable.Kind != skriveri.CodePreviewNoURL {
		t.Fatalf("an update without a date = %v, want no URL", err)
	}
	q, err := s.cms.UpdatePreview(s.editor("writer"), p.Token, skriveri.PreviewInput{KeepSlug: true, KeepStatus: true, KeepDate: true, Values: map[string]any{"title": "Newer"}})
	if err != nil || !strings.HasPrefix(q.URL, "/archive/2024/kept?") {
		t.Fatalf("an update that keeps all three = %v, %v", q, err)
	}
}

func TestPreviewUnavailableErrorsCarryTheEditorsReason(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	newsContent(t, s)
	for collection, want := range map[string]struct{ kind, reason string }{
		"pages":   {skriveri.CodePreviewNoRoute, "This collection has no public page, so there is nothing to preview. A developer can give it one by adding a route to its collection file."},
		"archive": {skriveri.CodePreviewNoURL, "This entry has no public address yet, so it can't be previewed. Its address is built from a value the entry doesn't have, such as its date: fill that in, or save the entry first."},
	} {
		_, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: collection, Status: content.StatusDraft, Values: map[string]any{"title": "x"}})
		var unavailable *skriveri.PreviewUnavailableError
		if !errors.As(err, &unavailable) || unavailable.Kind != want.kind {
			t.Fatalf("%s: %v", collection, err)
		}
		if unavailable.Reason != want.reason || unavailable.EditorReason() != want.reason {
			t.Errorf("%s: Reason = %q, want %q", collection, unavailable.Reason, want.reason)
		}
		if unavailable.Message == want.reason || !strings.HasPrefix(unavailable.Error(), "skriveri: ") {
			t.Errorf("%s: the developer message is %q", collection, unavailable.Message)
		}
		// The panel answers with the same words.
		body := map[string]any{"collection": collection, "status": "draft", "data": map[string]any{"title": "x"}}
		s.ActingAs(admin).WithHeader("X-Roles", "super").PostJSON("/cp/preview", body).AssertUnprocessable().
			AssertJSONPath("code", want.kind).AssertJSONPath("message", want.reason)
	}
	// A bare error falls back to its message as a sentence.
	bare := &skriveri.PreviewUnavailableError{Kind: "x", Message: "skriveri: something is off"}
	if bare.EditorReason() != "Something is off." {
		t.Errorf("EditorReason = %q", bare.EditorReason())
	}
}

func TestTheEditPageSaysWhetherTheEntryCanBePreviewedAsItIsNow(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, _, _ := newsContent(t, s) // published
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		idea := s.news(t, "idea", "Idea", content.StatusDraft, day, nil)
		drafter := asInertia(s.ActingAs(admin).WithHeader("X-Roles", "drafter"))
		writer := asInertia(s.ActingAs(admin).WithHeader("X-Roles", "writer"))

		// A drafter may edit but not publish: a published entry can't be
		// previewed (the preview would be refused), a draft or a new
		// entry can.
		drafter.Get("/cp/collections/news/"+first.ID).AssertInertia("Entries/Edit").
			AssertProp("preview.available", false).
			AssertProp("preview.reason", "This entry is published, and you don't have permission to publish in this collection, so you can't preview it: a preview needs the permission to save the entry as it is.")
		drafter.Get("/cp/collections/news/"+idea.ID).AssertProp("preview.available", true).AssertProp("preview.reason", nil)
		drafter.Get("/cp/collections/news/create").AssertProp("preview.available", true)
		writer.Get("/cp/collections/news/"+first.ID).AssertProp("preview.available", true)

		// And it agrees with what the preview routes do.
		body := previewBody(first.ID, map[string]any{"title": "T"})
		s.ActingAs(admin).WithHeader("X-Roles", "drafter").PostJSON("/cp/preview", body).AssertForbidden()
		body = previewBody(idea.ID, map[string]any{"title": "T"})
		body["status"] = "draft"
		s.ActingAs(admin).WithHeader("X-Roles", "drafter").PostJSON("/cp/preview", body).AssertOK()
	})
}

func TestAPreviewOfAnEntryThatHoldsAKeptSetShowsNothingOfIt(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
		e := s.news(t, "kept", "Kept", content.StatusPublished, day, map[string]any{"blocks": []any{
			map[string]any{"type": "text", "body": "Before"},
		}})
		// A set of a type the blueprint no longer has, left by an older one.
		st, err := s.cms.Store()
		if err != nil {
			t.Fatal(err)
		}
		e.Data["blocks"] = []any{
			map[string]any{"type": "text", "body": "Before"},
			videoSet(),
			map[string]any{"type": "quote", "words": "After", "rank": int64(2)},
		}
		if err := st.Entries().Save(s.ctx(), e); err != nil {
			t.Fatal(err)
		}
		stored, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}

		// As an agent or the panel sends it: the stored values, as read,
		// the kept set among them, with a change to the title.
		values := map[string]any{}
		for k, v := range stored.Data {
			values[k] = v
		}
		values["title"] = "Kept, previewed"
		p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: e.ID, Values: values, Slug: stored.Slug, Status: content.StatusPublished, Date: day})
		if p.Problems != nil {
			t.Errorf("the preview reports problems for the kept set: %v", p.Problems.Errors)
		}
		page := s.cp().Get(p.URL).AssertOK().AssertSeeHTML(`<h1>Kept, previewed</h1>`).
			AssertSeeHTML(`<b class="text">`).AssertSeeHTML(`<b class="quote">After|2</b>`).AssertDontSee("example.com")
		assertPreviewed(t, "the preview", page)
		if strings.Contains(page.Body, `class="video"`) {
			t.Errorf("the page shows the kept set:\n%s", page.Body)
		}

		// The same through an update that leaves the values to the stored
		// entry, and the stored entry itself is untouched.
		if _, err := s.cms.UpdatePreview(s.editor(), p.Token, skriveri.PreviewInput{Values: values, KeepSlug: true, KeepStatus: true, KeepDate: true}); err != nil {
			t.Fatal(err)
		}
		again, err := s.cms.Entry(s.ctx(), e.ID)
		if err != nil || !reflect.DeepEqual(again.Data, stored.Data) {
			t.Errorf("the preview changed the stored entry: %v\n%#v", err, again.Data)
		}
	})
}
