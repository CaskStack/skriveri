// Package markdown renders Markdown to HTML for Skriveri's public site,
// with GitHub Flavored Markdown (tables, strikethrough, autolinks, and task
// lists), and keeps a bounded cache of what it renders.
package markdown

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"fmt"
	"html/template"
	"sync"
	"sync/atomic"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"

	"github.com/caskstack/skriveri/internal/sharedcache"
)

// CacheSize is how many rendered Markdown values a Renderer keeps in
// memory, and CacheBytes how many bytes of keys and HTML, counting
// [EntryOverhead] for each value, whichever limit is reached first. The
// least recently used value goes first. A value that would count for more
// than a sixteenth of CacheBytes is rendered every time instead of being
// kept, so one huge value cannot empty the cache.
const (
	CacheSize  = 1024
	CacheBytes = 32 << 20
)

// EntryOverhead is what a cached value costs besides the bytes of its key
// (the caller's key and the 32-byte SHA-256 digest of its source) and of
// its HTML: the list element, the map entry, and the strings' headers,
// rounded up.
const EntryOverhead = 192

// Renderer renders Markdown to HTML and caches what it renders. It is safe
// for concurrent use.
type Renderer struct {
	md      goldmark.Markdown
	cache   *cache
	renders atomic.Int64
}

// Renders returns how many times the renderer has converted Markdown, as
// opposed to answering from its cache.
func (m *Renderer) Renders() int64 { return m.renders.Load() }

// New returns a renderer. Unless unsafe is true, raw HTML in the Markdown
// is left out of the output and links with dangerous schemes such as
// javascript: are dropped, so content written by agents or untrusted
// editors cannot inject script into a page.
func New(unsafe bool) *Renderer {
	var opts []goldmark.Option
	opts = append(opts, goldmark.WithExtensions(extension.GFM))
	if unsafe {
		opts = append(opts, goldmark.WithRendererOptions(html.WithUnsafe()))
	}

	return &Renderer{md: goldmark.New(opts...), cache: newCache(CacheSize, CacheBytes)}
}

// Render converts src to HTML.
func (m *Renderer) Render(src string) (template.HTML, error) {
	m.renders.Add(1)
	var buf bytes.Buffer
	if err := m.md.Convert([]byte(src), &buf); err != nil {
		return "", fmt.Errorf("skriveri: cannot render Markdown: %w", err)
	}

	return template.HTML(buf.String()), nil
}

// RenderCached converts src to HTML, reusing what an earlier call rendered
// for the same key and the same source. key names the value, such as an
// entry's ID, field, and update time, or is empty; the cache finds a
// render by key and by the SHA-256 digest of src, so it never returns the
// HTML of another source: not for a changed value whose update time did
// not change, and not for a source crafted to collide with another, which
// a non-cryptographic hash would allow.
//
// When ctx is marked by [sharedcache.Bypass], as a request showing a live
// preview is, the cache is neither read nor written: src is rendered, and
// the cache is left as it was.
func (m *Renderer) RenderCached(ctx context.Context, key, src string) (template.HTML, error) {
	if sharedcache.Bypassed(ctx) {
		return m.Render(src)
	}
	sum := sha256.Sum256([]byte(src))
	key = key + "\x00" + string(sum[:])
	if out, ok := m.cache.get(key); ok {
		return out, nil
	}
	out, err := m.Render(src)
	if err != nil {
		return "", err
	}
	m.cache.put(key, out)

	return out, nil
}

// Cached returns how many rendered values the renderer keeps, and the
// bytes they count against [CacheBytes].
func (m *Renderer) Cached() (values int, bytes int64) {
	return m.cache.size()
}

// cache is a bounded, concurrency-safe least-recently-used cache of
// rendered HTML.
type cache struct {
	mu       sync.Mutex
	max      int
	maxBytes int64
	bytes    int64
	order    *list.List // of *cached, most recently used first
	items    map[string]*list.Element
}

type cached struct {
	key  string
	html template.HTML
}

// cost is what a value counts against the cache's bytes.
func (c *cached) cost() int64 {
	return int64(len(c.key)+len(c.html)) + EntryOverhead
}

func newCache(max int, maxBytes int64) *cache {
	return &cache{max: max, maxBytes: maxBytes, order: list.New(), items: map[string]*list.Element{}}
}

func (c *cache) get(key string) (template.HTML, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return "", false
	}
	c.order.MoveToFront(el)

	return el.Value.(*cached).html, true
}

func (c *cache) put(key string, html template.HTML) {
	item := &cached{key: key, html: html}
	if item.cost() > c.maxBytes/16 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		old := el.Value.(*cached)
		c.bytes += item.cost() - old.cost()
		el.Value = item
		c.order.MoveToFront(el)
	} else {
		c.items[key] = c.order.PushFront(item)
		c.bytes += item.cost()
	}
	for c.order.Len() > c.max || c.bytes > c.maxBytes {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		old := oldest.Value.(*cached)
		delete(c.items, old.key)
		c.bytes -= old.cost()
	}
}

func (c *cache) size() (int, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.order.Len(), c.bytes
}
