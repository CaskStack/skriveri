package skriveri

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// The MCP server: the skriveri:mcp command serves it over standard input
// and output, and, when Config.MCP is on, a bare route serves it over
// Streamable HTTP behind a bearer token. See docs/agents.md.

// mcpRateLimitBucket names the throttle bucket of the MCP route, so its
// count is its own.
const mcpRateLimitBucket = "skriveri-mcp"

// registerMCP checks the MCP settings and installs the skriveri:mcp command
// and, when enabled, the HTTP route.
func (c *CMS) registerMCP(app *laravel.Registrar, cfg Config) error {
	app.Commands(&mcpCommand{cms: c})
	if !cfg.MCP {
		return nil
	}
	cfg.MCPPath = "/" + strings.Trim(strings.TrimSpace(cfg.MCPPath), "/")
	c.cfg.MCPPath = cfg.MCPPath
	if cfg.MCPPath == "/" {
		return fmt.Errorf("skriveri: the MCP server can't answer at /: set SKRIVERI_MCP_PATH to a path such as /skriveri/mcp")
	}
	if cfg.ControlPanel && cfg.MCPPath == cfg.ControlPanelPath {
		return fmt.Errorf("skriveri: the MCP server and the control panel both answer at %s: set SKRIVERI_MCP_PATH to another path, such as /skriveri/mcp", cfg.MCPPath)
	}
	if strings.TrimSpace(cfg.MCPToken) == "" {
		return fmt.Errorf("skriveri: the MCP server's HTTP route is on (SKRIVERI_MCP_ENABLED) but SKRIVERI_MCP_TOKEN is empty: set SKRIVERI_MCP_TOKEN to a random secret of at least %d characters, such as the output of `openssl rand -hex 32`, or turn the route off", mcp.MinTokenLength)
	}
	if len(cfg.MCPToken) < mcp.MinTokenLength {
		return fmt.Errorf("skriveri: SKRIVERI_MCP_TOKEN is %d characters, shorter than the %d the MCP server's HTTP route requires: set it to a random secret, such as the output of `openssl rand -hex 32`", len(cfg.MCPToken), mcp.MinTokenLength)
	}
	if cfg.MCPRateLimit < 0 {
		return fmt.Errorf("skriveri: SKRIVERI_MCP_RATE_LIMIT is %d: use the requests a client may make per minute, or 0 for no limit", cfg.MCPRateLimit)
	}
	// The server is built with the routes, once every package has
	// registered, so that the extensions listed after Skriveri have their
	// settings when they add tools. Its settings are checked now.
	httpOptions := func() mcp.HTTPOptions {
		return mcp.HTTPOptions{Options: c.mcpOptions(cfg, nil), Token: cfg.MCPToken, Timeout: mcp.DefaultTimeout}
	}
	if _, err := mcp.NewHTTPHandler(c.MCPService(), mcp.HTTPOptions{Options: mcp.Options{ReadOnly: cfg.MCPReadOnly, Version: Version}, Token: cfg.MCPToken, Timeout: mcp.DefaultTimeout}); err != nil {
		return err
	}
	app.Bare(func(route *routing.Router, _ *config.Config) {
		var withContext http.Handler
		handler, err := mcp.NewHTTPHandler(c.MCPService(), httpOptions())
		if err != nil {
			withContext = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			})
		} else {
			// Every request runs in the MCP context the extensions make.
			withContext = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler.ServeHTTP(w, r.WithContext(c.MCPContext(r.Context())))
			})
		}
		r := route.Handle(cfg.MCPPath, withContext).
			Name("skriveri.mcp").
			// The handler limits its own body and run time: a standard
			// handler reads the body itself and answers after the route's
			// timeout has stopped counting.
			Limits(web.Limits{Body: mcp.DefaultMaxBodyBytes}).
			Timeout(mcp.DefaultTimeout + 5*time.Second)
		if cfg.MCPRateLimit > 0 {
			r.Middleware(middleware.ThrottlePerMinute(cfg.MCPRateLimit).WithBucket(mcpRateLimitBucket))
		}
	})

	return nil
}

// mcpOptions returns the MCP server's options for the settings, with
// what the MCPExtenders add.
func (c *CMS) mcpOptions(cfg Config, logger *slog.Logger) mcp.Options {
	return mcp.Options{ReadOnly: cfg.MCPReadOnly, Version: Version, Logger: logger, Extensions: c.MCPExtensions(context.Background())}
}

// MCPContext returns the context an MCP call runs in: ctx with the MCP
// client as the author of the revisions it makes, and with what the
// [MCPExtender] extensions add, such as a limit on what it may do. The
// skriveri:mcp command and the HTTP route serve every call in it; a server
// of your own built with [CMS.MCPService] should too.
func (c *CMS) MCPContext(ctx context.Context) context.Context {
	ctx = WithRevisionAuthor(ctx, mcpAuthor)
	for _, h := range hooks[MCPExtender](c) {
		ctx = h.MCPContext(ctx)
	}

	return ctx
}

// MCPExtensions returns what the [MCPExtender] extensions add to an MCP
// server, for its [mcp.Options.Extensions].
func (c *CMS) MCPExtensions(ctx context.Context) []mcp.Extension {
	var out []mcp.Extension
	for _, h := range hooks[MCPExtender](c) {
		out = append(out, h.MCPExtension(ctx))
	}

	return out
}

// AllowProblems implements mcp.Authorizer: it returns nil when ctx may see
// the content's problems.
func (s mcpService) AllowProblems(ctx context.Context) error {
	return s.Authorize(ctx, Ability{Action: "view", Kind: AbilityProblems})
}

// MCPService returns the service layer as an [mcp.Service], to build an
// MCP server of your own with mcp.NewServer, such as one with extra tools.
func (c *CMS) MCPService() mcp.Service {
	return mcpService{c}
}

// mcpService adapts the CMS to mcp.Service: the service layer's methods,
// with the control panel contract's JSON shapes.
type mcpService struct{ *CMS }

func (s mcpService) Problems(ctx context.Context) []mcp.Problem {
	problems := s.CMS.Problems(ctx)
	out := make([]mcp.Problem, len(problems))
	for i, p := range problems {
		out[i] = mcp.Problem{Path: p.Path, Message: p.Message, Kind: p.Kind}
	}

	return out
}

func (mcpService) CollectionJSON(col *content.Collection) map[string]any {
	return collectionJSON(col)
}

func (s mcpService) BlueprintJSON(bp *content.Blueprint, col *content.Collection) map[string]any {
	return blueprintJSON(s.FieldTypes(), bp, col)
}

func (mcpService) EntrySummaryJSON(ctx context.Context, e *content.Entry) map[string]any {
	return entrySummaryJSON(e, clockNow(ctx))
}

func (s mcpService) EntryJSON(ctx context.Context, e *content.Entry, bp *content.Blueprint) map[string]any {
	return s.fullEntryJSON(ctx, e, bp)
}

// mcpCommand serves the MCP server over standard input and output.
type mcpCommand struct {
	cms      *CMS
	readOnly bool
}

func (*mcpCommand) Name() string { return "skriveri:mcp" }
func (*mcpCommand) Description() string {
	return "Serve the MCP server for AI agents over standard input and output; an agent's MCP client runs this command (see docs/agents.md)"
}

func (cmd *mcpCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.readOnly, "read-only", false, "Leave out the tools that change content, as SKRIVERI_MCP_READONLY does")
}

func (cmd *mcpCommand) Run(ctx context.Context, con *console.Console) error {
	level := slog.LevelWarn
	switch {
	case con.Verbosity >= console.Debug:
		level = slog.LevelDebug
	case con.Verbosity >= console.Verbose:
		level = slog.LevelInfo
	}
	logger := slog.New(slog.NewTextHandler(con.Stderr(), &slog.HandlerOptions{Level: level}))
	cfg := cmd.cms.cfg
	cfg.MCPReadOnly = cfg.MCPReadOnly || cmd.readOnly
	if cfg.MCPReadOnly {
		// This process only reads, so loading must not write either: files
		// lacking an id or timestamps stay as they are on disk.
		cmd.cms.openReadOnly()
	}
	con.Verbose("Serving the Skriveri MCP server on standard input and output.")
	if p := cmd.cms.missingContent(); p != nil {
		// A server started from the wrong directory would otherwise answer
		// with no content at all and no sign why. Standard output is for
		// protocol messages only, so warn on standard error.
		fmt.Fprintf(con.Stderr(), "skriveri: warning: %s\n", strings.TrimPrefix(p.Message, "skriveri: "))
	}

	// Standard output carries only protocol messages, so the server uses
	// the process's own, even with -q, and diagnostics go to standard
	// error. The console's input is nil when standard input is a pipe, as
	// it is under an MCP client, so the server reads the process's own.
	// A preview started here is kept in this process's cache, which the web
	// server may not share, so the preview tool checks the cache store.
	return mcp.ServeStdio(cmd.cms.MCPContext(outsideWeb(ctx)), cmd.cms.MCPService(), cmd.cms.mcpOptions(cfg, logger), os.Stdin, os.Stdout)
}

// The preview tools' service: the methods of CMS's live preview, with the
// results and errors the tools report.

var _ mcp.PreviewService = mcpService{}

// PreviewStart keeps a new preview as [CMS.StartPreview] does, for the
// preview_entry tool.
func (s mcpService) PreviewStart(ctx context.Context, in mcp.PreviewInput) (*mcp.PreviewResult, error) {
	p, err := s.StartPreview(ctx, previewInputOf(in))
	if err != nil {
		return nil, previewFailure(err)
	}

	return previewResultOf(p), nil
}

// PreviewUpdate replaces a preview's values as [CMS.UpdatePreview] does, for
// the preview_entry tool.
func (s mcpService) PreviewUpdate(ctx context.Context, token string, in mcp.PreviewInput) (*mcp.PreviewResult, error) {
	p, err := s.UpdatePreview(ctx, token, previewInputOf(in))
	if err != nil {
		return nil, previewFailure(err)
	}

	return previewResultOf(p), nil
}

// PreviewEnd ends a preview as [CMS.EndPreview] does, for the end_preview
// tool.
func (s mcpService) PreviewEnd(ctx context.Context, token string) error {
	return previewFailure(s.EndPreview(ctx, token))
}

// previewInputOf returns the service's input for an MCP preview's input.
func previewInputOf(in mcp.PreviewInput) PreviewInput {
	return PreviewInput{Collection: in.Collection, Entry: in.Entry, Values: in.Values, Slug: in.Slug, Status: in.Status, Date: in.Date,
		KeepSlug: in.KeepSlug, KeepStatus: in.KeepStatus, KeepDate: in.KeepDate, KeepValues: in.KeepValues}
}

// previewResultOf returns the MCP result of a preview.
func previewResultOf(p *Preview) *mcp.PreviewResult {
	return &mcp.PreviewResult{Token: p.Token, URL: p.URL, ExpiresAt: p.ExpiresAt, Problems: p.Problems}
}

// previewCode returns the code and the message of a preview's failure: a
// *PreviewUnavailableError, *PreviewTooLargeError, or *PreviewNotFoundError,
// which the tools and the console commands report with their codes. ok is false for any other
// error.
func previewCode(err error) (code, message string, ok bool) {
	var unavailable *PreviewUnavailableError
	var notFound *PreviewNotFoundError
	var tooLarge *PreviewTooLargeError
	switch {
	case errors.As(err, &unavailable):
		return unavailable.Kind, unavailable.Message, true
	case errors.As(err, &tooLarge):
		return CodePreviewTooLarge, tooLarge.Error(), true
	case errors.As(err, &notFound):
		return CodePreviewNotFound, notFound.Error(), true
	}

	return "", "", false
}

// previewFailure returns err as an MCP tool error when it is a preview's
// failure, so that the tool reports its code, and err otherwise.
func previewFailure(err error) error {
	if code, message, ok := previewCode(err); ok {
		return &mcp.Error{Code: code, Message: message}
	}

	return err
}
