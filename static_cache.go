package skriveri

import (
	"bytes"
	"container/list"
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/vite"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/internal/sharedcache"
)

const (
	maxStaticPages = 256
	maxStaticBytes = 16 << 20
	maxStaticBody  = 1 << 20
	staticHeader   = "X-Skriveri-Cache"
)

// A CMS owns a bounded LRU. Keep immutable bodies only. Middleware still
// runs on every request and attaches its own headers and session cookies.
type pageCache struct {
	mu         sync.Mutex
	generation uint64
	pages      map[pageKey]*list.Element
	order      list.List
	bytes      int
}

type pageKey struct {
	secure                                   bool
	host, site, route, path, query, language string
	ttl                                      time.Duration
}

type cachedPage struct {
	key     pageKey
	body    string
	expires time.Time
}

// ClearStaticCache invalidates every cached public page of this CMS,
// including renders still in progress. Call it when an external data source
// or a template changes. It affects only the current process.
func (c *CMS) ClearStaticCache() {
	p := &c.static
	p.mu.Lock()
	defer p.mu.Unlock()
	p.generation++
	p.pages = nil
	p.order.Init()
	p.bytes = 0
}

// WithoutStaticCache marks a request to skip reading and populating the
// HTML cache. Apply it in middleware before the public handler runs.
func WithoutStaticCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, skipStatic{}, true)
}

type skipStatic struct{}

func (p *pageCache) remove(el *list.Element) {
	page := el.Value.(cachedPage)
	p.bytes -= len(page.body)
	delete(p.pages, page.key)
	p.order.Remove(el)
}

func (p *pageCache) get(k pageKey, now time.Time) (string, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if el := p.pages[k]; el != nil {
		page := el.Value.(cachedPage)
		if now.Before(page.expires) {
			p.order.MoveToFront(el)
			return page.body, p.generation
		}
		p.remove(el)
	}
	return "", p.generation
}

// A save that races a slow view must win. Do not let an earlier render
// refill a cleared cache or overwrite a fresher concurrent result.
func (p *pageCache) put(page cachedPage, generation uint64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if generation != p.generation {
		return false
	}
	if p.pages == nil {
		p.pages = make(map[pageKey]*list.Element)
	}
	if el := p.pages[page.key]; el != nil {
		if !el.Value.(cachedPage).expires.Before(page.expires) {
			return true
		}
		p.remove(el)
	}
	p.pages[page.key] = p.order.PushFront(page)
	p.bytes += len(page.body)
	for len(p.pages) > maxStaticPages || p.bytes > maxStaticBytes {
		p.remove(p.order.Back())
	}
	return true
}

func staticRequest(r *web.Request) bool {
	if r.Method != http.MethodGet || r.ContentLength != 0 || r.URL.ForceQuery || r.URL.User != nil ||
		r.Route().JSON || r.IsAJAX() || r.WantsJSON() || r.IsJSON() || r.IsPrefetch() ||
		sharedcache.Bypassed(r) || r.Value(skipStatic{}) == true || db.InTransaction(r) ||
		auth.ID(r) != "" || len(r.Cookies()) != 0 || vite.CSPNonce(r) != "" {
		return false
	}
	if _, ok := ActorFrom(r); ok {
		return false
	}
	if r.HasSession() && (len(r.Session().All()) > 0 || len(r.Session().ErrorBags()) > 0) {
		return false
	}
	for _, key := range []string{"Cookie", "Authorization", "Proxy-Authorization", "X-Inertia", "X-CSRF-Token", "X-XSRF-Token", "Range", "If-Range", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since", "Pragma"} {
		if len(r.Header.Values(key)) != 0 {
			return false
		}
	}
	for _, value := range r.Header.Values("Cache-Control") {
		for directive := range strings.SplitSeq(strings.ToLower(value), ",") {
			v := strings.TrimSpace(directive)
			if v == "no-cache" || v == "no-store" || v == "max-age=0" {
				return false
			}
		}
	}
	// Only canonical pagination URLs are eligible. This also excludes
	// malformed, duplicated, empty and encoded preview parameters.
	if raw := r.URL.RawQuery; raw != "" {
		page, ok := strings.CutPrefix(raw, "page=")
		if !ok || page == "" || page[0] == '0' {
			return false
		}
		if _, err := strconv.ParseUint(page, 10, 31); err != nil {
			return false
		}
	}
	return true
}

func staticResponse(r *web.Request, res *web.Response) bool {
	if res.Status != http.StatusOK || res.Cause() != nil || len(res.Cookies()) != 0 ||
		len(res.Header) != 1 || res.Header.Get("Content-Type") != "text/html; charset=utf-8" ||
		len(res.Body) == 0 || len(res.Body) > maxStaticBody || staticDynamic(r) {
		return false
	}
	if r.HasSession() {
		for _, value := range []string{r.Session().Token(), r.Session().ID()} {
			if value != "" && bytes.Contains(res.Body, []byte(value)) {
				return false
			}
		}
	}
	if id := r.ID(); id != "" && bytes.Contains(res.Body, []byte(id)) {
		return false
	}
	html := bytes.ToLower(res.Body)
	return !bytes.Contains(html, []byte("<form")) && !bytes.Contains(html, []byte("nonce="))
}

func (c *CMS) staticLookup(r *web.Request, ttl time.Duration) (*web.Response, func(*web.Response) *web.Response) {
	if ttl <= 0 || c.cfg.Store != nil || !staticRequest(r) {
		return nil, nil
	}
	// A real transaction may be supplied as the default database, even
	// when the request has no explicit connection. AsCommitted test
	// transactions have no outside pool and behave like committed writes.
	if c.usesDatabase() {
		var ctx context.Context = r
		if c.cfg.DatabaseConnection != "" {
			ctx = db.Connection(ctx, c.cfg.DatabaseConnection)
		}
		conn := db.From(ctx)
		if conn.InTransaction() && db.From(db.Outside(conn.Context(ctx))) != conn {
			return nil, nil
		}
	}
	site, err := c.scopeSite(r, "")
	if err != nil || c.checkSite(r, site) != nil {
		return nil, nil
	}
	key := pageKey{secure: r.IsSecure(), host: r.Host, site: site, route: r.Route().Name, path: r.URL.EscapedPath(), query: r.URL.RawQuery, language: normalizeLanguage(r.Header.Values("Accept-Language")), ttl: ttl}
	if len(key.host)+len(key.site)+len(key.route)+len(key.path)+len(key.language)+len(key.query) > 8192 {
		return nil, nil
	}
	now := clockNow(r)
	body, gen := c.static.get(key, now)
	if body != "" {
		return web.HTML(body).WithHeader(staticHeader, "HIT"), nil
	}
	return nil, func(res *web.Response) *web.Response {
		return res.Then(func(req *web.Request, rendered *web.Response) error {
			if !staticRequest(req) || !staticResponse(req, rendered) {
				return nil
			}
			expires := now.Add(ttl)
			if d := staticDeadline(req); !d.IsZero() && d.Before(expires) {
				expires = d
			}
			if clockNow(req).Before(expires) && c.static.put(cachedPage{key: key, body: string(rendered.Body), expires: expires}, gen) {
				rendered.Header.Set(staticHeader, "MISS")
			}
			return nil
		})
	}
}

// normalizeLanguage reduces Accept-Language to its meaning: lower-case tags
// without whitespace, ordered by weight (ties keep header order), with
// default weights and trailing zeros dropped, so equivalent spellings from
// different browsers share a cached page. Anything it cannot parse is kept
// verbatim, which only costs a cache hit, never a wrong page.
func normalizeLanguage(values []string) string {
	raw := strings.Join(values, ",")
	if raw == "" {
		return ""
	}
	type item struct {
		tag string
		q   float64
	}
	var items []item
	for part := range strings.SplitSeq(raw, ",") {
		tag, params, _ := strings.Cut(part, ";")
		tag = strings.ToLower(strings.TrimSpace(tag))
		if tag == "" {
			continue
		}
		q := 1.0
		if params = strings.ReplaceAll(strings.ToLower(params), " ", ""); params != "" {
			v, ok := strings.CutPrefix(params, "q=")
			f, err := strconv.ParseFloat(v, 64)
			if !ok || err != nil || f < 0 || f > 1 {
				return raw
			}
			q = f
		}
		items = append(items, item{tag, q})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].q > items[j].q })
	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(it.tag)
		if it.q != 1 {
			b.WriteString(";q=" + strconv.FormatFloat(it.q, 'f', -1, 64))
		}
	}
	return b.String()
}
