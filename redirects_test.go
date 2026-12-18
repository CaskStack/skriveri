package skriveri_test

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func redirectSite(t *testing.T, enabled bool, with ...laraveltest.Option) *site {
	t.Helper()
	dir := t.TempDir()
	writeConfig(t, dir)
	for _, path := range []string{"globals/redirects.yaml", "blueprints/redirects.yaml"} {
		data, err := os.ReadFile(filepath.Join("docs/examples/seo-redirects", path))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir, path, string(data))
	}
	cms := skriveri.New()
	t.Cleanup(func() { _ = cms.Close() })
	with = append(with, laraveltest.Env(map[string]string{
		"SKRIVERI_CONTENT_PATH": dir, "SKRIVERI_WATCH": "false",
		"SKRIVERI_REVISIONS_PATH":    filepath.Join(t.TempDir(), "revisions"),
		"SKRIVERI_REDIRECTS_ENABLED": strconv.FormatBool(enabled),
	}))
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{cms},
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			public := route.Middleware(cms.RedirectMiddleware())
			cms.Routes(route)
			handle := func(*web.Request) *web.Response { return web.Text("kept") }
			public.Get("/old", handle)
			public.Post("/old", handle)
			route.Get("/untouched", handle)
		}},
	}, with...)
	return &site{Client: client, cms: cms, dir: dir}
}

func redirectRow(from, to, status string) map[string]any {
	return map[string]any{"from": from, "to": to, "status": status}
}

func TestRedirectRoutes(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := redirectSite(t, true, driver...)
		api := s.WithoutRedirects()
		api.Get("/old").AssertOK()
		_, err := s.cms.SaveGlobal(s.ctx(), "redirects", map[string]any{"rules": []any{
			redirectRow("/old", "/", "302"),
			redirectRow("/blog/old", "/blog/new", "301"),
			redirectRow("/untouched", "/", "301"),
		}})
		if err != nil {
			t.Fatal(err)
		}
		api.Get("/blog/old?key=private").AssertStatus(301).AssertHeader("Location", "/blog/new").AssertHeader("Cache-Control", "no-store")
		api.Head("/old").AssertStatus(302).AssertHeader("Location", "/")
		api.Get("/old?skriveri_preview=abc").AssertOK()
		api.Post("/old", nil).AssertOK()
		api.Get("/untouched").AssertOK()
		api.Get("/blog/older").AssertNotFound()
		if _, err := s.cms.SaveGlobal(s.ctx(), "redirects", nil); err != nil {
			t.Fatal(err)
		}
		api.Get("/old").AssertOK()
	})
}

func TestRedirectValidation(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := redirectSite(t, true, driver...)
		c, ctx := s.cms, s.ctx()
		check := func(err error, field string) {
			t.Helper()
			var invalid *content.ValidationError
			if !errors.As(err, &invalid) || invalid.Global != "redirects" || len(invalid.Errors) == 0 || invalid.Errors[0].Field != field {
				t.Fatalf("want redirects error on %s, got %v", field, err)
			}
		}
		for _, bad := range []string{"https://example.org", "//example.org", "/\\host", "/%2fhost", "/x\r\nheader", "/../x", "/./x", "/x//y", "/x/", "/q?foo", "/q#fragment", "/old"} {
			check(c.ValidateGlobal(ctx, "redirects", map[string]any{"rules": []any{redirectRow("/old", bad, "301")}}), "rules.0.to")
		}
		valid := redirectRow("/old", "/new", "302")
		for _, tc := range []struct {
			rows  []any
			field string
		}{
			{[]any{redirectRow("old", "/new", "301")}, "rules.0.from"},
			{[]any{redirectRow("/old", "/new", "307")}, "rules.0.status"},
			{[]any{valid, valid}, "rules.1.from"},
			{[]any{valid, redirectRow("/new", "/old", "301")}, "rules.0.to"},
			{[]any{valid, redirectRow("/new", "/next", "302")}, "rules.0.to"},
		} {
			_, err := c.SaveGlobal(ctx, "redirects", map[string]any{"rules": tc.rows})
			check(err, tc.field)
		}
		if _, err := c.SaveGlobal(ctx, "redirects", map[string]any{"rules": []any{valid}}); err != nil {
			t.Fatal(err)
		}
		_, err := c.PatchGlobal(ctx, "redirects", skriveri.Patch{Operations: []skriveri.PatchOp{{Op: skriveri.PatchSet, Path: "rules.0.to", Value: "//bad"}}})
		check(err, "rules.0.to")
		store, err := c.RevisionStore()
		if err != nil {
			t.Fatal(err)
		}
		bad := map[string]any{"rules": []any{redirectRow("/old", "//bad", "301")}}
		rev := &content.Revision{Subject: content.GlobalSubject("redirects"), Action: content.RevisionUpdated, Data: bad}
		if err := store.Add(ctx, rev); err != nil {
			t.Fatal(err)
		}
		_, err = c.RestoreRevision(ctx, rev.ID)
		check(err, "rules.0.to")
		s.WithoutRedirects().Get("/old").AssertRedirect("/new")
		raw, err := c.Store()
		if err != nil {
			t.Fatal(err)
		}
		if err := raw.Globals().Save(ctx, &content.GlobalValues{Handle: "redirects", Data: bad}); err != nil {
			t.Fatal(err)
		}
		_, err = c.Redirects(ctx)
		check(err, "rules.0.to")
		s.WithoutRedirects().Get("/old").AssertOK()
	})
}

func TestRedirectsDisabled(t *testing.T) {
	t.Parallel()
	s := redirectSite(t, false)
	if _, err := s.cms.SaveGlobal(s.ctx(), "redirects", map[string]any{"rules": []any{redirectRow("/old", "//untouched", "301")}}); err != nil {
		t.Fatal(err)
	}
	s.WithoutRedirects().Get("/old").AssertOK()
}

// Not parallel: it swaps the default logger.
func TestRedirectInvalidRulesLogged(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	s := redirectSite(t, true)
	raw, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	bad := map[string]any{"rules": []any{redirectRow("/old", "//bad", "301")}}
	if err := raw.Globals().Save(s.ctx(), &content.GlobalValues{Handle: "redirects", Data: bad}); err != nil {
		t.Fatal(err)
	}
	s.WithoutRedirects().Get("/old").AssertOK()
	out := buf.String()
	if !strings.Contains(out, "redirects are not applied") || !strings.Contains(out, "rules.0.to") {
		t.Fatalf("want a warning naming the invalid rule, got %q", out)
	}
}
