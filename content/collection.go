package content

import (
	"fmt"
	"strings"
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
	// Dated collections give their entries a publication date.
	Dated bool `yaml:"dated,omitempty"`
	// Sort is the default order of entries; see [Collection.Query].
	Sort []Order `yaml:"sort,omitempty"`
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
