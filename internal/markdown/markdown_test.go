package markdown_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/internal/markdown"
	"github.com/caskstack/skriveri/internal/sharedcache"
)

func TestRawHTMLIsLeftOutUnlessUnsafe(t *testing.T) {
	t.Parallel()
	src := "Hi <script>alert(1)</script> [x](javascript:alert(1))"
	safe, err := markdown.New(false).Render(src)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(safe), "<script>") || strings.Contains(string(safe), "javascript:") {
		t.Errorf("safe output = %q, want no script or javascript: link", safe)
	}
	unsafe, err := markdown.New(true).Render(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unsafe), "<script>") {
		t.Errorf("unsafe output = %q, want the raw HTML", unsafe)
	}
}

func TestRenderCachedFollowsTheSource(t *testing.T) {
	t.Parallel()
	m := markdown.New(false)
	first, err := m.RenderCached(context.Background(), "entry/body", "# One")
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.RenderCached(context.Background(), "entry/body", "# Two")
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.Contains(string(second), "Two") {
		t.Errorf("a changed source under the same key rendered %q, then %q", first, second)
	}
	// More values than the cache holds still render correctly.
	for i := range markdown.CacheSize + 10 {
		key := strconv.Itoa(i)
		if _, err := m.RenderCached(context.Background(), key, "*"+key+"*"); err != nil {
			t.Fatal(err)
		}
	}
	again, err := m.RenderCached(context.Background(), "entry/body", "# One")
	if err != nil || again != first {
		t.Errorf("RenderCached = %q, %v; want %q", again, err, first)
	}
}

// Two sources of the same length with the same FNV-1a 64-bit hash, which
// the cache once keyed renders by, never share a render, whatever the
// caller's key.
func TestRenderCachedNeverAnswersWithAnotherSource(t *testing.T) {
	t.Parallel()
	const a, b = "9eb6c53a048cee9e", "aa0a79c4f9ff3e5c"
	m := markdown.New(false)
	for _, key := range []string{"", "entry/body"} {
		first, err := m.RenderCached(context.Background(), key, a)
		if err != nil {
			t.Fatal(err)
		}
		second, err := m.RenderCached(context.Background(), key, b)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(first), a) || !strings.Contains(string(second), b) {
			t.Errorf("key %q: %q rendered %q, then %q rendered %q", key, a, first, b, second)
		}
	}
}

// A context marked by sharedcache.Bypass renders without reading or
// writing the cache.
func TestRenderCachedBypassesTheCacheWhenTheContextSaysSo(t *testing.T) {
	t.Parallel()
	m := markdown.New(false)
	if _, err := m.RenderCached(context.Background(), "k", "*shared*"); err != nil {
		t.Fatal(err)
	}
	values, size := m.Cached()
	renders := m.Renders()
	private := sharedcache.Bypass(context.Background())
	for _, src := range []string{"*shared*", "*private*", "*private*"} {
		out, err := m.RenderCached(private, "k", src)
		if err != nil || !strings.Contains(string(out), strings.Trim(src, "*")) {
			t.Fatalf("RenderCached(%q) = %q, %v", src, out, err)
		}
	}
	if got := m.Renders() - renders; got != 3 {
		t.Errorf("bypassing renders = %d, want 3", got)
	}
	if v, b := m.Cached(); v != values || b != size {
		t.Errorf("the cache went from %d values (%d bytes) to %d (%d)", values, size, v, b)
	}
	// The shared value is still answered from the cache.
	renders = m.Renders()
	if _, err := m.RenderCached(context.Background(), "k", "*shared*"); err != nil || m.Renders() != renders {
		t.Errorf("the shared value was rendered again: %v", err)
	}
}

// The cache holds at most CacheBytes, and keeps no value too big for it.
func TestTheCacheIsBoundedInBytes(t *testing.T) {
	t.Parallel()
	m := markdown.New(false)
	big := strings.Repeat("word ", markdown.CacheBytes/16/5+1)
	if _, err := m.RenderCached(context.Background(), "big", big); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Cached(); v != 0 {
		t.Errorf("a value over a sixteenth of the cache was kept")
	}
	half := strings.Repeat("x", markdown.CacheBytes/32)
	for i := range 40 {
		if _, err := m.RenderCached(context.Background(), strconv.Itoa(i), half); err != nil {
			t.Fatal(err)
		}
	}
	if v, b := m.Cached(); b > markdown.CacheBytes || v >= 40 {
		t.Errorf("the cache holds %d values, %d bytes; the bound is %d bytes", v, b, markdown.CacheBytes)
	}
}
