package skriveri

import (
	"time"

	"github.com/caskstack/skriveri/content"
)

type contentProjection struct {
	types *content.FieldTypes
}

// A branch exists only for a field or set with an approved leaf below it.
// Resolve against the current blueprint once per request, before reading
// any rows. A grid has no index segment and a replicator includes its set.
type contentSelection map[string]contentSelection

func (c *CMS) contentFields(bp *content.Blueprint, fields []string) func(*content.Entry) map[string]any {
	selected := contentSelection{}
	if len(fields) != 0 {
		paths := contentPathSet(fields)
		c.contentLeaves(bp, func(path string) {
			if !paths[path] {
				return
			}
			branch := selected
			for _, handle := range content.SplitPath(path) {
				if branch[handle] == nil {
					branch[handle] = contentSelection{}
				}
				branch = branch[handle]
			}
		})
	}
	p := contentProjection{types: c.types}
	return func(e *content.Entry) map[string]any { return p.object(selected, bp.Fields, e.Data) }
}

func (p contentProjection) object(selected contentSelection, fields []content.Field, data map[string]any) map[string]any {
	out := make(map[string]any)
	for _, f := range fields {
		children, ok := selected[f.Handle]
		if !ok {
			continue
		}
		if v := data[f.Handle]; v != nil {
			if value := p.value(children, f, v); value != nil {
				out[f.Handle] = value
			}
		}
	}
	return out
}

func (p contentProjection) value(selected contentSelection, f content.Field, v any) any {
	switch f.Type {
	case content.GroupFieldType:
		obj, ok := objectOf(v)
		if !ok {
			return nil
		}
		group := p.object(selected, f.Fields, obj)
		if len(group) == 0 {
			return nil
		}
		return group
	case content.GridFieldType, content.ReplicatorFieldType:
		items, ok := listOf(v)
		if !ok {
			return nil
		}
		rows := make([]map[string]any, 0, len(items))
		for _, item := range items {
			obj, ok := objectOf(item)
			if !ok {
				continue
			}
			if f.Type == content.GridFieldType {
				if row := p.object(selected, f.Fields, obj); len(row) > 0 {
					rows = append(rows, row)
				}
				continue
			}
			if enabled, exists := obj[content.SetEnabledKey]; exists && enabled != true {
				continue
			}
			set, ok := setOf(&f, obj)
			if !ok {
				continue
			}
			children, ok := selected[set.Handle]
			if !ok {
				continue
			}
			row := p.object(children, set.Fields, obj)
			if len(row) == 0 {
				continue
			}
			row[content.SetTypeKey] = set.Handle
			rows = append(rows, row)
		}
		if len(rows) == 0 {
			return nil
		}
		return rows
	default:
		// Only built-in leaves have a known wire shape. Recheck them:
		// a hand-edited file can hold a whole object in a text field.
		value, err := p.types.Normalize(f, v)
		if err != nil {
			return nil
		}
		if date, ok := value.(time.Time); ok {
			withTime, _ := f.Config["time"].(bool)
			return formatDate(date, withTime)
		}
		return value
	}
}
