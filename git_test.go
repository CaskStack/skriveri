package skriveri_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

func TestGitDoctorWithoutCheckout(t *testing.T) {
	t.Parallel()
	s := newSite(t, laraveltest.Env(map[string]string{"SKRIVERI_GIT_ENABLED": "true"}))
	for _, p := range s.cms.Problems(s.ctx()) {
		if p.Kind == skriveri.ProblemInvalid && strings.Contains(p.Message, "SKRIVERI_GIT_ENABLED") {
			return
		}
	}
	t.Fatal("missing Git checkout was not diagnosed")
}

func TestGitAuthorFallback(t *testing.T) {
	t.Parallel()
	s, git := gitSite(t, true)
	ctx := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "7", Name: "  Ana\n<María>  ", Email: "ana@example.test\nBad: injected"})
	e := &content.Entry{Collection: "pages", Slug: "author", Data: map[string]any{"title": "Author"}}
	store, err := s.cms.Store()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Entries().Save(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := git("log", "-1", "--format=%an <%ae>"); got != "Ana María <skriveri@localhost>" {
		t.Fatalf("unexpected author %q", got)
	}
}
