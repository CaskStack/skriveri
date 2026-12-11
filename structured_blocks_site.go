package skriveri

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"go.laravel.com/view"

	"github.com/caskstack/skriveri/internal/sharedcache"
)

// DefaultBlocksDir is the directory of views, below the application's
// views, where skriveriBlocks looks for a block's view when the template
// names no other: resources/views/blocks.
const DefaultBlocksDir = "blocks"

// blockViewFuncs returns the view function skriveriBlocks, which renders
// the blocks of a replicator field, each with the application's view for
// its set:
//
//	{{skriveriBlocks (.Entry.Blocks "blocks")}}
//	{{skriveriBlocks (.Entry.Blocks "sidebar") "sidebar"}}
//	{{skriveriBlocks (.Entry.Blocks "blocks") "blocks" (dict "Compact" true)}}
//
// The first argument is a list of blocks (Entry.Blocks, Global.Blocks, or
// Blocks on any SiteValues). The second, optional, names the directory
// of views, "blocks" by default; "landing/blocks" and "landing.blocks"
// both mean resources/views/landing/blocks. The third, optional, is a map
// the views read as .Extra, such as the page's own data, which a view
// function cannot see. A block of the set "image" renders the view
// "blocks.image" with the block as its data (a [SiteValues], with .Entry
// and .Owner for the entry it is in), and the blocks' HTML follows one
// another in order.
//
// A set with no view fails the render in the local environment, naming the
// file to create. Elsewhere it renders nothing, and Skriveri logs a
// warning once and reports a [Problem].
func (c *CMS) blockViewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"skriveriBlocks": func(blocks []*SiteValues, opts ...any) (template.HTML, error) {
			dir, extra, err := blockOptions(opts)
			if err != nil {
				return "", err
			}
			if c.site == nil {
				return "", errNotRegistered
			}
			var out strings.Builder
			for _, b := range blocks {
				name := dir + "." + b.Type
				if !view.Exists(ctx, name) {
					if err := c.missingBlockView(ctx, name); err != nil {
						return "", err
					}
					continue
				}
				data := *b
				data.Extra = extra
				html, err := view.Render(ctx, name, &data)
				if err != nil {
					return "", fmt.Errorf("skriveri: rendering the %q block %s with the view %s: %w", b.Type, b.Path, name, err)
				}
				out.Write(html)
			}

			return template.HTML(out.String()), nil
		},
	}
}

// blockOptions reads skriveriBlocks's optional arguments: the directory
// of views, and the extra data.
func blockOptions(opts []any) (dir string, extra map[string]any, err error) {
	dir = DefaultBlocksDir
	if len(opts) > 2 {
		return "", nil, fmt.Errorf("skriveri: skriveriBlocks takes the blocks, then optionally a directory of views and a map of extra data, not %d arguments", len(opts)+1)
	}
	if len(opts) > 0 && opts[0] != nil {
		s, ok := opts[0].(string)
		if !ok || strings.Trim(s, "./") == "" {
			return "", nil, fmt.Errorf("skriveri: skriveriBlocks: the directory of views is a name such as \"blocks\" or \"landing/blocks\", not %v", opts[0])
		}
		dir = strings.Trim(strings.ReplaceAll(s, "/", "."), ".")
	}
	if len(opts) > 1 && opts[1] != nil {
		m, ok := opts[1].(map[string]any)
		if !ok {
			return "", nil, fmt.Errorf("skriveri: skriveriBlocks: the extra data is a map, such as (dict \"Compact\" true), not %T", opts[1])
		}
		extra = m
	}

	return dir, extra, nil
}

// missingBlockView handles a block whose view does not exist: an error in
// the local environment, naming the file; elsewhere nothing, with a
// warning and a problem recorded once.
func (c *CMS) missingBlockView(ctx context.Context, name string) error {
	file := "resources/views/" + strings.ReplaceAll(name, ".", "/") + ".html"
	msg := fmt.Sprintf("skriveri: a page has a block with no view %q: create %s, or take the block out of the page's content", name, file)
	if isLocal(ctx) {
		return fmt.Errorf("%s", msg)
	}
	if sharedcache.Bypassed(ctx) {
		// A preview's blocks are nobody's published page: warn, but
		// record no problem about the site.
		c.warnOrLog(ctx, msg)
		return nil
	}
	c.site.mu.Lock()
	_, seen := c.site.missingViews[file]
	if !seen {
		if c.site.missingViews == nil {
			c.site.missingViews = map[string]string{}
		}
		c.site.missingViews[file] = msg
	}
	c.site.mu.Unlock()
	if !seen {
		c.warnOrLog(ctx, msg)
	}

	return nil
}

// warnOrLog gives a warning to the test's warn function, or logs it.
func (c *CMS) warnOrLog(ctx context.Context, msg string) {
	if c.warn != nil {
		c.warn(msg)
		return
	}
	slog.WarnContext(ctx, msg)
}

// siteProblems lists the blocks that the public site could not render
// because their views do not exist. Each is checked again, so a view
// created since is no longer reported (and a warning is given again if it
// is later removed).
func (c *CMS) siteProblems(ctx context.Context) []Problem {
	if c.site == nil {
		return nil
	}
	c.site.mu.Lock()
	defer c.site.mu.Unlock()
	for file := range c.site.missingViews {
		if blockViewExists(ctx, file) {
			delete(c.site.missingViews, file)
		}
	}
	files := slices.Sorted(maps.Keys(c.site.missingViews))
	out := make([]Problem, len(files))
	for i, f := range files {
		out[i] = Problem{Path: f, Kind: ProblemMissing, Message: c.site.missingViews[f]}
	}

	return out
}

// blockViewExists reports whether the view a missing file names exists
// now. A context without the application's scope, which view.Exists
// refuses, counts as "no": the problem stays until it can be checked.
func blockViewExists(ctx context.Context, file string) (exists bool) {
	defer func() {
		if recover() != nil {
			exists = false
		}
	}()
	name := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(file, "resources/views/"), ".html"), "/", ".")

	return view.Exists(ctx, name)
}
