package flatfile

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/caskstack/skriveri/content"
)

// Sets kept as stored.
//
// A replicator set whose type its field no longer has (see
// content.UnknownSets) is kept exactly as it is. Its values are read as
// written, without guessing their kinds (see content.KeptNumber): a date
// stays the text it is, and a number such as 1.50 keeps its text. Writing
// the file again writes such a set from the YAML it was read from, when
// the file being replaced holds an equal set in the same field, so its
// lines come out as they were: key order, quoting, and the form of every
// scalar. A set without one, such as a set copied from the database, is
// written from its values: "type", then "enabled", then its other keys
// sorted, each scalar in the form that reads back as the same value.

// keptSet is a set kept as stored, as a file holds it: its value and the
// YAML node it was read from.
type keptSet struct {
	value map[string]any
	node  *yaml.Node
}

// keptSets are the sets kept as stored that a file holds, by the
// definition path of their replicator. A nil keptSets holds none.
type keptSets map[string][]keptSet

// keepAsWritten replaces, in v, the value of field f decoded from the node
// vn, each set of a type the field no longer has with the set read as it
// is written, and records each in kept (when kept is not nil) so writing
// the file again writes it from the same node.
func keepAsWritten(types *content.FieldTypes, f content.Field, v any, vn *yaml.Node, kept keptSets) any {
	if vn == nil {
		return v
	}
	return content.KeepStoredSets(types, f, v, func(u content.UnknownSet) (map[string]any, bool) {
		n := nodeAt(vn, content.SplitPath(u.Path)[1:])
		if n == nil {
			return nil, false
		}
		val, ok := keptValue(n)
		set, isMap := val.(map[string]any)
		if !ok || !isMap {
			return nil, false
		}
		if kept != nil && selfContained(n) {
			kept[u.DefinitionPath] = append(kept[u.DefinitionPath], keptSet{value: content.CloneData(set), node: n})
		}
		return set, true
	})
}

// nodeAt follows a value path's segments down from n: a mapping's key, or
// a sequence's position. It returns nil where the path does not lead.
func nodeAt(n *yaml.Node, segs []string) *yaml.Node {
	for _, s := range segs {
		n = unalias(n)
		switch n.Kind {
		case yaml.MappingNode:
			var next *yaml.Node
			for i := 0; i+1 < len(n.Content); i += 2 {
				if k := unalias(n.Content[i]); k.Kind == yaml.ScalarNode && k.Value == s {
					next = n.Content[i+1]
					break
				}
			}
			if next == nil {
				return nil
			}
			n = next
		case yaml.SequenceNode:
			idx, ok := content.PathIndex(s)
			if !ok || idx >= len(n.Content) {
				return nil
			}
			n = n.Content[idx]
		default:
			return nil
		}
	}
	return unalias(n)
}

func unalias(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// keptValue reads a node as a value inside a set kept as stored: a string
// is a string, even when it looks like a date; a number is what
// content.KeptNumber makes of its text; true, false, and null are a bool
// and nil; a mapping is a map[string]any keyed by each key's text; a
// sequence a []string when every item is a string, otherwise a []any. What
// has no such form (a mapping with a merge key or a key that is not a
// scalar, a number JSON cannot hold such as 0x1F or .inf, or a value of
// another tag) is read as anything else in the file is. ok is false when
// the node cannot be decoded.
func keptValue(n *yaml.Node) (any, bool) {
	n = unalias(n)
	if n == nil {
		return nil, true
	}
	switch n.Kind {
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!str", "!!timestamp":
			return n.Value, true
		case "!!null":
			return nil, true
		case "!!int", "!!float":
			if v, ok := content.KeptNumber(n.Value); ok {
				return v, true
			}
		}
	case yaml.MappingNode:
		out := make(map[string]any, len(n.Content)/2)
		generic := false
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := unalias(n.Content[i])
			if k.Kind != yaml.ScalarNode || k.ShortTag() == "!!merge" {
				generic = true
				break
			}
			v, ok := keptValue(n.Content[i+1])
			if !ok {
				return nil, false
			}
			out[k.Value] = v
		}
		if !generic {
			return out, true
		}
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		strs := make([]string, 0, len(n.Content))
		for i, item := range n.Content {
			v, ok := keptValue(item)
			if !ok {
				return nil, false
			}
			out[i] = v
			if s, ok := v.(string); ok {
				strs = append(strs, s)
			}
		}
		if len(strs) == len(out) {
			return strs, true
		}
		return out, true
	}
	var v any
	if err := n.Decode(&v); err != nil {
		return nil, false
	}
	return genericValue(v), true
}

// selfContained reports whether a node can be written again on its own:
// it neither defines an anchor nor refers to one.
func selfContained(n *yaml.Node) bool {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		return false
	}
	for _, c := range n.Content {
		if !selfContained(c) {
			return false
		}
	}
	return true
}

// keptNode returns the node for a set kept as stored, the item of the
// replicator at definition path def: the node an equal set was read from
// in the file being replaced, when there is one not used yet, and
// otherwise the set written from its values (see keptScalar).
func (w writer) keptNode(def string, set map[string]any) (*yaml.Node, error) {
	for _, k := range w.kept[def] {
		if !w.used[k.node] && reflect.DeepEqual(k.value, set) {
			w.used[k.node] = true
			return k.node, nil
		}
	}
	return keptWrite(set)
}

// keptWrite writes a value of a set kept as stored from its value: a
// map's "type" and "enabled" first, then its other keys sorted; lists in
// block style (an empty one as []); and each scalar by keptScalar.
func keptWrite(v any) (*yaml.Node, error) {
	switch x := v.(type) {
	case map[string]any:
		m := &yaml.Node{Kind: yaml.MappingNode}
		keys := make([]string, 0, len(x))
		for _, k := range []string{content.SetTypeKey, content.SetEnabledKey} {
			if _, ok := x[k]; ok {
				keys = append(keys, k)
			}
		}
		for _, k := range content.SortedKeys(x) {
			if k != content.SetTypeKey && k != content.SetEnabledKey {
				keys = append(keys, k)
			}
		}
		for _, k := range keys {
			kn, err := encodeNode(k)
			if err != nil {
				return nil, err
			}
			vn, err := keptWrite(x[k])
			if err != nil {
				return nil, fmt.Errorf("key %q: %w", k, err)
			}
			m.Content = append(m.Content, kn, vn)
		}
		if len(m.Content) == 0 {
			m.Style = yaml.FlowStyle
		}
		return m, nil
	case time.Time, string, json.Number, int64, float64, int, int32, float32:
		return keptScalar(x)
	}
	if items, ok := listItems(v); ok {
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		if len(items) == 0 {
			seq.Style = yaml.FlowStyle
		}
		for _, item := range items {
			n, err := keptWrite(item)
			if err != nil {
				return nil, err
			}
			seq.Content = append(seq.Content, n)
		}
		return seq, nil
	}
	return encodeNode(v)
}

// keptScalar writes a scalar of a set kept as stored so that keptValue
// reads it back as the same value: a string that reads as a date or a
// time as it is, unquoted (it is read back as text), any other string as
// YAML quotes it; a number as its text, as encoding/json writes it (a
// json.Number as the text it holds), so both drivers keep the same text;
// a time.Time, which only a Go caller gives, in UTC to the second as RFC
// 3339, read back as that text, as the database driver stores it.
func keptScalar(v any) (*yaml.Node, error) {
	var text string
	switch x := v.(type) {
	case string:
		if plainTag(x) == "!!timestamp" {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: x}, nil
		}
		return encodeNode(x)
	case time.Time:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!timestamp", Value: x.UTC().Truncate(time.Second).Format(time.RFC3339)}, nil
	case json.Number:
		text = x.String()
	case int64:
		text = strconv.FormatInt(x, 10)
	case int:
		text = strconv.Itoa(x)
	case int32:
		text = strconv.FormatInt(int64(x), 10)
	case float32:
		return keptScalar(float64(x))
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return encodeNode(x)
		}
		b, err := json.Marshal(x)
		if err != nil {
			return nil, err
		}
		text = string(b)
	}
	if tag := plainTag(text); tag == "!!int" || tag == "!!float" {
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: text}, nil
	}
	// A number text YAML reads as something else: write the number.
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return encodeNode(text)
	}
	return encodeNode(f)
}

// plainTag returns the tag YAML gives text written unquoted.
func plainTag(text string) string {
	return (&yaml.Node{Kind: yaml.ScalarNode, Value: text}).ShortTag()
}
