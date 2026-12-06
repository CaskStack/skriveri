package skriveri

import (
	"bytes"
	"container/list"
	"fmt"
	"hash/fnv"
	"html/template"
	"sync"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

// markdownCacheSize is how many rendered Markdown values a CMS keeps in
// memory. The least recently used value goes first.
const markdownCacheSize = 1024

// markdown renders Markdown to HTML, with GitHub Flavored Markdown (tables,
// strikethrough, autolinks, and task lists), and caches what it renders.
type markdown struct {
	md    goldmark.Markdown
	cache *htmlCache
}

// newMarkdown returns a renderer. Unless unsafe is true, raw HTML in the
// Markdown is left out of the output and links with dangerous schemes such
// as javascript: are dropped, so content written by agents or untrusted
// editors cannot inject script into a page.
func newMarkdown(unsafe bool) *markdown {
	var opts []goldmark.Option
	opts = append(opts, goldmark.WithExtensions(extension.GFM))
	if unsafe {
		opts = append(opts, goldmark.WithRendererOptions(html.WithUnsafe()))
	}

	return &markdown{md: goldmark.New(opts...), cache: newHTMLCache(markdownCacheSize)}
}

// render converts src to HTML.
func (m *markdown) render(src string) (template.HTML, error) {
	var buf bytes.Buffer
	if err := m.md.Convert([]byte(src), &buf); err != nil {
		return "", fmt.Errorf("skriveri: cannot render Markdown: %w", err)
	}

	return template.HTML(buf.String()), nil
}

// renderCached converts src to HTML, reusing what an earlier call rendered
// for the same key and source. key names the value, such as an entry's ID,
// field, and update time; the source's hash is added to it, so a changed
// value never gets stale HTML even when its update time did not change.
func (m *markdown) renderCached(key, src string) (template.HTML, error) {
	h := fnv.New64a()
	_, _ = h.Write([]byte(src))
	key = fmt.Sprintf("%s\x00%d:%x", key, len(src), h.Sum64())
	if out, ok := m.cache.get(key); ok {
		return out, nil
	}
	out, err := m.render(src)
	if err != nil {
		return "", err
	}
	m.cache.put(key, out)

	return out, nil
}

// Markdown renders Markdown to HTML as the public site's views show it:
// GitHub Flavored Markdown, with raw HTML left out unless
// [Config.UnsafeMarkdownHTML] is on. It is what views call as
// skriveriMarkdown.
func (c *CMS) Markdown(src string) (template.HTML, error) {
	if c.site == nil {
		return "", errNotRegistered
	}

	return c.site.markdown.renderCached("", src)
}

// htmlCache is a bounded, concurrency-safe least-recently-used cache of
// rendered HTML.
type htmlCache struct {
	mu    sync.Mutex
	max   int
	order *list.List // of *cached, most recently used first
	items map[string]*list.Element
}

type cached struct {
	key  string
	html template.HTML
}

func newHTMLCache(max int) *htmlCache {
	return &htmlCache{max: max, order: list.New(), items: map[string]*list.Element{}}
}

func (c *htmlCache) get(key string) (template.HTML, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return "", false
	}
	c.order.MoveToFront(el)

	return el.Value.(*cached).html, true
}

func (c *htmlCache) put(key string, html template.HTML) {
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
