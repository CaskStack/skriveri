package skriveri_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri"
	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// Freeze is the worked example of docs/extensions.md: a content freeze.
// While SKRIVERI_FREEZE_UNTIL names a time in the future, nobody may
// create, change, publish, or delete entries or global values, through
// the panel, the console, or MCP; reading is unaffected. Every entry's
// JSON says how long until it may change again, the doctor reports the
// freeze, agents are told of it, and the panel's global pages say why
// they are read-only.
type Freeze struct {
	cms   *skriveri.CMS
	until time.Time
}

// NewFreeze returns the freeze extension, installed in cms. List it
// after cms in the application's packages: it reads its setting in
// Register.
func NewFreeze(cms *skriveri.CMS) *Freeze {
	f := &Freeze{cms: cms}
	cms.Extend(f)

	return f
}

// ExtensionName implements skriveri.Extension.
func (f *Freeze) ExtensionName() string { return "freeze" }

// Register reads SKRIVERI_FREEZE_UNTIL, an RFC 3339 time. It assigns the
// setting, so registering again starts afresh.
func (f *Freeze) Register(app *laravel.Registrar) error {
	f.until = time.Time{}
	if v := app.Env().String("SKRIVERI_FREEZE_UNTIL", ""); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return fmt.Errorf("skriveri: SKRIVERI_FREEZE_UNTIL is %q, not a time: use one such as 2027-01-04T09:00:00Z", v)
		}
		f.until = t
	}

	return nil
}

// frozen reports whether the freeze is on now.
func (f *Freeze) frozen() bool { return time.Now().Before(f.until) }

// Authorize implements skriveri.Authorizer: while frozen, every change to
// entries or global values is refused.
func (f *Freeze) Authorize(_ context.Context, a skriveri.Ability) error {
	if !f.frozen() || a.Action == "view" || (a.Kind != skriveri.AbilityEntries && a.Kind != skriveri.AbilityGlobals) {
		return nil
	}

	return &skriveri.ForbiddenError{Permission: "a change after the freeze (" + f.until.Format(time.RFC3339) + ")", Collection: a.Handle, Action: a.Action}
}

// PresentEntry implements skriveri.EntryPresenter: on the API, an entry
// says until when it is frozen (null when it is not).
func (f *Freeze) PresentEntry(_ context.Context, surface string, _ *content.Entry, out map[string]any) {
	if surface != skriveri.SurfaceAPI {
		return
	}
	out["frozen_until"] = nil
	if f.frozen() {
		out["frozen_until"] = f.until.Format(time.RFC3339)
	}
}

// PanelPage implements skriveri.PanelPager: a global set's page says
// why it can't be changed.
func (f *Freeze) PanelPage(_ *web.Request, page *skriveri.PanelPage) (*web.Response, error) {
	if f.frozen() && page.Component == "Globals/Edit" {
		page.Props["readonly_reason"] = "Content is frozen until " + f.until.Format("2 January 15:04 MST") + "."
	}

	return nil, nil
}

// ExtensionProblems implements skriveri.ProblemReporter.
func (f *Freeze) ExtensionProblems(context.Context) []skriveri.Problem {
	if !f.frozen() {
		return nil
	}

	return []skriveri.Problem{{Path: "SKRIVERI_FREEZE_UNTIL", Kind: skriveri.ProblemInvalid,
		Message: "content is frozen until " + f.until.Format(time.RFC3339) + ": unset SKRIVERI_FREEZE_UNTIL to lift the freeze"}}
}

// MCPContext implements skriveri.MCPExtender.
func (f *Freeze) MCPContext(ctx context.Context) context.Context { return ctx }

// MCPExtension implements skriveri.MCPExtender: agents are told of the
// freeze when their session starts.
func (f *Freeze) MCPExtension(context.Context) mcp.Extension {
	if !f.frozen() {
		return mcp.Extension{}
	}

	return mcp.Extension{Instructions: "Content is frozen until " + f.until.Format(time.RFC3339) + ": read, but do not try to change entries or global values."}
}

// The hooks Freeze implements.
var (
	_ skriveri.Authorizer      = (*Freeze)(nil)
	_ skriveri.EntryPresenter  = (*Freeze)(nil)
	_ skriveri.PanelPager      = (*Freeze)(nil)
	_ skriveri.ProblemReporter = (*Freeze)(nil)
	_ skriveri.MCPExtender     = (*Freeze)(nil)
)

func TestTheWorkedExampleFreezesContent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeConfig(t, dir)
	writeGlobals(t, dir)
	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	var cms *skriveri.CMS
	client, cms := newCMSWith(t, dir, nil, func(c *skriveri.CMS) []laravel.Package {
		return []laravel.Package{NewFreeze(c)}
	}, local, mcpOn, laraveltest.Env(map[string]string{"SKRIVERI_FREEZE_UNTIL": until.Format(time.RFC3339)}))
	s := &site{Client: client, cms: cms, dir: dir}

	_, err := cms.SaveEntry(s.ctx(), &content.Entry{Collection: "blog", Slug: "hello", Data: map[string]any{"title": "Hello"}})
	wantForbidden(t, "saving while frozen", err, "a change after the freeze ("+until.Format(time.RFC3339)+")")
	if _, err := cms.Entries(s.ctx(), content.NewQuery("blog")); err != nil {
		t.Errorf("reading while frozen: %v", err)
	}
	res := s.CommandArgs([]string{"skriveri:global:set", "--force", "--json", "site", "site_name", "Acme"}).AssertExitCode(1)
	if !strings.Contains(res.Stdout, `"forbidden"`) {
		t.Errorf("the console's refusal: %s", res.Stdout)
	}
	if got, isErr := mcpCall(t, s, "create_entry", map[string]any{"collection": "blog", "slug": "x", "data": map[string]any{"title": "X"}}); !isErr || got["code"] != "forbidden" {
		t.Errorf("create_entry while frozen: %v", got)
	}
	asInertia(s.Client).Get("/cp/globals/site").AssertOK().AssertProp("readonly_reason", "Content is frozen until "+until.Format("2 January 15:04 MST")+".")
	s.Command("skriveri:doctor").AssertExitCode(1).AssertOutputContains("content is frozen until")
}
