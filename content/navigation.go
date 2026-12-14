package content

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

const (
	// KindNavigation identifies navigation definitions in storage and configuration errors.
	KindNavigation = "navigation"
	// MaxNavigationDepth counts the root items as level one.
	MaxNavigationDepth = 8
	// MaxNavigationItems bounds the entire tree, including nested items.
	MaxNavigationItems = 500
)

// Navigation is an ordered menu. Its handle and site come from the file path.
type Navigation struct {
	Handle string           `json:"handle" yaml:"-"`
	Title  string           `json:"title" yaml:"title"`
	Site   string           `json:"site,omitempty" yaml:"-"`
	Items  []NavigationItem `json:"items" yaml:"items"`
}

// NavigationItem targets an entry by ID or a URL. An entry may supply its own label.
type NavigationItem struct {
	Label    string           `json:"label,omitempty" yaml:"label,omitempty"`
	Entry    string           `json:"entry,omitempty" yaml:"entry,omitempty"`
	URL      string           `json:"url,omitempty" yaml:"url,omitempty"`
	Data     map[string]any   `json:"data,omitempty" yaml:"data,omitempty"`
	Children []NavigationItem `json:"children,omitempty" yaml:"children,omitempty"`
}

// Clone returns a deep copy of a navigation definition.
func (n *Navigation) Clone() *Navigation {
	if n == nil {
		return nil
	}
	c := *n
	c.Items = cloneNavigationItems(n.Items)
	return &c
}

func cloneNavigationItems(items []NavigationItem) []NavigationItem {
	out := slices.Clone(items)
	for i := range out {
		out[i].Data = CloneData(items[i].Data)
		out[i].Children = cloneNavigationItems(items[i].Children)
	}
	return out
}

// ValidNavigationURL accepts local absolute paths, fragments and explicit
// web, email or telephone links. Reject network paths and backslashes,
// which browsers may interpret as links to another host.
func ValidNavigationURL(raw string) bool {
	if raw == "" || strings.Contains(raw, "\\") || strings.ContainsAny(raw, "\r\n\t") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 || strings.HasPrefix(raw, "//") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "":
		return strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "#")
	case "http", "https":
		return u.Hostname() != "" && u.User == nil
	case "mailto", "tel":
		return u.Opaque != ""
	}
	return false
}

// ValidateNavigation checks a menu's shape and targets without resolving
// entries, which may arrive later during an import.
func ValidateNavigation(n *Navigation) error {
	if n == nil {
		return &ConfigError{Kind: KindNavigation, Problems: []string{"provide a navigation definition"}}
	}
	invalid := func(format string, args ...any) error {
		return &ConfigError{Kind: KindNavigation, Handle: n.Handle, Problems: []string{fmt.Sprintf(format, args...)}}
	}
	if !ValidHandle(n.Handle) {
		return invalid("handle: %s", HandleRule)
	}
	if n.Site != "" && !ValidSiteHandle(n.Site) {
		return invalid("site %q: %s", n.Site, SiteHandleRule)
	}
	count := 0
	var visit func([]NavigationItem, int, string) error
	visit = func(items []NavigationItem, depth int, path string) error {
		if depth > MaxNavigationDepth {
			return invalid("%s: use at most %d levels", path, MaxNavigationDepth)
		}
		count += len(items)
		if count > MaxNavigationItems {
			return invalid("%s: use at most %d items across the whole menu", path, MaxNavigationItems)
		}
		for i, item := range items {
			field := fmt.Sprintf("%s.%d", path, i)
			switch {
			case (item.Entry == "") == (item.URL == ""):
				return invalid("%s: set exactly one of entry or url", field)
			case item.Entry != "" && !ValidID(item.Entry):
				return invalid("%s.entry: use a canonical 26-character entry ID", field)
			case item.URL != "" && strings.TrimSpace(item.Label) == "":
				return invalid("%s.label: provide a label for the URL", field)
			case item.URL != "" && !ValidNavigationURL(item.URL):
				return invalid("%s.url: use a /path, #fragment, http, https, mailto or tel link", field)
			}
			if item.Data != nil {
				if _, err := json.Marshal(item.Data); err != nil {
					return invalid("%s.data: use JSON-compatible values: %v", field, err)
				}
			}
			if len(item.Children) > 0 {
				if err := visit(item.Children, depth+1, field+".children"); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return visit(n.Items, 1, "items")
}
