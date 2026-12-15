package skriveri

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"github.com/caskstack/skriveri/internal/contentgit"
)

// gitSource carries the panel or console fallback without granting permissions.
type gitSource struct{}

// gitFailureKey marks a failed commit only for the panel request that wrote it.
type gitFailureKey struct{}

type gitState struct {
	mu       sync.Mutex
	failures []Problem
}

func (g *gitState) reset() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failures = nil
}

// gitAuthor follows revision attribution. Never pair an overridden name
// (such as MCP) with the email of an unrelated signed-in actor.
func gitAuthor(ctx context.Context) (string, string) {
	id, name := revisionAuthor(ctx)
	source, _ := ctx.Value(gitSource{}).(string)
	name = cmp.Or(name, id, source)
	name = strings.Map(func(r rune) rune {
		if r == '<' || r == '>' || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
	name = strings.Trim(strings.Join(strings.Fields(name), " "), ". ")
	email := "skriveri@localhost"
	if _, override := ctx.Value(revisionAuthorKey{}).(RevisionAuthor); !override {
		if actor, ok := ActorFrom(ctx); ok {
			address := strings.TrimSpace(actor.Email)
			local, domain, found := strings.Cut(address, "@")
			if found && local != "" && domain != "" && !strings.Contains(domain, "@") && !strings.ContainsAny(address, "<>") && strings.IndexFunc(address, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) < 0 {
				email = address
			}
		}
	}
	return cmp.Or(name, "Skriveri"), email
}

// commitContent runs synchronously while the store serializes writes. A
// failed commit cannot undo a successful save or prevent a revision.
func (c *CMS) commitContent(ctx context.Context, paths ...string) {
	name, email := gitAuthor(ctx)
	if err := contentgit.Commit(context.WithoutCancel(ctx), c.cfg.ContentPath, paths, name, email); err != nil {
		if failed, ok := ctx.Value(gitFailureKey{}).(*atomic.Bool); ok {
			failed.Store(true)
		}
		files := make([]string, len(paths))
		for i, path := range paths {
			files[i] = c.relPath(path)
		}
		msg := fmt.Sprintf("skriveri: content saved but Git commit failed for %q: %v. Check HEAD and git status. Commit only missing changes manually without repeating the save.", files, err)
		c.git.mu.Lock()
		c.git.failures = append(c.git.failures, Problem{Path: c.relPath(paths[0]), Kind: ProblemWarning, Message: msg})
		if len(c.git.failures) > 10 {
			c.git.failures = c.git.failures[1:]
		}
		c.git.mu.Unlock()
		c.warnOrLog(ctx, msg)
	}
}

func (c *CMS) gitProblems(ctx context.Context) []Problem {
	if !c.cfg.GitEnabled {
		return nil
	}
	var out []Problem
	if err := contentgit.Check(ctx, c.cfg.ContentPath); err != nil {
		out = append(out, c.problem(c.cfg.ContentPath, ProblemInvalid, fmt.Sprintf("skriveri: Git unavailable: %v. Fix the checkout or disable SKRIVERI_GIT_ENABLED.", err)))
	}
	c.git.mu.Lock()
	defer c.git.mu.Unlock()
	return append(out, c.git.failures...)
}
