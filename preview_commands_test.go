package skriveri_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
)

func TestThePreviewCommand(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, _, _ := newsContent(t, s)
		cp := s.cp()

		// Human output: the link on its own line, then when it expires.
		res := s.CommandArgs([]string{"skriveri:entry:preview", first.ID, "--data", `{"title": "First, revised", "summary": "Sum"}`}).AssertSuccessful()
		lines := strings.Split(strings.TrimSpace(res.Stdout), "\n")
		if len(lines) != 2 || !strings.HasPrefix(lines[0], "/news/first?"+skriveri.PreviewParameter+"=") || !strings.HasPrefix(lines[1], "Expires ") {
			t.Fatalf("human output = %q", res.Stdout)
		}
		assertPreviewed(t, "the link", cp.Get(lines[0]).AssertOK().AssertSeeHTML(`<h1>First, revised</h1>`))

		// --json is the object the preview_entry tool returns.
		got := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", first.ID, "--json",
			"--data", `{"title": "First, json"}`, "--data", `{"summary": "Merged"}`}).AssertSuccessful())
		token, url := got["token"].(string), got["url"].(string)
		if len(token) != 43 || !strings.HasPrefix(url, "/news/first?") || got["problems"] != nil {
			t.Fatalf("--json = %v", got)
		}
		assertPreviewed(t, "the json link", cp.Get(url).AssertOK().AssertSeeHTML(`<h1>First, json</h1>`).AssertSeeHTML(`<p class="summary">Merged</p>`))

		// --token updates that preview, keeping its link.
		got = decode[map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", first.ID, "--token=" + token, "--json",
			"--data", `{"title": "First, updated", "summary": "Again"}`}).AssertSuccessful())
		if got["token"] != token || got["url"] != url {
			t.Fatalf("an update = %v", got)
		}
		assertPreviewed(t, "the updated link", cp.Get(url).AssertOK().AssertSeeHTML(`<h1>First, updated</h1>`))

		// --end ends it, and a visitor's view is the stored page again.
		s.CommandArgs([]string{"skriveri:entry:preview", "--token=" + token, "--end"}).AssertSuccessful()
		cp.Get(url).AssertOK().AssertDontSee("First, updated")
		failure := decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", "--token=" + token, "--end", "--json"}).AssertExitCode(1))["error"]
		if failure["code"] != "preview_not_found" {
			t.Errorf("ending twice = %v", failure)
		}
	})
}

func TestThePreviewCommandShowsProblemsAndNewEntries(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		newsContent(t, s)

		// A value its field refuses is listed on its own line, with its path.
		res := s.CommandArgs([]string{"skriveri:entry:preview", "news", "--slug", "brand-new",
			"--data", `{"title": "Brand new", "summary": "Fresh", "blocks": [{"type": "quote", "words": "Kept", "rank": "high"}]}`}).AssertSuccessful()
		lines := strings.Split(strings.TrimSpace(res.Stdout), "\n")
		if len(lines) != 3 || !strings.HasPrefix(lines[0], "/news/brand-new?") || !strings.HasPrefix(lines[2], "blocks.0.rank: ") {
			t.Fatalf("problems output = %q", res.Stdout)
		}
		got := decode[map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", "news", "--slug", "brand-new", "--json",
			"--data", `{"title": "Brand new", "summary": "Fresh", "blocks": [{"type": "quote", "words": "Kept", "rank": "high"}]}`}).AssertSuccessful())
		if got["problems"].(map[string]any)["collection"] != "news" {
			t.Errorf("--json problems = %v", got["problems"])
		}

		// Errors are JSON with --json, and say what to fix.
		s.CommandArgs([]string{"skriveri:entry:preview"}).AssertExitCode(2)
		s.CommandArgs([]string{"skriveri:entry:preview", "news", "--data", `[1]`}).AssertExitCode(2).AssertErrorOutputContains("--data must be a JSON object")
		s.CommandArgs([]string{"skriveri:entry:preview", "news", "--token", "nope", "--end"}).AssertExitCode(1).AssertErrorOutputContains("no preview has this token")
		s.CommandArgs([]string{"skriveri:entry:preview", "news", "--end"}).AssertExitCode(2).AssertErrorOutputContains("give its --token")
		s.CommandArgs([]string{"skriveri:entry:preview", "news", "--token", "nope", "--date", "soon", "--data", `{}`}).AssertExitCode(2)
		failure := decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", "pages", "--json", "--data", `{"title": "Nowhere"}`}).AssertExitCode(1))["error"]
		if failure["code"] != "preview_no_route" {
			t.Errorf("a collection without a route = %v", failure)
		}
		failure = decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", "nope", "--json"}).AssertExitCode(1))["error"]
		if failure["code"] != "collection_not_found" {
			t.Errorf("an unknown collection = %v", failure)
		}
	})
}
