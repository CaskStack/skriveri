package skriveri

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStaticCacheLimitsAndGeneration(t *testing.T) {
	t.Parallel()
	c := New()
	now := time.Now()
	cache := &c.static
	k := pageKey{path: "/blog"}
	_, generation := cache.get(k, now)
	c.ClearStaticCache()
	page := cachedPage{k, "stale", now.Add(time.Hour)}
	if cache.put(page, generation) {
		t.Fatal("a render from before a save repopulated the cache")
	}
	_, generation = cache.get(k, now)
	for i := range maxStaticPages {
		cache.put(cachedPage{pageKey{path: strconv.Itoa(i)}, "html", now.Add(time.Minute)}, generation)
	}
	cache.get(pageKey{path: "0"}, now)
	cache.put(page, generation)
	if len(cache.pages) != maxStaticPages || cache.pages[pageKey{path: "0"}] == nil || cache.pages[pageKey{path: "1"}] != nil {
		t.Fatal("least recently used page was not evicted")
	}
	body := strings.Repeat("x", maxStaticBody)
	for i := range maxStaticBytes/maxStaticBody + 2 {
		cache.put(cachedPage{pageKey{path: strconv.Itoa(i)}, body, now.Add(time.Hour)}, generation)
	}
	if cache.bytes != maxStaticBytes || len(cache.pages) != maxStaticBytes/maxStaticBody {
		t.Fatal("body budget not enforced")
	}
	if got, _ := cache.get(pageKey{path: "6"}, now.Add(time.Hour)); got != "" {
		t.Fatal("expired page served")
	}
}
