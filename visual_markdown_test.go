package skriveri_test

import (
	"encoding/json"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

const visualSample = "## Visit\n\n**Cellar hours** and *tastings*.\n\n- [Directions](/visit)\n- Reservations\n\n> Welcome"

func TestVisualMarkdownAcrossClients(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		dir := t.TempDir()
		writeConfig(t, dir)
		writeFile(t, dir, "blueprints/blog.yaml", `title: Blog
fields:
  - {handle: title, type: text, required: true}
  - handle: content
    type: markdown
    config: {visual: true, max_length: 150}
`)
		client, cms := newCMS(t, dir, nil, append([]laraveltest.Option{local, mcpOn}, driver...)...)
		s := &site{Client: client, cms: cms, dir: dir}
		e := s.post(t, "visit", "Tour", content.StatusPublished)
		op := func(value string) map[string]any {
			return map[string]any{"op": "set", "path": "content", "value": value}
		}
		patch := func(value string) []string {
			b, err := json.Marshal(op(value))
			if err != nil {
				t.Fatal(err)
			}
			return []string{"skriveri:entry:patch", "--force", e.ID, "--json", "--op", string(b)}
		}
		s.CommandArgs(patch(visualSample)).AssertSuccessful()
		if v := s.dataAt(t, e.ID, "content"); v != visualSample {
			t.Fatal(v)
		}
		_, total, err := cms.SearchEntries(s.ctx(), content.NewQuery("blog").WithFullText(true), "tastings")
		if err != nil || total != 1 {
			t.Fatalf("search count %d: %v", total, err)
		}
		rendered, err := cms.Markdown(visualSample)
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range []string{"<h2>Visit</h2>", "<strong>Cellar hours</strong>", "<em>tastings</em>", `href="/visit"`, "<ul>", "<blockquote>"} {
			if !strings.Contains(string(rendered), tag) {
				t.Errorf("missing %s in %s", tag, rendered)
			}
		}
		current, err := cms.Entry(s.ctx(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		agent := func(value string) bool {
			_, failed := mcpCall(t, s, "patch_entry", map[string]any{"id": e.ID, "if_version": skriveri.EntryVersion(current), "operations": []any{op(value)}})
			return failed
		}
		tooLong := strings.Repeat("a", 151)
		s.CommandArgs(patch(tooLong)).AssertExitCode(1)
		if !agent(tooLong) || s.dataAt(t, e.ID, "content") != visualSample {
			t.Fatal("length limit did not preserve source")
		}
		const updated = visualSample + " back"
		if agent(updated) || s.dataAt(t, e.ID, "content") != updated {
			t.Fatal("agent update lost Markdown")
		}
		snapshot := t.TempDir()
		s.CommandArgs([]string{"skriveri:export", snapshot, "--json"}).AssertSuccessful()
		restored := newSite(t)
		restored.CommandArgs([]string{"skriveri:import", snapshot, "--json"}).AssertSuccessful()
		if v := restored.dataAt(t, e.ID, "content"); v != updated {
			t.Fatalf("restored %q", v)
		}
	})
}

func TestVisualMarkdownContentAPI(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := contentSite(t, false, driver...)
		s.TravelTo(day)
		dated(s, t, "visit", "Tour", "", day, map[string]any{"content": visualSample})
		s.WithHeader("X-Roles", "reader").Get(apiBlog+"/visit").AssertOK().AssertJSONPath("data.fields.content", visualSample)
	})
}
