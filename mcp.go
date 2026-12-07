package skriveri

import (
	"bytes"
	"context"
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
	handler, err := mcp.NewHTTPHandler(c.MCPService(), mcp.HTTPOptions{
		Options: c.mcpOptions(cfg, nil),
		Token:   cfg.MCPToken,
		Timeout: mcp.DefaultTimeout,
	})
	if err != nil {
		return err
	}
	// Every request acts with the MCP role, when there is one.
	withRole := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(c.mcpActor(r.Context())))
	})
	app.Bare(func(route *routing.Router, _ *config.Config) {
		r := route.Handle(cfg.MCPPath, withRole).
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

// mcpOptions returns the MCP server's options for the settings.
func (c *CMS) mcpOptions(cfg Config, logger *slog.Logger) mcp.Options {
	return mcp.Options{ReadOnly: cfg.MCPReadOnly, Version: Version, Logger: logger}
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

func (mcpService) BlueprintJSON(bp *content.Blueprint, col *content.Collection) map[string]any {
	return blueprintJSON(bp, col)
}

// SitesJSON implements mcp.SiteService.
func (s mcpService) SitesJSON(ctx context.Context) map[string]any {
	return s.sitesJSON(ctx)
}

// LocalizationsJSON implements mcp.SiteService.
func (s mcpService) LocalizationsJSON(ctx context.Context, id string) ([]map[string]any, error) {
	return s.localizationsJSON(ctx, id)
}

func (mcpService) EntrySummaryJSON(ctx context.Context, e *content.Entry) map[string]any {
	return entrySummaryJSON(e, clockNow(ctx))
}

func (s mcpService) EntryJSON(ctx context.Context, e *content.Entry, bp *content.Blueprint) map[string]any {
	return s.fullEntryJSON(e, bp, clockNow(ctx))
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
	if cfg.MCPRole != "" {
		con.Verbosef("Acting with the role %q (SKRIVERI_MCP_ROLE).", cfg.MCPRole)
	}

	return mcp.ServeStdio(cmd.cms.mcpActor(ctx), cmd.cms.MCPService(), cmd.cms.mcpOptions(cfg, logger), os.Stdin, os.Stdout)
}

func (s mcpService) ListAssetsJSON(ctx context.Context, dir string) (map[string]any, error) {
	listing, err := s.CMS.Assets(ctx, dir)
	if err != nil {
		return nil, err
	}

	return assetListingJSON(listing), nil
}

func (s mcpService) UploadAssetJSON(ctx context.Context, dir, name string, data []byte) (map[string]any, error) {
	a, err := s.CMS.StoreAsset(ctx, dir, name, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	return assetJSON(a), nil
}

func (s mcpService) DeleteAssetJSON(ctx context.Context, path string) (map[string]any, error) {
	if err := s.CMS.DeleteAsset(ctx, path); err != nil {
		return nil, err
	}
	refs, err := s.CMS.AssetReferences(ctx, path)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]any, len(refs))
	for i, ref := range refs {
		list[i] = map[string]any{"collection": ref.Collection, "id": ref.ID, "slug": ref.Slug, "title": ref.Title, "field": ref.Field}
	}

	return map[string]any{"deleted": path, "references": list}, nil
}
