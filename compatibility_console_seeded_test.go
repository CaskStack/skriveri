package skriveri_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// consoleStep is one invocation of the seeded console contract: a command
// with valid arguments, run against content of every kind. {name}
// placeholders in args stand for IDs the fixture generates; the pin's key
// keeps the placeholder, so it holds across runs. set keeps a value of the
// output for later steps.
type consoleStep struct {
	args []string
	set  func(out map[string]any, vars map[string]string)
	// prep changes the fixture before the step runs.
	prep func(t *testing.T, f *consoleFixture)
	// random names the shape prefixes below which a step prints made-up
	// values: their keys vary from run to run, so they are not pinned.
	random []string
}

// consoleSteps lists, for every command, a call with valid arguments and,
// where the command has one, the not_found or validation error it
// documents. Reads come first and deletions last, so every read finds what
// it prints. TestConsoleContractCoversEveryCommand fails for a command with
// no step here.
func consoleSteps() []consoleStep {
	step := func(args ...string) consoleStep { return consoleStep{args: args} }
	random := func(st consoleStep, prefixes ...string) consoleStep {
		st.random = prefixes

		return st
	}
	keep := func(name, key string, args ...string) consoleStep {
		return consoleStep{args: args, set: func(out map[string]any, vars map[string]string) {
			if v, ok := out[key].(string); ok {
				vars[name] = v
			}
		}}
	}

	return []consoleStep{
		step("skriveri:collections"),
		step("skriveri:entries", "blog"),
		step("skriveri:entries", "blog", "--with-total", "--limit=1"),
		step("skriveri:entries", "news"),
		step("skriveri:entry", "{hello}"),
		step("skriveri:entry", "blog", "hello"),
		step("skriveri:entry", "blog", "nope"),
		step("skriveri:entries:deleted", "blog"),
		step("skriveri:schema", "blog"),
		step("skriveri:schema", "news"),
		step("skriveri:revisions", "blog", "hello"),
		step("skriveri:revisions", "--global=site"),
		step("skriveri:revisions", "blog", "nope"),
		step("skriveri:revision", "{rev}"),
		step("skriveri:revision", "{rev}", "--diff"),
		step("skriveri:revision", "01J00000000000000000000000"),
		step("skriveri:globals"),
		step("skriveri:global", "site"),
		step("skriveri:global", "nope"),
		step("skriveri:taxonomies"),
		step("skriveri:terms", "tags"),
		step("skriveri:terms", "nope"),
		step("skriveri:tree", "guides"),
		keep("struct-version", "version", "skriveri:structure"),
		step("skriveri:structure:save", "--version={struct-version}", "--definition", `{"kind":"fieldset","handle":"seo","title":"SEO","fields":[{"handle":"summary","type":"text"}]}`),
		step("skriveri:structure:save", "--create", "--version={struct-version}", "--definition", `{"kind":"fieldset","handle":"seo","title":"SEO","fields":[{"handle":"summary","type":"text"}]}`),
		step("skriveri:forms"),
		step("skriveri:form", "contact"),
		step("skriveri:form", "nope"),
		step("skriveri:form:fieldtypes"),
		step("skriveri:submissions", "contact"),
		step("skriveri:submission", "contact", "{sub}"),
		step("skriveri:submissions:export", "contact", "--format=json"),
		step("skriveri:navigations"),
		step("skriveri:navigation", "main"),
		step("skriveri:navigation", "nope"),
		step("skriveri:assets"),
		step("skriveri:asset:references", "cover.png"),
		{args: []string{"skriveri:doctor"}, prep: func(t *testing.T, f *consoleFixture) {
			// Unreadable content, which also stops edits to definitions: so
			// it is written now, after skriveri:structure:save.
			writeFile(t, f.dir, "collections/blog/broken.md", "---\nid: nope\n---\n")
			reloadStore(t, f.site)
		}},
		step("skriveri:working-copy", "{hello}"),
		step("skriveri:entry:preview", "{hello}", "--data", `{"title": "Preview"}`),

		// Writes.
		step("skriveri:entry:create", "blog", "--data", `{"title": "Created"}`, "--slug=created"),
		step("skriveri:entry:create", "blog", "--data", `{"title": "No slug"}`, "--slug=hello"),
		step("skriveri:entry:update", "blog", "created", "--force", "--data", `{"title": "Updated"}`),
		step("skriveri:entry:patch", "blog", "created", "--force", "--op", `{"op": "set", "path": "title", "value": "Patched"}`),
		step("skriveri:global:set", "site", "site_name", "Mine", "--force"),
		step("skriveri:global:patch", "site", "--force", "--op", `{"op": "set", "path": "site_name", "value": "Patched"}`),
		step("skriveri:navigation:save", "main", "--title=Main", "--items", `[{"url": "/about", "label": "About", "children": [{"url": "/team", "label": "Team"}]}]`),
		step("skriveri:term:rename", "tags", "go", "golang"),
		step("skriveri:revision:restore", "{rev}"),
		step("skriveri:revisions:prune", "--keep=1"),
		step("skriveri:publish-due"),
		step("skriveri:search:reindex"),
		step("skriveri:asset:add", "--to=docs", "{asset-src}"),
		step("skriveri:asset:folder:create", "photos"),
		step("skriveri:asset:metadata", "cover.png", "--alt=Cover", "--caption=Book"),
		step("skriveri:asset:variant", "cover.png", "--width=5"),
		step("skriveri:asset:move", "cover.png", "--to=book.png"),
		step("skriveri:asset:folder:delete", "photos"),
		step("skriveri:page:move", "guides", "{guide-b}", "--parent={guide-a}", "--index=0"),
		step("skriveri:tree:save", "guides", "--items=[]"),
		keep("wc-version", "version", "skriveri:working-copy", "{hello}"),
		step("skriveri:working-copy:save", "{hello}", "--version={wc-version}", "--slug=proposal"),
		keep("wc-version", "version", "skriveri:working-copy", "{hello}"),
		step("skriveri:working-copy:discard", "{hello}", "--version={wc-version}"),
		keep("wc-version", "version", "skriveri:working-copy", "{hello}"),
		step("skriveri:working-copy:save", "{hello}", "--version={wc-version}", "--slug=next"),
		keep("wc-version", "version", "skriveri:working-copy", "{hello}"),
		step("skriveri:working-copy:publish", "{hello}", "--version={wc-version}"),
		step("skriveri:form:submit", "contact", "name=Bo", "email=bo@example.com", "message=Yo"),
		random(step("skriveri:submissions:fake", "contact", "--count=2"), "submissions[].data."),
		step("skriveri:submissions:fake", "contact", "--delete"),
		step("skriveri:submission:redeliver", "contact", "{sub}"),
		step("skriveri:submission:redeliver", "contact", "{sub-down}"),
		step("skriveri:submission:spam", "contact", "{sub}"),
		step("skriveri:submissions:prune", "contact"),
		step("skriveri:make:collection", "recipes"),
		step("skriveri:make:taxonomy", "topics"),
		step("skriveri:make:global", "footer2"),
		step("skriveri:make:form", "quote", "--to=hello@example.com"),
		step("skriveri:export", "{export-dir}"),
		step("skriveri:import", "{export-dir}", "--dry-run"),

		// Deletions.
		step("skriveri:entry:delete", "blog", "created"),
		step("skriveri:asset:delete", "docs/seed.png"),
		step("skriveri:navigation:delete", "main", "--yes"),
		step("skriveri:submission:delete", "contact", "{sub}"),
		step("skriveri:form:delete", "quote"),
	}
}

type consoleFixture struct {
	*site
	vars map[string]string
}

// newConsoleFixture builds a site holding one of everything a command
// prints: published, draft and deleted entries with revisions, a tree
// collection, terms, global sets, a form with a submission, a navigation,
// an asset, a working copy and a problem for the doctor to find.
func newConsoleFixture(t *testing.T) *consoleFixture {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeTaxonomyConfig(t, dir)
	writeGlobals(t, dir)
	writeRevisionsOn(t, dir, nil)
	if err := content.SaveCollection(filepath.Join(dir, "collections", "guides.yaml"), &content.Collection{Handle: "guides", Title: "Guides", Blueprint: "page", Tree: true, Route: "/guides/{slug}"}); err != nil {
		t.Fatal(err)
	}
	fake := newFakeConnector("fake")
	env := laraveltest.Env(map[string]string{
		"SKRIVERI_SUBMISSIONS_PATH": filepath.Join(t.TempDir(), "submissions"),
		"SKRIVERI_REVISIONS_PATH":   filepath.Join(t.TempDir(), "revisions"),
		// A cache a command may start a preview in: the failover store
		// holds one memory store, which a web server of the test shares.
		"CACHE_STORE":           "failover",
		"CACHE_FAILOVER_STORES": "memory",
	})
	client, cms := newExtendedCMS(t, dir, nil, func(cfg *skriveri.Config) {
		cfg.FormConnectors = []skriveri.FormConnector{fake}
	}, local, env, laraveltest.FakeDisk("public"), mcpOn)
	f := &consoleFixture{site: &site{Client: client, cms: cms, dir: dir}, vars: map[string]string{}}

	hello := f.save(t, &content.Entry{Collection: "blog", Slug: "hello", Status: content.StatusPublished, Date: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), Data: map[string]any{"title": "Hello", "topics": []any{"go"}}})
	hello.Data["title"] = "Hello again"
	hello = f.save(t, hello)
	f.vars["hello"] = hello.ID
	f.post(t, "draft", "Draft", content.StatusDraft)
	gone := f.post(t, "gone", "Gone", content.StatusPublished)
	if err := cms.DeleteEntry(f.ctx(), gone.ID); err != nil {
		t.Fatal(err)
	}
	a := f.save(t, &content.Entry{Collection: "guides", Slug: "a", Status: content.StatusPublished, Data: map[string]any{"title": "A"}})
	b := f.save(t, &content.Entry{Collection: "guides", Slug: "b", Status: content.StatusPublished, Data: map[string]any{"title": "B"}})
	f.vars["guide-a"], f.vars["guide-b"] = a.ID, b.ID
	if _, err := cms.SaveGlobal(f.ctx(), "site", map[string]any{"site_name": "Skriveri"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cms.SaveGlobal(f.ctx(), "site", map[string]any{"site_name": "Skriveri Two"}); err != nil {
		t.Fatal(err)
	}
	revs, _, err := cms.Revisions(f.ctx(), content.RevisionSubject{Kind: content.SubjectEntry, Handle: "blog", Entry: hello.ID}, skriveri.RevisionOptions{})
	if err != nil || len(revs) == 0 {
		t.Fatalf("revisions: %v %v", revs, err)
	}
	f.vars["rev"] = revs[len(revs)-1].ID
	if err := cms.SaveForm(f.ctx(), parseForm(t, "contact", contactYAML), true); err != nil {
		t.Fatal(err)
	}
	sub, err := cms.SubmitForm(f.ctx(), "contact", validContact())
	if err != nil {
		t.Fatal(err)
	}
	f.vars["sub"] = sub.ID
	// A submission whose connection was down, for skriveri:submission:redeliver.
	fake.fail = errors.New("down")
	down, err := cms.SubmitForm(f.ctx(), "contact", validContact())
	fake.fail = nil
	if err != nil {
		t.Fatal(err)
	}
	f.vars["sub-down"] = down.ID
	if err := cms.SaveNavigation(f.ctx(), &content.Navigation{Handle: "main", Title: "Main", Items: []content.NavigationItem{{URL: "/", Label: "Home"}}}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 10, 8))); err != nil {
		t.Fatal(err)
	}
	if _, err := cms.StoreAsset(f.ctx(), "docs/2024", "menu.png", bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatal(err)
	}
	if _, err := cms.StoreAsset(f.ctx(), "", "cover.png", bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatal(err)
	}
	f.vars["asset-src"] = filepath.Join(t.TempDir(), "seed.png")
	if err := os.WriteFile(f.vars["asset-src"], buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	f.vars["export-dir"] = filepath.Join(t.TempDir(), "export")
	return f
}

// run substitutes the placeholders in args.
func (f *consoleFixture) run(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		for k, v := range f.vars {
			a = strings.ReplaceAll(a, "{"+k+"}", v)
		}
		out[i] = a
	}

	return out
}

// TestConsoleContractWithContent pins the --json output of each command run
// with valid arguments against content of every kind, and of the errors a
// command documents: its success shape, and its not_found or validation
// error. The bare runs of TestConsoleContract pin only what a command
// prints without arguments. Record with SKRIVERI_TEST_RECORD_WIRE=1.
func TestConsoleContractWithContent(t *testing.T) {
	f := newConsoleFixture(t)
	got := map[string]consolePin{}
	for _, st := range consoleSteps() {
		if st.prep != nil {
			st.prep(t, f)
		}
		args := append(f.run(st.args), "--json")
		key := strings.Join(append(append([]string{}, st.args...), "--json"), " ")
		res := f.CommandArgs(args)
		out, ok := pinOf(t, key, res.Code, res.Stdout, got)
		if !ok {
			continue
		}
		if len(st.random) > 0 {
			pin := got[key]
			pin.Shape = slices.DeleteFunc(pin.Shape, func(s string) bool {
				return slices.ContainsFunc(st.random, func(p string) bool { return strings.HasPrefix(s, p) })
			})
			got[key] = pin
		}
		if st.set != nil {
			if obj, ok := out.(map[string]any); ok {
				st.set(obj, f.vars)
			}
		}
	}
	// A list that printed no element pins nothing about the elements.
	for _, line := range []string{"skriveri:doctor", "skriveri:forms", "skriveri:globals", "skriveri:navigations", "skriveri:taxonomies", "skriveri:collections"} {
		if pin, ok := got[line+" --json"]; !ok || !slices.Contains(pin.Shape, "[]:object") {
			t.Errorf("%s printed no elements, so its element shape is not pinned: seed the fixture with one", line)
		}
	}
	compareConsolePins(t, "scripts/compat-wire/console_seeded.json", got)
}

// TestConsoleContractCoversEveryCommand checks that every command has a
// step with valid arguments, so a new command cannot pin only its bare
// error.
func TestConsoleContractCoversEveryCommand(t *testing.T) {
	s := newSite(t)
	have := map[string]bool{}
	for _, st := range consoleSteps() {
		have[st.args[0]] = true
	}
	for _, name := range skriveri.CommandNames(s.cms) {
		if !have[name] {
			t.Errorf("%s has no step in consoleSteps: add one with valid arguments", name)
		}
	}
}
