package content

import (
	"fmt"
	"slices"
)

const (
	// KindPageTree identifies a collection's page tree in configuration errors.
	KindPageTree = "page tree"
	// MaxPageTreeDepth counts the root pages as level one.
	MaxPageTreeDepth = 16
)

// PageTree orders the pages of one collection and site. Both are named by
// the path, so the YAML needs only the items.
type PageTree struct {
	Collection string         `json:"collection" yaml:"-"`
	Site       string         `json:"site,omitempty" yaml:"-"`
	Items      []PageTreeItem `json:"items" yaml:"items"`
}

// PageTreeItem refers to a page by its stable entry ID.
type PageTreeItem struct {
	Entry    string         `json:"entry" yaml:"entry"`
	Children []PageTreeItem `json:"children,omitempty" yaml:"children,omitempty"`
}

// Clone copies a validated page tree, including its child slices.
func (t *PageTree) Clone() *PageTree {
	if t == nil {
		return nil
	}
	c := *t
	c.Items = clonePageTreeItems(t.Items)
	return &c
}

func clonePageTreeItems(items []PageTreeItem) []PageTreeItem {
	out := slices.Clone(items)
	for i := range out {
		out[i].Children = clonePageTreeItems(items[i].Children)
	}
	return out
}

// ValidatePageTree checks the definition without resolving entries, which
// need not have been copied yet during import. Requiring every page to
// appear once at most rules out cycles as well as multiple parents.
func ValidatePageTree(t *PageTree) error {
	if t == nil {
		return &ConfigError{Kind: KindPageTree, Problems: []string{"provide a page tree definition"}}
	}
	invalid := func(format string, args ...any) error {
		return &ConfigError{Kind: KindPageTree, Handle: t.Collection, Problems: []string{fmt.Sprintf(format, args...)}}
	}
	if !ValidHandle(t.Collection) {
		return invalid("collection: %s", HandleRule)
	}
	if t.Site != "" && !ValidSiteHandle(t.Site) {
		return invalid("site %q: %s", t.Site, SiteHandleRule)
	}
	seen := make(map[string]string)
	var visit func([]PageTreeItem, int, string) error
	visit = func(items []PageTreeItem, depth int, path string) error {
		if depth > MaxPageTreeDepth {
			return invalid("%s: use at most %d levels", path, MaxPageTreeDepth)
		}
		for i, item := range items {
			field := fmt.Sprintf("%s.%d", path, i)
			if !ValidID(item.Entry) {
				return invalid("%s.entry: use a canonical 26-character entry ID", field)
			}
			if first, ok := seen[item.Entry]; ok {
				return invalid("%s.entry: entry %q already appears at %s; place each page only once", field, item.Entry, first)
			}
			seen[item.Entry] = field
			if len(item.Children) > 0 {
				if err := visit(item.Children, depth+1, field+".children"); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return visit(t.Items, 1, "items")
}
