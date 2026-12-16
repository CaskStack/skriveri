// Package appearance manages an optional, per-application stylesheet override.
package appearance

import (
	"app/internal/preset"
	"app/models"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/web"
)

// Settings contains only options supported by the starter.
type Settings struct {
	Accent     string `json:"accent"`
	DarkAccent string `json:"dark_accent"`
	Headings   string `json:"headings"`
	Measure    int    `json:"measure"`
	Spacing    string `json:"spacing"`
	Logo       string `json:"logo"`
	Icon       string `json:"icon"`
	Header     string `json:"header"`
	Footer     string `json:"footer"`
	Mode       string `json:"mode"`
}
type state struct {
	Active, Previous *Settings
	Undo             bool
	Generation       uint64
}
type service struct {
	editor, host, path, base string
	mu                       sync.Mutex
}

// New binds permissions and storage to this starter instance, never a request path.
func New(env *config.Env, app *laravel.App) service {
	cfg := app.Config().App
	origin, _ := url.Parse(cfg.URL)
	var host string
	if origin != nil {
		host = origin.Host
	}
	return service{editor: strings.TrimSpace(env.String("SKRIVERI_APPEARANCE_EDITOR", "")), host: host, path: cfg.StoragePath("appearance.json"), base: cfg.PublicPath("css", "theme.css")}
}

func (s *service) read() (state, string, error) {
	var st state
	b, err := os.ReadFile(s.path)
	if err == nil {
		err = json.Unmarshal(b, &st)
	} else if os.IsNotExist(err) {
		err = nil
	}
	return st, fmt.Sprintf("%x", sha256.Sum256(b)), err
}

func (s *service) save(st state) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".appearance-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := errors.Join(json.NewEncoder(f).Encode(st), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}

func (s *service) render(v *Settings) (string, error) {
	if v == nil {
		b, err := os.ReadFile(s.base)
		if err != nil {
			return "", errors.New("The site's base theme is missing.")
		}
		return string(b), nil
	}
	// JSON also forms a valid single YAML document. Only the preset compiler
	// can introduce caller-selected color and typography values into CSS.
	data, _ := json.Marshal(map[string]any{"version": 1, "accent": v.Accent, "dark_accent": v.DarkAccent, "measure": v.Measure, "headings": v.Headings, "radius": 0.6})
	css, err := preset.Render("appearance", data)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.Write(css)
	for _, option := range []struct {
		key   string
		rules map[string]string
	}{
		{v.Spacing, map[string]string{"compact": ":root{--space:1rem}", "regular": "", "airy": ":root{--space:clamp(1.25rem,3vw,2.5rem)}"}},
		{v.Logo, map[string]string{"mark": "", "wordmark": ".brand__mark{display:none}", "monogram": ".brand span{position:absolute;clip-path:inset(50%);width:1px;height:1px;overflow:hidden}"}},
		{v.Icon, map[string]string{"default": "", "round": ".brand__mark{border-radius:50%;overflow:hidden}", "square": ".brand__mark rect{rx:0}"}},
		{v.Header, map[string]string{"inline": "", "stacked": ".site-header__inner{flex-direction:column}"}},
		{v.Footer, map[string]string{"inline": "", "stacked": ".site-footer__inner{flex-direction:column}"}},
		{v.Mode, map[string]string{"auto": "", "light": ":root{color-scheme:light;--paper:#fbfaf7;--paper-raised:#fff;--ink:#1d1c1a;--ink-soft:#55524c;--rule:#e3dfd6;--accent:" + v.Accent + ";--accent-ink:#fff;--accent-soft:#f6e7df;--code-bg:#f1eee7;--focus:#1f5fbf;--danger:#b3261e}", "dark": ":root{color-scheme:dark;--paper:#17181c;--paper-raised:#1f2025;--ink:#ebe7df;--ink-soft:#a9a49a;--rule:#34353b;--accent:" + v.DarkAccent + ";--accent-ink:#17181c;--accent-soft:#3a2a23;--code-bg:#24252b;--focus:#8ab4ff;--danger:#ff8a80}"}},
	} {
		rule, ok := option.rules[option.key]
		if !ok {
			return "", errors.New("Choose one of the listed appearance options.")
		}
		out.WriteString(rule + "\n")
	}
	return out.String(), nil
}

// CSS resolves the current stylesheet independently of cached page HTML.
func CSS(r *web.Request) *web.Response {
	s := laravel.ServicesOf[*service](r)
	st, _, err := s.read()
	css, renderErr := s.render(st.Active)
	if err != nil || renderErr != nil {
		css, _ = s.render(nil)
	}
	return web.Text(css).WithHeader("Content-Type", "text/css; charset=utf-8").WithHeader("Cache-Control", "no-store")
}

func problem(status int, msg string) *web.Response {
	return web.JSON(map[string]string{"error": msg}).WithStatus(status)
}

// Manage requires both the configured host and a named authenticated editor.
func Manage(r *web.Request) *web.Response {
	s := laravel.ServicesOf[*service](r)
	return s.handle(r).WithHeader("Cache-Control", "private, no-store").WithHeader("X-Frame-Options", "DENY")
}

// Allowed controls discovery and enforcement with the same policy.
func Allowed(ctx context.Context) bool {
	s := laravel.ServicesOf[*service](ctx)
	u := models.CurrentUser(ctx)
	return s.editor != "" && u != nil && strings.EqualFold(u.Email, s.editor)
}

func (s *service) defaults() *Settings {
	v := &Settings{"#b4441c", "#f0895c", "sans", 40, "regular", "mark", "default", "inline", "inline", "auto"}
	css, err := s.render(nil)
	if err != nil {
		return v
	}
	m := regexp.MustCompile(`(?s)--accent: (#[a-fA-F0-9]{6});.*?--measure: ([0-9]+)rem;.*?--font-(sans|serif).*?--accent: (#[a-fA-F0-9]{6});`).FindStringSubmatch(css)
	if m != nil {
		v.Accent = m[1]
		v.Measure, _ = strconv.Atoi(m[2])
		v.Headings = m[3]
		v.DarkAccent = m[4]
	}
	return v
}

func (s *service) handle(r *web.Request) *web.Response {
	if !Allowed(r) || s.host == "" || !strings.EqualFold(s.host, r.Host) {
		return problem(403, "Appearance access is disabled for this account or host.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, version, err := s.read()
	if err != nil {
		return problem(500, "Check the saved appearance file.")
	}
	if r.Method == "GET" {
		v := st.Active
		if v == nil {
			v = s.defaults()
		}
		return web.View("appearance", map[string]any{"Version": version, "Settings": v})
	}
	type request struct {
		Action  string `json:"action"`
		Version string `json:"version"`
		Settings
	}
	form, err := r.Bind[request]()
	if err != nil {
		return problem(422, "Check the form values.")
	}
	if form.Version != version {
		return problem(409, "The design changed. Reload before editing.")
	}
	next := &form.Settings
	switch form.Action {
	case "apply", "preview":
	case "reset":
		next = nil
	case "rollback":
		if !st.Undo {
			return problem(409, "No previous design is available.")
		}
		next = st.Previous
	default:
		return problem(422, "Choose a valid action.")
	}
	css, err := s.render(next)
	if err != nil {
		return problem(422, err.Error())
	}
	message := "Preview ready."
	if form.Action != "preview" {
		if s.save(state{next, st.Active, true, st.Generation + 1}) != nil {
			return problem(500, "Could not save appearance. Check storage permissions.")
		}
		_, version, err = s.read()
		if err != nil {
			return problem(500, "Reload to verify the saved design.")
		}
		message = "Appearance saved."
	}
	return web.JSON(map[string]string{"css": css, "version": version, "message": message})
}
