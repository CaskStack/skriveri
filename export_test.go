package skriveri

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/web"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// WrapStore opens c's content store and replaces it with wrap's result, so
// a test can count or interleave the reads and writes the CMS makes.
func WrapStore(c *CMS, wrap func(storage.Store) storage.Store) error {
	s, err := c.Store()
	if err != nil {
		return err
	}
	c.storeMu.Lock()
	c.store = wrap(s)
	c.storeMu.Unlock()

	return nil
}

// SetWarn makes c send the warnings it would log to warn.
func SetWarn(c *CMS, warn func(msg string)) { c.warn = warn }

// SetExportPageSize makes exports read n submissions at a time.
func SetExportPageSize(c *CMS, n int) { c.forms.exportPage = n }

// RunPruneJob runs the scheduled job that prunes submissions.
func RunPruneJob(ctx context.Context) error { return pruneSubmissionsJob{}.Handle(ctx) }

// FakeUploads is an uploads seam that records its calls, as the one the
// uploads feature installs does; install it with [SetUploads].
type FakeUploads struct {
	mu sync.Mutex
	// KeepErr is returned by keep when set.
	KeepErr error
	// Path is put in each kept file's value when set, as a seam that
	// stores files would.
	Path string
	// MovePath, when set, makes finalize move each file that has no path
	// yet to the assets under it, as a seam that stores files would, and
	// record "move <name>".
	MovePath string
	// FinalizeErr is returned by finalize when set.
	FinalizeErr error
	// Calls lists what was asked, such as "keep contact/ID file.txt".
	Calls []string
}

// SetUploads installs u as the uploads seam of c.
func SetUploads(c *CMS, u *FakeUploads) { c.forms.uploads = u }

func (u *FakeUploads) record(s string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.Calls = append(u.Calls, s)
}

// Recorded returns the calls so far.
func (u *FakeUploads) Recorded() []string {
	u.mu.Lock()
	defer u.mu.Unlock()

	return append([]string(nil), u.Calls...)
}

func (u *FakeUploads) keep(_ context.Context, form *content.Form, id string, uploads []pendingUpload) (map[string][]map[string]any, error) {
	if u.KeepErr != nil {
		return nil, u.KeepErr
	}
	out := map[string][]map[string]any{}
	for _, up := range uploads {
		for _, f := range up.Files {
			u.record("keep " + form.Handle + "/" + id + " " + up.Field.Handle + " " + f.Name)
			v := map[string]any{"name": f.Name, "size": f.Size, "type": content.AssetMIME(content.AssetExtension(f.Name))}
			if u.Path != "" {
				v["path"] = u.Path + "/" + f.Name
			}
			out[up.Field.Handle] = append(out[up.Field.Handle], v)
		}
	}

	return out, nil
}

func (u *FakeUploads) finalize(_ context.Context, form *content.Form, s *content.Submission) (map[string][]map[string]any, error) {
	u.record("finalize " + form.Handle + "/" + s.ID)
	if u.FinalizeErr != nil {
		return nil, u.FinalizeErr
	}
	if u.MovePath == "" {
		return nil, nil
	}
	out := map[string][]map[string]any{}
	for k, v := range s.Data {
		var items []map[string]any
		switch list := v.(type) {
		case []map[string]any:
			items = list
		case []any:
			for _, it := range list {
				m, ok := it.(map[string]any)
				if !ok {
					items = nil
					break
				}
				items = append(items, m)
			}
		}
		for _, it := range items {
			moved := map[string]any{}
			for ik, iv := range it {
				moved[ik] = iv
			}
			if p, _ := moved["path"].(string); p == "" {
				name, _ := moved["name"].(string)
				moved["path"] = u.MovePath + "/" + name
				u.record("move " + name)
			}
			out[k] = append(out[k], moved)
		}
	}

	return out, nil
}

func (u *FakeUploads) discard(_ context.Context, form, id string) error {
	u.record("discard " + form + "/" + id)

	return nil
}

func (u *FakeUploads) discardForm(_ context.Context, form string) error {
	u.record("discardForm " + form)

	return nil
}

func (u *FakeUploads) expire(_ context.Context, form string, _ time.Time, keep map[string]bool) (int, error) {
	u.record("expire " + form)
	for _, id := range sortedKeys(keep) {
		u.record("expire keeps " + form + "/" + id)
	}

	return 0, nil
}

func (u *FakeUploads) expireOrphans(_ context.Context, live []string, _ time.Time) (int, error) {
	u.record("expireOrphans " + strings.Join(live, ","))

	return 0, nil
}

// MarkdownRenders returns how many times the public site has converted
// Markdown, as opposed to reusing what it cached.
func MarkdownRenders(c *CMS) int64 { return c.site.markdown.Renders() }

// MarkdownCached returns how many rendered values the public site's
// Markdown cache holds.
func MarkdownCached(c *CMS) int {
	n, _ := c.site.markdown.Cached()

	return n
}

// OrderedJSONForTest writes v as a revision's old or new value of field f
// is, for the tests of its key order.
func OrderedJSONForTest(f content.Field, v any) ([]byte, error) {
	return json.Marshal(orderedValue(nil, f, v))
}

// PreviewIndex returns the tokens an owner's index of previews holds,
// expired ones included, as the cache keeps them.
func PreviewIndex(ctx context.Context, owner string) ([]string, error) {
	var out []string
	err := withCache(func() error {
		stored, _, err := cache.Get[[]previewIndexEntry](ctx, previewOwnerIndexKey(owner))
		for _, e := range stored {
			out = append(out, e.Token)
		}

		return err
	})

	return out, err
}

// MarkPreview marks res as markPreview marks a response a preview changed.
func MarkPreview(res *web.Response) { markPreview(res) }

// HoldImageTransforms takes every image transform slot of c until the
// returned function runs, as a long cold render would.
func HoldImageTransforms(c *CMS) func() {
	c.imageOnce.Do(func() { c.imageSlots = make(chan struct{}, maxImageTransforms) })
	for range cap(c.imageSlots) {
		c.imageSlots <- struct{}{}
	}
	return func() {
		for range cap(c.imageSlots) {
			<-c.imageSlots
		}
	}
}

// CommandNames returns the names of the console commands c registers, so a
// test can check that each one is accounted for.
func CommandNames(c *CMS) []string {
	var names []string
	for _, cmd := range c.commands() {
		names = append(names, cmd.Name())
	}

	return names
}
