package skriveri_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
)

// startAs starts a preview of a new news entry as the actor with id.
func (s *site) startAs(t *testing.T, id, slug string) *skriveri.Preview {
	t.Helper()
	ctx := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: id})
	p, err := s.cms.StartPreview(ctx, skriveri.PreviewInput{Collection: "news", Slug: slug, Values: map[string]any{"title": slug}})
	if err != nil {
		t.Fatalf("StartPreview(%s) as %q: %v", slug, id, err)
	}

	return p
}

// alive reports whether a preview exists, by updating it as its owner.
func (s *site) alive(id string, p *skriveri.Preview) bool {
	ctx := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: id})
	_, err := s.cms.UpdatePreview(ctx, p.Token, skriveri.PreviewInput{KeepSlug: true, KeepStatus: true, KeepDate: true, KeepValues: true})

	return err == nil
}

func TestAnOwnerKeepsAtMostMaxPreviewsPerOwnerPreviews(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		s.TravelTo(day)
		n := skriveri.MaxPreviewsPerOwner
		var mine []*skriveri.Preview
		for i := range n {
			mine = append(mine, s.startAs(t, "7", "mine-"+string(rune('a'+i))))
		}
		other := s.startAs(t, "8", "theirs")

		// One more ends the oldest; the other owner's is untouched.
		s.startAs(t, "7", "newest")
		if s.alive("7", mine[0]) {
			t.Errorf("the oldest preview survived the %dth", n+1)
		}
		// (The failed update above did not revive it.)
		if s.alive("7", mine[0]) {
			t.Error("an ended preview came back")
		}
		for i, p := range mine[1:] {
			if !s.alive("7", p) {
				t.Errorf("preview %d of the owner ended too soon", i+1)
			}
		}
		if !s.alive("8", other) {
			t.Error("another owner's preview ended")
		}
		// The page of an ended preview shows the stored page.
		s.cp().Get(mine[0].URL).AssertNotFound()
		if idx, err := skriveri.PreviewIndex(s.ctx(), "7"); err != nil || len(idx) != n {
			t.Errorf("the owner's index = %v, %v, want %d tokens", idx, err, n)
		}
	})
}

func TestUpdatingAPreviewMakesItTheNewestOfItsOwner(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	s.TravelTo(day)
	var all []*skriveri.Preview
	for i := range skriveri.MaxPreviewsPerOwner {
		all = append(all, s.startAs(t, "7", "p-"+string(rune('a'+i))))
	}
	// The oldest is updated, so the next oldest is the one to end.
	if !s.alive("7", all[0]) {
		t.Fatal("the oldest preview could not be updated")
	}
	s.startAs(t, "7", "extra")
	if !s.alive("7", all[0]) || s.alive("7", all[1]) {
		t.Error("an update did not make its preview the newest")
	}
}

func TestPreviewsWithoutAnActorIDShareOneCap(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	s.TravelTo(day)
	n := skriveri.MaxPreviewsPerOwner
	start := func(ctx context.Context, slug string) *skriveri.Preview {
		t.Helper()
		p, err := s.cms.StartPreview(ctx, skriveri.PreviewInput{Collection: "news", Slug: slug, Values: map[string]any{"title": slug}})
		if err != nil {
			t.Fatal(err)
		}

		return p
	}
	// No actor, and an actor without an ID (an open panel), are one owner.
	noID := skriveri.WithActor(s.ctx(), skriveri.Actor{Name: "Local"})
	first := start(s.ctx(), "first")
	for i := 1; i < n; i++ {
		start(noID, "p-"+string(rune('a'+i)))
	}
	start(s.ctx(), "extra")
	if _, err := s.cms.UpdatePreview(s.ctx(), first.Token, skriveri.PreviewInput{KeepSlug: true, KeepStatus: true, KeepDate: true, KeepValues: true}); err == nil {
		t.Errorf("%d callers without an actor ID kept %d previews", 2, n+1)
	}
	// An owner with an ID has a cap of its own.
	if !s.alive("7", s.startAs(t, "7", "mine")) {
		t.Error("an owner with an ID shares the cap of the anonymous owner")
	}
}

func TestExpiredPreviewsLeaveTheIndexAndEndingOneRemovesIt(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		s.TravelTo(day)
		ctx := skriveri.WithActor(s.ctx(), skriveri.Actor{ID: "7"})
		a, b, c := s.startAs(t, "7", "a"), s.startAs(t, "7", "b"), s.startAs(t, "7", "c")
		if idx, _ := skriveri.PreviewIndex(ctx, "7"); len(idx) != 3 {
			t.Fatalf("index = %v, want 3 tokens", idx)
		}

		// Ending one takes it out.
		if err := s.cms.EndPreview(ctx, b.Token); err != nil {
			t.Fatal(err)
		}
		if idx, _ := skriveri.PreviewIndex(ctx, "7"); len(idx) != 2 || idx[0] != a.Token || idx[1] != c.Token {
			t.Errorf("index after ending b = %v", idx)
		}

		// Expired ones leave with the next change, so the index never
		// holds more than the live previews.
		s.TravelTo(day.Add(skriveri.PreviewLifetime + time.Minute))
		d := s.startAs(t, "7", "d")
		if idx, _ := skriveri.PreviewIndex(ctx, "7"); len(idx) != 1 || idx[0] != d.Token {
			t.Errorf("index after expiry = %v, want only %s", idx, d.Token)
		}

		// The last one ended leaves no index.
		if err := s.cms.EndPreview(ctx, d.Token); err != nil {
			t.Fatal(err)
		}
		if idx, _ := skriveri.PreviewIndex(ctx, "7"); len(idx) != 0 {
			t.Errorf("index after ending every preview = %v", idx)
		}
	})
}

func TestAPreviewHasASizeLimit(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	s.TravelTo(day)
	// The reviewer's case: a megabyte of text, many times over.
	big := strings.Repeat("x", 1<<20)
	for i := range 64 {
		_, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Slug: "p", Values: map[string]any{"title": "T", "content": big + string(rune('a'+i%26))}})
		var large *skriveri.PreviewTooLargeError
		if !errors.As(err, &large) {
			t.Fatalf("preview %d: got %v, want a *PreviewTooLargeError", i, err)
		}
		if large.Limit != skriveri.MaxPreviewBytes || large.Size <= large.Limit || large.Code() != skriveri.CodePreviewTooLarge {
			t.Errorf("the error = %+v", large)
		}
		for _, want := range []string{"skriveri:", "1.0 MiB", "1 MiB", `collection "news"`} {
			if i == 0 && !strings.Contains(err.Error(), want) {
				t.Errorf("the message lacks %q: %v", want, err)
			}
		}
	}

	// Just under the limit is kept: the JSON is {"content":"…","title":"T"}.
	room := skriveri.MaxPreviewBytes - len(`{"content":"","title":"T"}`)
	if _, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Slug: "p", Values: map[string]any{"title": "T", "content": strings.Repeat("x", room)}}); err != nil {
		t.Errorf("a preview of exactly %d bytes: %v", skriveri.MaxPreviewBytes, err)
	}
	if _, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Slug: "p", Values: map[string]any{"title": "T", "content": strings.Repeat("x", room+1)}}); err == nil {
		t.Error("a preview one byte over the limit was kept")
	}
	// An update is limited too.
	p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Slug: "p", Values: map[string]any{"title": "T"}})
	var large *skriveri.PreviewTooLargeError
	if _, err := s.cms.UpdatePreview(s.editor(), p.Token, skriveri.PreviewInput{KeepSlug: true, Values: map[string]any{"title": big + big}}); !errors.As(err, &large) {
		t.Errorf("an update over the limit: %v", err)
	}
}

func TestThePanelAnswersAPreviewThatIsTooLarge(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	newsContent(t, s)
	res := s.cp().PostJSON("/cp/preview", previewBody("", map[string]any{"title": "T", "content": strings.Repeat("x", skriveri.MaxPreviewBytes+10)}))
	res.AssertStatus(http.StatusUnprocessableEntity)
	code, _ := decodeErrors(t, res)
	if code != skriveri.CodePreviewTooLarge || !strings.Contains(res.Body, "too large to preview") {
		t.Errorf("answer = %d %s", res.Status, res.Body)
	}
	// The command and the tool report the same code.
	s2 := previewSite(t, nil, mcpOn)
	got := decode[map[string]map[string]any](t, s2.CommandArgs([]string{"skriveri:entry:preview", "news", "--slug", "x", "--json", "--data", `{"title": "T", "content": "` + strings.Repeat("x", skriveri.MaxPreviewBytes) + `"}`}).AssertExitCode(1))
	if got["error"]["code"] != skriveri.CodePreviewTooLarge {
		t.Errorf("the command's error = %v", got)
	}
}

func TestMarkingAPreviewNeverLoosensFraming(t *testing.T) {
	t.Parallel()
	ours := "frame-ancestors 'self'"
	for _, tc := range []struct {
		name    string
		header  http.Header
		xfo     []string // X-Frame-Options after
		csp     []string // Content-Security-Policy after
		blocked bool
	}{
		{name: "no framing header", header: http.Header{}, csp: []string{ours}},
		{name: "SAMEORIGIN stays and CSP is added", header: http.Header{"X-Frame-Options": {"SAMEORIGIN"}}, xfo: []string{"SAMEORIGIN"}, csp: []string{ours}},
		{name: "DENY stays and nothing is added", header: http.Header{"X-Frame-Options": {"DENY"}}, xfo: []string{"DENY"}, blocked: true},
		{name: "deny in lower case", header: http.Header{"X-Frame-Options": {"deny"}}, xfo: []string{"deny"}, blocked: true},
		{name: "CSP frame-ancestors none stays", header: http.Header{"Content-Security-Policy": {"default-src 'self'; frame-ancestors 'none'"}}, csp: []string{"default-src 'self'; frame-ancestors 'none'"}, blocked: true},
		{name: "CSP of another application is added to", header: http.Header{"Content-Security-Policy": {"default-src 'self'"}}, csp: []string{"default-src 'self'", ours}},
		{name: "CSP frame-ancestors of hosts is only narrowed", header: http.Header{"Content-Security-Policy": {"frame-ancestors https://partner.example"}}, csp: []string{"frame-ancestors https://partner.example", ours}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := &web.Response{Header: tc.header}
			skriveri.MarkPreview(res)
			if got := res.Header.Values("X-Frame-Options"); strings.Join(got, "|") != strings.Join(tc.xfo, "|") {
				t.Errorf("X-Frame-Options = %q, want %q", got, tc.xfo)
			}
			if got := res.Header.Values("Content-Security-Policy"); strings.Join(got, "|") != strings.Join(tc.csp, "|") {
				t.Errorf("Content-Security-Policy = %q, want %q", got, tc.csp)
			}
			if got := res.Header.Get(skriveri.PreviewFrameHeader) == "blocked"; got != tc.blocked {
				t.Errorf("%s = %q, want blocked: %v", skriveri.PreviewFrameHeader, res.Header.Get(skriveri.PreviewFrameHeader), tc.blocked)
			}
			for header, want := range map[string]string{"Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow", "X-Skriveri-Preview": "1"} {
				if res.Header.Get(header) != want {
					t.Errorf("%s = %q, want %q", header, res.Header.Get(header), want)
				}
			}
		})
	}
	// A response without a header map.
	res := &web.Response{}
	skriveri.MarkPreview(res)
	skriveri.MarkPreview(nil)
	if res.Header.Get("X-Skriveri-Preview") != "1" {
		t.Errorf("a response without headers: %v", res.Header)
	}
}

func TestAPreviewsStatusIsDecidedByTheService(t *testing.T) {
	t.Parallel()
	forEachDriver(t, func(t *testing.T, driver []laraveltest.Option) {
		s := previewSite(t, nil, driver...)
		first, _, secret, _ := newsContent(t, s)
		cp := s.cp()
		status := func(p *skriveri.Preview) string {
			t.Helper()
			res := cp.Get(p.URL).AssertOK()
			for _, st := range []string{"draft", "published"} {
				if strings.Contains(res.Body, `<p class="status">`+st+`</p>`) {
					return st
				}
			}

			return "?"
		}

		// A new entry is a draft, whichever surface starts it.
		p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "Fresh"}})
		if got := status(p); got != "draft" {
			t.Errorf("a new entry without a status = %s, want draft", got)
		}
		// An explicit status always wins.
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Status: content.StatusPublished, Values: map[string]any{"title": "Live"}})
		if got := status(p); got != "published" {
			t.Errorf("a new entry with status published = %s", got)
		}
		// A stored entry keeps its own: a draft stays a draft, a published
		// entry stays published, and an explicit one wins.
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: secret.ID, Values: map[string]any{"title": "Secret"}})
		if got := status(p); got != "draft" {
			t.Errorf("a stored draft without a status = %s", got)
		}
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Values: map[string]any{"title": "First"}})
		if got := status(p); got != "published" {
			t.Errorf("a stored published entry without a status = %s", got)
		}
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Status: content.StatusDraft, Values: map[string]any{"title": "First"}})
		if got := status(p); got != "draft" {
			t.Errorf("a stored published entry with status draft = %s", got)
		}

		// A caller that was given nothing gets the stored entry's slug,
		// status, date, and values, from the service alone.
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, KeepSlug: true, KeepStatus: true, KeepDate: true, KeepValues: true})
		if !strings.HasPrefix(p.URL, "/news/first?") {
			t.Errorf("url = %q", p.URL)
		}
		cp.Get(p.URL).AssertOK().AssertSeeHTML(`<h1>First</h1>`).AssertSeeHTML(`<p class="status">published</p>`)
		// ... and a new entry gets a slug from the title, draft, no values.
		p = s.startPreview(t, skriveri.PreviewInput{Collection: "news", Slug: "given", KeepSlug: true, KeepStatus: true, Values: map[string]any{"title": "Derived"}})
		if !strings.HasPrefix(p.URL, "/news/derived?") {
			t.Errorf("a new entry whose slug was not given = %q, want its title's", p.URL)
		}
		if got := status(p); got != "draft" {
			t.Errorf("a new entry whose status was not given = %s", got)
		}
		_, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", KeepSlug: true, KeepValues: true, Values: map[string]any{"title": "Ignored"}})
		var verr *content.ValidationError
		if !errors.As(err, &verr) || verr.For(content.AttrSlug) == nil {
			t.Errorf("a new entry with no values given has no title: %v", err)
		}
	})
}

func TestWhetherAnActorMayPreviewIsTheServicesAnswer(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	first, _, secret, _ := newsContent(t, s)
	col, err := s.cms.Collection(s.ctx(), "news")
	if err != nil {
		t.Fatal(err)
	}
	pages, err := s.cms.Collection(s.ctx(), "pages")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		roles  []string
		col    *content.Collection
		entry  *content.Entry
		ok     bool
		reason string
	}{
		{"a writer, a new entry", []string{"writer"}, col, nil, true, ""},
		{"a drafter, a draft", []string{"drafter"}, col, secret, true, ""},
		{"a drafter, a published entry", []string{"drafter"}, col, first, false, "don't have permission to publish"},
		{"a reader", []string{"reader"}, col, secret, false, "don't have permission to save"},
		{"a collection without a route", []string{"writer"}, pages, nil, false, "no public page"},
	} {
		ok, reason := s.cms.CanPreview(s.editor(tc.roles...), tc.col, tc.entry)
		if ok != tc.ok || !strings.Contains(reason, tc.reason) {
			t.Errorf("%s: CanPreview = %v, %q; want %v, %q", tc.name, ok, reason, tc.ok, tc.reason)
		}
		// Starting agrees with the answer, for an entry the route can address.
		if tc.col == col {
			in := skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "x"}}
			if tc.entry != nil {
				in.Entry, in.Slug, in.Date = tc.entry.ID, tc.entry.Slug, tc.entry.Date
			}
			if _, err := s.cms.StartPreview(s.editor(tc.roles...), in); (err == nil) != tc.ok {
				t.Errorf("%s: StartPreview = %v but CanPreview = %v", tc.name, err, ok)
			}
		}
	}
}

// memoryCache is the framework's default cache store, which keeps values in
// each process's own memory.
var memoryCache = laraveltest.Env(map[string]string{"CACHE_STORE": "memory", "CACHE_FAILOVER_STORES": ""})

func TestACommandDoesNotStartAPreviewTheWebServerCannotSee(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil, memoryCache, mcpOn)
	first, _, _, _ := newsContent(t, s)

	// The console command says what to set, in human and JSON output.
	res := s.CommandArgs([]string{"skriveri:entry:preview", first.ID, "--data", `{"title": "x"}`}).AssertExitCode(1)
	res.AssertErrorOutputContains("CACHE_STORE")
	failure := decode[map[string]map[string]any](t, s.CommandArgs([]string{"skriveri:entry:preview", first.ID, "--json", "--data", `{"title": "x"}`}).AssertExitCode(1))["error"]
	if failure["code"] != skriveri.CodePreviewCacheNotShared || !strings.Contains(failure["message"].(string), "CACHE_STORE=database") {
		t.Errorf("the command's error = %v", failure)
	}

	// The web process is where the cache is read: the panel, the HTTP MCP
	// route, and the Go API in a request's context are as they were.
	p := decodeAnswer(t, s.cp().PostJSON("/cp/preview", previewBody(first.ID, map[string]any{"title": "From the panel", "summary": "S"})).AssertOK())
	assertPreviewed(t, "the panel's preview", s.cp().Get(*p.URL).AssertOK().AssertSeeHTML(`<h1>From the panel</h1>`))
	s2 := previewMCPSite(t, "writer", memoryCache)
	first2, _, _, _ := newsContent(t, s2)
	out, isErr := mcpCall(t, s2, "preview_entry", map[string]any{"collection": "news", "id": first2.ID, "data": map[string]any{"title": "Over HTTP"}})
	if isErr {
		t.Fatalf("preview_entry over HTTP = %v", out)
	}
	assertPreviewed(t, "the HTTP tool's preview", s2.cp().Get(out["url"].(string)).AssertOK().AssertSeeHTML(`<h1>Over HTTP</h1>`))
	if _, err := s.cms.StartPreview(s.editor(), skriveri.PreviewInput{Collection: "news", Values: map[string]any{"title": "Go API"}}); err != nil {
		t.Errorf("the Go API with the memory store: %v", err)
	}
	// Ending a preview is not refused: it only forgets.
	s.CommandArgs([]string{"skriveri:entry:preview", "--token=" + strings.Repeat("A", 43), "--end"}).AssertExitCode(1).AssertErrorOutputContains("no preview has this token")

	// A store that keeps nothing is refused for a command too.
	d := previewSite(t, nil, laraveltest.Env(map[string]string{"CACHE_STORE": "discard", "CACHE_FAILOVER_STORES": ""}))
	newsContent(t, d)
	failure = decode[map[string]map[string]any](t, d.CommandArgs([]string{"skriveri:entry:preview", "news", "--json", "--data", `{"title": "x"}`}).AssertExitCode(1))["error"]
	if failure["code"] != skriveri.CodePreviewCacheNotShared || !strings.Contains(failure["message"].(string), "discard") {
		t.Errorf("the discard store's error = %v", failure)
	}
}

// The stdio MCP server is a process of its own: with the framework's
// default cache store, its previews would live in its memory only, so the
// tool says to set a shared store instead of returning a link that shows
// the ordinary page.
func TestTheStdioMCPServerDoesNotStartAPreviewTheWebServerCannotSee(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	first, _, _, _ := newsContent(t, s)
	ctx := context.Background()

	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPCommandHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), stdioHelperDir+"="+s.dir, stdioHelperWritable+"=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "preview_entry", Arguments: map[string]any{
		"collection": "news", "id": first.ID, "data": map[string]any{"title": "From stdio"},
	}})
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr.String())
	}
	text := res.Content[0].(*sdk.TextContent).Text
	if !res.IsError || !strings.Contains(text, skriveri.CodePreviewCacheNotShared) || !strings.Contains(text, "CACHE_STORE") {
		t.Errorf("preview_entry over stdio = %v: %s", res.IsError, text)
	}
	// Ending needs no store: it answers that nothing has the token.
	res, err = cs.CallTool(ctx, &sdk.CallToolParams{Name: "end_preview", Arguments: map[string]any{"token": strings.Repeat("A", 43)}})
	if err != nil || !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, skriveri.CodePreviewNotFound) {
		t.Errorf("end_preview over stdio = %v, %v", res, err)
	}
	if err := cs.Close(); err != nil {
		t.Fatalf("closing: %v\n%s", err, stderr.String())
	}
}

func TestAPreviewedPageThatForbidsFramingKeepsItsHeaders(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	first, _, _, _ := newsContent(t, s)
	p := s.startPreview(t, skriveri.PreviewInput{Collection: "news", Entry: first.ID, Slug: "first", Date: first.Date, Values: map[string]any{"title": "First, revised"}})
	param := "?" + skriveri.PreviewParameter + "=" + p.Token
	cp := s.cp()

	// The framework's own middleware adds X-Frame-Options: SAMEORIGIN to a
	// response that has none, after Skriveri has marked it.
	for _, tc := range []struct {
		path    string
		xfo     string
		csp     string
		blocked bool
	}{
		{"/framing/deny", "DENY", "", true},
		{"/framing/sameorigin", "SAMEORIGIN", "frame-ancestors 'self'", false},
		{"/framing/none", "SAMEORIGIN", "frame-ancestors 'none'", true},
		{"/", "SAMEORIGIN", "frame-ancestors 'self'", false},
	} {
		// The panel can read these with a same-origin HEAD request.
		for name, res := range map[string]*webtest.Response{"GET": cp.Get(tc.path + param), "HEAD": cp.Head(tc.path + param)} {
			res.AssertOK()
			if got := res.Header.Get("X-Skriveri-Preview"); got != "1" {
				t.Errorf("%s %s: not marked as a preview", name, tc.path)
			}
			if got := res.Header.Get("X-Frame-Options"); got != tc.xfo {
				t.Errorf("%s %s: X-Frame-Options = %q, want %q", name, tc.path, got, tc.xfo)
			}
			if got := strings.Join(res.Header.Values("Content-Security-Policy"), " | "); got != tc.csp {
				t.Errorf("%s %s: Content-Security-Policy = %q, want %q", name, tc.path, got, tc.csp)
			}
			if got := res.Header.Get(skriveri.PreviewFrameHeader) == "blocked"; got != tc.blocked {
				t.Errorf("%s %s: %s = %q, want blocked: %v", name, tc.path, skriveri.PreviewFrameHeader, res.Header.Get(skriveri.PreviewFrameHeader), tc.blocked)
			}
		}
	}
	// A visitor's response has none of it.
	assertNotPreviewed(t, "a visitor", s.Get("/framing/deny"+param).AssertOK())
	if s.Get("/framing/deny"+param).Header.Get(skriveri.PreviewFrameHeader) != "" {
		t.Error("a visitor's response says the preview is blocked")
	}
}

func TestARouteOfYourOwnCannotShowAPreviewOfADraft(t *testing.T) {
	t.Parallel()
	s := previewSite(t, nil)
	_, _, secret, _ := newsContent(t, s)
	drafts := []skriveri.PreviewInput{
		{Collection: "news", Entry: secret.ID, Slug: "secret", Status: content.StatusDraft, Date: day, Values: map[string]any{"title": "Secret, revised"}},
		{Collection: "news", Slug: "brand-new", Values: map[string]any{"title": "Brand new"}},
	}
	for _, in := range drafts {
		p := s.startPreview(t, in)
		res := s.cp().Get("/?" + skriveri.PreviewParameter + "=" + p.Token).AssertOK()
		res.AssertDontSee("Secret, revised").AssertDontSee("brand-new")
		// Nothing of the preview is in the page, so it is not marked as one.
		assertNotPreviewed(t, "a route of your own showing a draft's preview", res)
		if res.Header.Get("Cache-Control") == "no-store" {
			t.Error("the response is marked no-store")
		}
	}
}
