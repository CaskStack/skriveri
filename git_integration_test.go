package skriveri_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
)

// gitSite keeps the content directory beside application files and runtime
// storage in a disposable checkout. Only the editor's files belong in a commit.
func gitSite(t *testing.T, enabled bool) (*site, func(...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git integration requires git")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "content")
	writeConfig(t, dir)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", "content")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "commit", "-qm", "Initial content")
	writeFile(t, root, "notes.txt", "Staged by the developer")
	git("add", "notes.txt")
	writeFile(t, dir, "notes.txt", "Untracked content")

	env := map[string]string{"SKRIVERI_REVISIONS_PATH": filepath.Join(root, "storage", "revisions")}
	if enabled {
		env["SKRIVERI_GIT_ENABLED"] = "true"
	}
	client, cms := newExtendedCMS(t, dir, []skriveri.Extension{testRoles}, func(cfg *skriveri.Config) {
		cfg.User = func(*web.Request) (skriveri.User, error) {
			return skriveri.User{ID: "u1", Name: "Ada Lovelace", Email: "ada@example.com"}, nil
		}
	}, local, mcpOn, laraveltest.Env(env), laraveltest.FakeDisk("public"))

	return &site{Client: client, cms: cms, dir: dir}, git
}

func TestGitIsOffByDefault(t *testing.T) {
	t.Parallel()
	s, git := gitSite(t, false)
	head := git("rev-parse", "HEAD")
	s.with("super").PostJSON("/cp/collections/blog", payload("story", "published", nil, map[string]any{"title": "Original"})).AssertOK()
	if git("rev-parse", "HEAD") != head || git("diff", "--cached", "--name-only") != "notes.txt" {
		t.Fatal("default save changed Git history or staging")
	}
}

func TestGitPanelAgentAndConsole(t *testing.T) {
	t.Parallel()
	s, git := gitSite(t, true)
	head := git("rev-parse", "HEAD")
	check := func(author, paths string) {
		t.Helper()
		if got := git("rev-list", "--count", head+"..HEAD"); got != "1" {
			t.Fatalf("got %s commits, want one by %s", got, author)
		}
		if got := git("log", "-1", "--format=%an"); got != author {
			t.Fatalf("author = %q, want %q", got, author)
		}
		if got := git("diff", "--no-renames", "--name-only", head, "HEAD"); got != paths {
			t.Fatalf("committed paths = %q, want %q", got, paths)
		}
		if got := git("diff", "--cached", "--name-only"); got != "notes.txt" {
			t.Fatalf("staged files changed: %q", got)
		}
		head = git("rev-parse", "HEAD")
	}

	const story = "content/collections/blog/story.md"
	const renamed = "content/collections/blog/new-story.md"
	body := payload("story", "published", nil, map[string]any{"title": "Original"})
	s.with("editor").PostJSON("/cp/collections/blog", body).AssertForbidden()
	if git("rev-parse", "HEAD") != head {
		t.Fatal("denied write created a commit")
	}
	s.with("super").PostJSON("/cp/collections/blog", body).AssertOK()
	check("Ada Lovelace", story)
	if got := git("log", "-1", "--format=%ae"); got != "ada@example.com" {
		t.Fatalf("panel author email = %q", got)
	}

	entry, err := s.cms.EntryBySlug(s.ctx(), "blog", "story")
	if err != nil {
		t.Fatal(err)
	}
	if out, failed := mcpCall(t, s, "update_entry", map[string]any{"if_version": skriveri.EntryVersion(entry), "id": entry.ID, "data": map[string]any{"title": "Agent"}}); failed {
		t.Fatalf("update_entry: %v", out)
	}
	check("MCP", story)
	s.CommandArgs([]string{"skriveri:entry:patch", "--force", entry.ID, "--op", `{"op":"set","path":"title","value":"Console"}`}).AssertSuccessful()
	check("console", story)

	edit := "/cp/collections/blog/" + entry.ID
	draft := edit + "/working-copy"
	panel := s.with("super")
	body = payload("new-story", "published", nil, map[string]any{"title": "Private proposal"})
	body["version"] = panel.Get(edit).AssertOK().Prop[string]("working_copy.version")
	panel.PostJSON(draft, body).AssertRedirect(edit)
	if git("rev-parse", "HEAD") != head || strings.Contains(git("show", "HEAD:"+story), "Private proposal") {
		t.Fatal("saving an unpublished working copy changed history")
	}
	version := panel.Get(edit).AssertOK().Prop[string]("working_copy.version")
	panel.PostJSON(draft+"/publish", map[string]any{"version": version}).AssertRedirect(edit)
	check("Ada Lovelace", renamed+"\n"+story)
	if !strings.Contains(git("show", "HEAD:"+renamed), "Private proposal") {
		t.Fatal("published content missing from Git")
	}
	if out, failed := mcpCall(t, s, "delete_entry", map[string]any{"id": entry.ID}); failed {
		t.Fatalf("delete_entry: %v", out)
	}
	check("MCP", renamed)
}

// A Git failure follows a successful write. Retrying the save could
// duplicate an entry, so the panel must report success and doctor must
// explain what happened even after the other Git process released its lock.
func TestGitCommitFailurePreservesContent(t *testing.T) {
	t.Parallel()
	s, git := gitSite(t, true)
	head := git("rev-parse", "HEAD")
	root := filepath.Dir(s.dir)
	writeFile(t, root, ".git/index.lock", "busy")
	panel := asInertia(s.with("super"))
	panel.PostJSON("/cp/collections/blog", payload("story", "published", nil, map[string]any{"title": "Original"})).AssertOK().
		AssertFlash("success", "Entry created.").
		AssertFlash("error", "Content saved, but Git reported an error. Ask an administrator to check the commit. Do not repeat the save.")
	if err := os.Remove(filepath.Join(root, ".git", "index.lock")); err != nil {
		t.Fatal(err)
	}
	if git("rev-parse", "HEAD") != head || git("diff", "--cached", "--name-only") != "notes.txt" {
		t.Fatal("failed commit changed Git history or staging")
	}
	reloadStore(t, s)
	entry, err := s.cms.EntryBySlug(s.ctx(), "blog", "story")
	if err != nil || entry.Data["title"] != "Original" {
		t.Fatalf("saved entry = %v, %v", entry, err)
	}
	// Recover the missing commit without submitting the form a second time.
	const story = "content/collections/blog/story.md"
	git("add", "--", story)
	git("-c", "user.name=Operator", "-c", "user.email=ops@example.test", "commit", "--only", "-qm", "Recover story", "--", story)
	if git("rev-list", "--count", head+"..HEAD") != "1" || git("diff", "--name-only", head, "HEAD") != story || git("diff", "--cached", "--name-only") != "notes.txt" {
		t.Fatal("recovery did not isolate the missing commit")
	}
	reloadStore(t, s)
	recovered, err := s.cms.EntryBySlug(s.ctx(), "blog", "story")
	if err != nil || skriveri.EntryVersion(entry) != skriveri.EntryVersion(recovered) {
		t.Fatalf("recovery changed the saved entry: %v, %v", recovered, err)
	}
	panel.Get("/cp/collections/blog/" + entry.ID).AssertOK().AssertFlashMissing("error")
	problems := s.cms.Problems(s.ctx())
	for _, p := range problems {
		if p.Kind == skriveri.ProblemWarning && strings.Contains(p.Message, "content saved but Git commit failed") && filepath.Base(p.Path) == "story.md" && strings.Contains(p.Message, "story.md") && strings.Contains(p.Message, "without repeating the save") {
			return
		}
	}
	t.Fatalf("missing warning about the uncommitted file: %v", problems)
}
