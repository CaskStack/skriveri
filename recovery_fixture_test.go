package skriveri_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queue"
	"go.laravel.com/routing"
	"go.laravel.com/storage"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// Compiled independently against each release. Use only the public APIs and
// test helpers available in v0.12. Each phase opens a fresh process and pool.
func TestRecoveryFixture(t *testing.T) {
	phase := os.Getenv("SKRIVERI_RECOVERY_PHASE")
	root := os.Getenv("SKRIVERI_RECOVERY_ROOT")
	target := os.Getenv("SKRIVERI_RECOVERY_DATABASE")
	if phase == "" && root == "" && target == "" {
		t.Skip("run with the recovery harness")
	}
	if !filepath.IsAbs(root) || (phase != "seed" && phase != "verify" && phase != "upgrade" && phase != "reopen") {
		t.Fatal("need an absolute recovery root and seed, verify, upgrade or reopen")
	}
	driver, url := "database", target
	switch target {
	case "flatfile", "sqlite":
		if target == "flatfile" {
			driver = "flatfile"
		}
		url = "sqlite://" + filepath.Join(root, "app.sqlite")
	default:
		if !strings.HasPrefix(target, "postgres://") && !strings.HasPrefix(target, "mysql://") && !strings.HasPrefix(target, "mariadb://") {
			t.Fatal("expected a dedicated recovery database")
		}
	}
	dir := filepath.Join(root, "content")
	if phase == "seed" {
		recoveryCheck(t, os.Mkdir(dir, 0700))
		recoveryConfig(t, dir)
	}
	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Views:    fstest.MapFS{"pages/show.html": {Data: []byte(`{{.Entry.Title}} {{.Entry.URL}}`)}},
		Routes:   laravel.Routes{Web: func(r *routing.Router, _ *config.Config) { cms.Routes(r) }},
	}, withSQLite, withServerDrivers, laraveltest.Env(map[string]string{
		"DATABASE_URL": url, "QUEUE_CONNECTION": "database", "MAIL_MAILER": "log",
		"SKRIVERI_DRIVER": driver, "SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false", "SKRIVERI_REDIRECTS_ENABLED": "true",
		"SKRIVERI_REVISIONS_PATH": filepath.Join(root, "revisions"), "SKRIVERI_SUBMISSIONS_PATH": filepath.Join(root, "submissions"),
		"SKRIVERI_FORMS_UPLOADS_PATH": "uploads",
	}), laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		o.Config.Filesystems.Disks["local"] = config.LocalDisk{Root: filepath.Join(root, "private")}
		o.Config.Filesystems.Disks["public"] = config.LocalDisk{Root: filepath.Join(root, "public"), Public: true, Mount: "/storage"}
	}))
	s := &site{Client: client, cms: cms, dir: dir}
	// The two instants are both 01:30 in Los Angeles, one hour apart.
	now := time.Date(2026, 11, 1, 8, 30, 0, 0, time.UTC).Local()
	due := now.Add(time.Hour)
	s.TravelTo(now)
	ctx := s.ctx()
	if phase == "reopen" {
		// Do not migrate, reindex or run a worker on startup. Check the
		// candidate's durable writes before anything can repair them.
		s.TravelTo(due.Add(time.Minute))
		recoveryReopen(t, s)
		t.Log("recovery phase reopen passed")
		return
	}
	if (phase == "seed" || phase == "upgrade") && driver == "database" {
		s.Command("migrate --force").AssertSuccessful()
	}
	if phase == "seed" {
		recoveryCheck(t, queue.CreateTables(ctx))
		recoverySeed(t, s, due)
	}
	if phase == "upgrade" {
		_, err := cms.ReindexSearch(ctx, "pages")
		recoveryCheck(t, err)
	}
	recoveryManifest(t, s, root, phase, due)
	if r, err := cms.FormRestriction(ctx, "apply", false); err != nil || r != nil {
		t.Fatalf("application should be open at %v: %v %v", now, r, err)
	}
	s.Get("/pages/guide/start").AssertOK().AssertSee("Welcome").AssertSee("/pages/guide/start").AssertDontSee("Scheduled")
	s.Get("/pages/private").AssertNotFound()
	s.WithoutRedirects().Get("/pages/old").AssertStatus(301).AssertHeader("Location", "/pages/guide/start")
	hits, n, err := cms.SearchEntries(ctx, content.EntryQuery{Collection: "pages"}, "lighthouse")
	recoveryCheck(t, err)
	if n != 1 || len(hits) != 1 || hits[0].Slug != "start" {
		t.Fatalf("block search: %v", hits)
	}
	if phase == "upgrade" {
		// The old submission must count toward the limit on the migrated site.
		// Exercise the new write path before the form closes.
		_, err := cms.SubmitForm(ctx, "apply", skriveri.FormInput{Data: map[string]any{"name": "Grace"}})
		recoveryCheck(t, err)
		_, err = cms.SubmitForm(ctx, "apply", skriveri.FormInput{Data: map[string]any{"name": "Lin"}})
		var full *skriveri.FormRestrictedError
		if !errors.As(err, &full) || full.Code() != skriveri.CodeFormLimitReached {
			t.Fatalf("expected the migrated form to be full: %v", err)
		}
		for i, want := range []int{0, 1, 0} {
			if i == 1 {
				s.TravelTo(due)
			}
			got, err := cms.PublishDue(ctx)
			recoveryCheck(t, err)
			if got != want {
				t.Fatalf("publish tick %d: got %d, want %d", i, got, want)
			}
		}
		s.Get("/pages/guide/start").AssertOK().AssertSee("Scheduled")
		s.Get("/pages/private").AssertNotFound()
		draft, err := cms.EntryBySlug(ctx, "pages", "private")
		recoveryCheck(t, err)
		draft.Data["title"] = "Still private"
		s.save(t, draft)
		if r, err := cms.FormRestriction(ctx, "apply", false); err != nil || r == nil || r.Code() != skriveri.CodeFormClosed {
			t.Fatalf("application should be closed at %v: %v %v", due, r, err)
		}
		_, err = cms.SubmitForm(ctx, "apply", skriveri.FormInput{Data: map[string]any{"name": "Grace"}})
		var refusal *skriveri.FormRestrictedError
		if !errors.As(err, &refusal) || refusal.Code() != skriveri.CodeFormClosed {
			t.Fatalf("late submission: %v", err)
		}
		s.Get("/pages/private").AssertNotFound()
	}
	t.Logf("recovery phase %s passed", phase)
}

// recoveryReopen runs in a new process after both the original upgrade
// and the upgrade of the restored backup.
func recoveryReopen(t *testing.T, s *site) {
	t.Helper()
	c, ctx := s.cms, s.ctx()
	s.Get("/pages/guide/start").AssertOK().AssertSee("Scheduled").AssertDontSee("Welcome")
	s.Get("/pages/private").AssertNotFound()
	draft, err := c.EntryBySlug(ctx, "pages", "private")
	recoveryCheck(t, err)
	if draft == nil || draft.Data["title"] != "Still private" {
		t.Fatal("draft edit did not survive restart")
	}
	hits, n, err := c.SearchEntries(ctx, content.EntryQuery{Collection: "pages"}, "lighthouse")
	recoveryCheck(t, err)
	if n != 1 || len(hits) != 1 || hits[0].Slug != "start" {
		t.Fatal("expected the published page in the search index after restart")
	}
	subs, n, err := c.Submissions(ctx, "apply", skriveri.SubmissionFilter{})
	recoveryCheck(t, err)
	if n != 2 || len(subs) != 2 {
		t.Fatalf("expected two submissions after restart, got %d", n)
	}
	want := map[string]bool{"Ada": true, "Grace": true}
	for _, sub := range subs {
		name, _ := sub.Data["name"].(string)
		if !want[name] || sub.FinalizedAt == nil {
			t.Fatalf("unexpected or unfinished submission %q", name)
		}
		delete(want, name)
	}
	var jobs int
	recoveryCheck(t, db.From(ctx).QueryRowContext(ctx, "select count(*) from jobs").Scan(&jobs))
	if jobs != 2 {
		t.Fatalf("expected two queued notifications after restart, got %d", jobs)
	}
	published, err := c.PublishDue(ctx)
	recoveryCheck(t, err)
	if published != 0 {
		t.Fatalf("published %d updates again after restart", published)
	}
}

func recoveryCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func recoveryConfig(t *testing.T, dir string) {
	for _, name := range []string{"globals/redirects.yaml", "blueprints/redirects.yaml", "fieldsets/seo.yaml"} {
		data, err := os.ReadFile(filepath.Join("docs/examples/seo-redirects", name))
		recoveryCheck(t, err)
		writeFile(t, dir, name, string(data))
	}
	writeFile(t, dir, "collections/pages.yaml", "title: Pages\ntree: true\nroute: /pages/{slug}\nrevisions: true\n")
	writeFile(t, dir, "taxonomies/tags.yaml", "title: Tags\n")
	writeFile(t, dir, "blueprints/pages.yaml", `imports: [seo]
fields:
  - {handle: title, type: text}
  - {handle: topics, type: terms, config: {taxonomy: tags}}
  - handle: blocks
    type: replicator
    sets:
      - handle: text
        fields:
          - {handle: body, type: markdown}
`)
	writeFile(t, dir, "forms/apply.yaml", uploadYAML+`access:
  limit: 2
  close_at: 2026-11-01T01:30:00-08:00
connections:
  email:
    - id: ops
      to: [ops@example.invalid]
      subject: Application
      body: New application
`)
}

func recoverySeed(t *testing.T, s *site, due time.Time) {
	c, ctx := s.cms, s.ctx()
	var img bytes.Buffer
	recoveryCheck(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	_, err := c.StoreAsset(ctx, "", "guide.png", &img)
	recoveryCheck(t, err)
	_, err = c.SaveTerm(ctx, &content.Term{Taxonomy: "tags", Slug: "coast", Title: "Coast"})
	recoveryCheck(t, err)
	parent := s.save(t, &content.Entry{Collection: "pages", Slug: "guide", Status: content.StatusPublished, Data: map[string]any{"title": "Guide"}})
	child := s.save(t, &content.Entry{Collection: "pages", Slug: "start", Status: content.StatusPublished, Data: map[string]any{
		"title": "Welcome", "topics": []any{"coast"}, "seo": map[string]any{"title": "Visit", "image": []any{"guide.png"}},
		"blocks": []any{map[string]any{"type": "text", "body": "Find the lighthouse"}},
	}})
	s.save(t, &content.Entry{Collection: "pages", Slug: "private", Status: content.StatusDraft, Data: map[string]any{"title": "Unreleased"}})
	recoveryCheck(t, c.MovePage(ctx, "pages", child.ID, parent.ID, 0))
	_, err = c.SaveGlobal(ctx, "redirects", map[string]any{"rules": []any{redirectRow("/pages/old", "/pages/guide/start", "301")}})
	recoveryCheck(t, err)
	draft := child.Clone()
	draft.Data["title"] = "Scheduled"
	_, err = c.SaveWorkingCopy(ctx, draft, c.WorkingCopyBase(child), due)
	recoveryCheck(t, err)
	_, err = c.SubmitForm(ctx, "apply", skriveri.FormInput{Data: map[string]any{"name": "Ada"}, Files: map[string][]skriveri.FormFile{"cv": {formFile("cv.txt", "private application")}}})
	recoveryCheck(t, err)
}

func recoveryManifest(t *testing.T, s *site, root, phase string, due time.Time) {
	c, ctx := s.cms, s.ctx()
	entries, err := c.Entries(ctx, content.EntryQuery{Collection: "pages"})
	recoveryCheck(t, err)
	if len(entries) != 3 {
		t.Fatal("expected three pages")
	}
	child, err := c.EntryBySlug(ctx, "pages", "start")
	recoveryCheck(t, err)
	tree, err := c.PageTree(ctx, "pages")
	recoveryCheck(t, err)
	term, err := c.Term(ctx, "tags", "coast")
	recoveryCheck(t, err)
	redirects, err := c.Global(ctx, "redirects")
	recoveryCheck(t, err)
	history, n, err := c.Revisions(ctx, content.EntrySubject("pages", child.ID), skriveri.RevisionOptions{Limit: 10})
	recoveryCheck(t, err)
	if n != 1 {
		t.Fatalf("expected one revision, got %d", n)
	}
	copy, err := c.WorkingCopy(ctx, child.ID)
	recoveryCheck(t, err)
	if copy == nil || !copy.PublishAt.Equal(due) {
		t.Fatal("missing scheduled update")
	}
	subs, n, err := c.Submissions(ctx, "apply", skriveri.SubmissionFilter{})
	recoveryCheck(t, err)
	if n != 1 || len(subs) != 1 {
		t.Fatal("expected one application")
	}
	private := storage.From(ctx).Disk("local")
	path := "uploads/apply/" + subs[0].ID + "/1-cv.txt"
	upload, err := private.Get(ctx, path)
	recoveryCheck(t, err)
	if _, err = private.URL(ctx, path); err == nil || string(upload) != "private application" {
		t.Fatal("expected intact private upload")
	}
	s.Get("/storage/" + path).AssertNotFound()
	media, err := storage.From(ctx).Disk("public").Get(ctx, "assets/guide.png")
	recoveryCheck(t, err)
	var payload string
	var count int
	recoveryCheck(t, db.From(ctx).QueryRowContext(ctx, "select count(*) from jobs").Scan(&count))
	recoveryCheck(t, db.From(ctx).QueryRowContext(ctx, "select payload from jobs").Scan(&payload))
	if count != 1 || !strings.Contains(payload, subs[0].ID) {
		t.Fatal("expected one pending form notification")
	}
	manifest, err := json.MarshalIndent(map[string]any{
		"url": "/pages/guide/start", "pages": entries, "tree": tree, "term": term, "redirects": redirects.Data, "history": history,
		"scheduled": copy, "submission": subs[0], "private_sha256": fmt.Sprintf("%x", sha256.Sum256(upload)),
		"image_sha256": fmt.Sprintf("%x", sha256.Sum256(media)), "notification_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(payload))),
	}, "", "  ")
	recoveryCheck(t, err)
	file := filepath.Join(root, "manifest.json")
	if phase == "seed" {
		recoveryCheck(t, os.WriteFile(file, manifest, 0600))
	} else {
		expected, err := os.ReadFile(file)
		recoveryCheck(t, err)
		if !bytes.Equal(manifest, expected) {
			t.Fatalf("manifest mismatch, got %s, expected %s", manifest, expected)
		}
	}
	if !subs[0].CreatedAt.Equal(due.Add(-time.Hour)) {
		t.Fatalf("wrong submission timestamp %v", subs[0].CreatedAt)
	}
	t.Logf("recovered submission %s at %s, manifest SHA256 %x", subs[0].ID, subs[0].CreatedAt.Format(time.RFC3339), sha256.Sum256(manifest))
}
