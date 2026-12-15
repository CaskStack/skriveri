package content

import (
	"fmt"
	"path"
	"strings"
	"unicode"
)

// Collection is a named set of entries, such as "blog" or "pages".
type Collection struct {
	// Handle identifies the collection. It is the file name, not a YAML key.
	Handle string `yaml:"-"`
	// Title is the collection's human-readable name.
	Title string `yaml:"title,omitempty"`
	// Blueprint is the handle of the blueprint entries use. When empty, the
	// collection's own handle is used; see [Collection.BlueprintHandle].
	Blueprint string `yaml:"blueprint,omitempty"`
	// Route is an optional URL pattern for entries, such as "/blog/{slug}".
	Route string `yaml:"route,omitempty"`
	// Tree enables ordered pages with nested URLs for this collection.
	Tree bool `yaml:"tree,omitempty"`
	// Sites lists the handles of the sites the collection's entries may
	// be in, for an extension that partitions content by site; see
	// [Collection.InSite]. Empty means the default site only.
	Sites []string `yaml:"sites,omitempty"`
	// Dated collections give their entries a publication date.
	Dated bool `yaml:"dated,omitempty"`
	// Sort is the default order of entries; see [Collection.Query].
	Sort []Order `yaml:"sort,omitempty"`
	// Revisions turns on the history of the collection's entries: every
	// change is recorded as a revision, which can be compared and
	// restored. Off unless set.
	Revisions bool `yaml:"revisions,omitempty"`
	// RevisionsKeep is how many revisions of each entry are kept; older
	// ones are pruned when a new one is recorded. Nil means
	// [DefaultRevisionsKeep], and 0 keeps every revision. See
	// [Collection.KeepRevisions].
	RevisionsKeep *int `yaml:"revisions_keep,omitempty"`
}

// KeepRevisions returns how many revisions of each entry are kept: the
// RevisionsKeep setting, [DefaultRevisionsKeep] when it is not set, or 0
// for all of them.
func (c *Collection) KeepRevisions() int {
	return keepRevisions(c.RevisionsKeep)
}

// BlueprintHandle returns the handle of the collection's blueprint: the
// Blueprint field, or the collection's handle when that is empty.
func (c *Collection) BlueprintHandle() string {
	if c.Blueprint != "" {
		return c.Blueprint
	}
	return c.Handle
}

// Query returns a query for the collection's entries in its default order.
func (c *Collection) Query() EntryQuery {
	q := NewQuery(c.Handle)
	q.Orders = append([]Order(nil), c.Sort...)
	return q
}

// Clone returns a copy of c.
func (c *Collection) Clone() *Collection {
	if c == nil {
		return nil
	}
	cp := *c
	cp.Sort = append([]Order(nil), c.Sort...)
	cp.Sites = append([]string(nil), c.Sites...)
	cp.RevisionsKeep = cloneInt(c.RevisionsKeep)
	return &cp
}

// Check validates the collection's definition: its handle, blueprint
// handle, route, and default sort. It returns a *ConfigError.
func (c *Collection) Check() error {
	cerr := &ConfigError{Kind: "collection", Handle: c.Handle}
	if !ValidHandle(c.Handle) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("handle %q is invalid: %s", c.Handle, HandleRule))
	}
	if c.Blueprint != "" && !ValidHandle(c.Blueprint) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("blueprint %q is not a valid handle: %s", c.Blueprint, HandleRule))
	}
	if c.Route != "" && !strings.HasPrefix(c.Route, "/") {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("route %q must start with \"/\", such as \"/blog/{slug}\"", c.Route))
	}
	if c.Tree && c.Route != "" && !validTreeRoute(c.Route) {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("route %q: use a static prefix and a single /{slug} at the end of a tree route, such as /pages/{slug}, or omit the route", c.Route))
	}
	if c.RevisionsKeep != nil && *c.RevisionsKeep < 0 {
		cerr.Problems = append(cerr.Problems, fmt.Sprintf("revisions_keep is %d: use how many revisions of each entry to keep, such as 50, or 0 to keep them all", *c.RevisionsKeep))
	}
	cerr.Problems = append(cerr.Problems, checkSiteList(c.Sites)...)
	for i, o := range c.Sort {
		if err := o.check(); err != nil {
			cerr.Problems = append(cerr.Problems, fmt.Sprintf("sort %d: %v", i, err))
		}
	}
	if len(cerr.Problems) > 0 {
		return cerr
	}
	return nil
}

func validTreeRoute(route string) bool {
	prefix, ok := strings.CutSuffix(route, "/{slug}")
	return ok && path.Clean(route) == route && !strings.ContainsAny(prefix, "{}?#%\\") && strings.IndexFunc(prefix, unicode.IsSpace) < 0 && strings.IndexFunc(prefix, unicode.IsControl) < 0
}
