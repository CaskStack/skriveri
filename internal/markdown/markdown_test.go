package markdown_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/caskstack/skriveri/internal/markdown"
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
	first, err := m.RenderCached("entry/body", "# One")
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.RenderCached("entry/body", "# Two")
	if err != nil {
		t.Fatal(err)
	}
	if first == second || !strings.Contains(string(second), "Two") {
		t.Errorf("a changed source under the same key rendered %q, then %q", first, second)
	}
	// More values than the cache holds still render correctly.
	for i := range markdown.CacheSize + 10 {
		key := strconv.Itoa(i)
		if _, err := m.RenderCached(key, "*"+key+"*"); err != nil {
			t.Fatal(err)
		}
	}
	again, err := m.RenderCached("entry/body", "# One")
	if err != nil || again != first {
		t.Errorf("RenderCached = %q, %v; want %q", again, err, first)
	}
}
