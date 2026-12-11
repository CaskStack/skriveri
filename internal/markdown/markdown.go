// Package markdown renders Markdown to HTML for Skriveri's public site,
// with GitHub Flavored Markdown (tables, strikethrough, autolinks, and task
// lists), and keeps a bounded cache of what it renders.
package markdown

import (
	"bytes"
	"container/list"
	"fmt"
	"hash/fnv"
	"html/template"
	"sync"
	"sync/atomic"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

// CacheSize is how many rendered Markdown values a Renderer keeps in
// memory. The least recently used value goes first.
const CacheSize = 1024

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

	return &Renderer{md: goldmark.New(opts...), cache: newCache(CacheSize)}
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
// for the same key and source. key names the value, such as an entry's ID,
// field, and update time; the source's hash is added to it, so a changed
// value never gets stale HTML even when its update time did not change.
func (m *Renderer) RenderCached(key, src string) (template.HTML, error) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(src))
	key = fmt.Sprintf("%s\x00%d:%x", key, len(src), h.Sum64())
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

// cache is a bounded, concurrency-safe least-recently-used cache of
// rendered HTML.
type cache struct {
	mu    sync.Mutex
	max   int
	order *list.List // of *cached, most recently used first
	items map[string]*list.Element
}

type cached struct {
	key  string
	html template.HTML
}

func newCache(max int) *cache {
	return &cache{max: max, order: list.New(), items: map[string]*list.Element{}}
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
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		el.Value.(*cached).html = html
		c.order.MoveToFront(el)
		return
	}
	c.items[key] = c.order.PushFront(&cached{key: key, html: html})
	for c.order.Len() > c.max {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.items, oldest.Value.(*cached).key)
	}
}
