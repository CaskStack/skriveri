package skriveri

import (
	"time"

	"github.com/caskstack/skriveri/content"
)

type contentProjection struct {
	types  *content.FieldTypes
	custom map[string]bool
}

// contentFields builds a fresh object from the selection and the current
// blueprint. A stored entry can still contain old keys and disabled sets.
// Selecting a compound field includes its declared children at every depth.
func (c *CMS) contentFields(bp *content.Blueprint, fields []string) func(*content.Entry) map[string]any {
	selected := make([]content.Field, 0, len(fields))
	for _, handle := range fields {
		if f, ok := bp.Field(handle); ok {
			selected = append(selected, f)
		}
	}
	p := contentProjection{types: c.types, custom: make(map[string]bool)}
	// Applications may replace a built-in under the same name.
	for _, t := range c.cfg.FieldTypes {
		p.custom[t.Name()] = true
	}
	return func(e *content.Entry) map[string]any { return p.object(selected, e.Data) }
}

func (p contentProjection) object(fields []content.Field, data map[string]any) map[string]any {
	out := make(map[string]any)
	for _, f := range fields {
		if v := data[f.Handle]; v != nil {
			if value := p.value(f, v); value != nil {
				out[f.Handle] = value
			}
		}
	}
	return out
}

func (p contentProjection) value(f content.Field, v any) any {
	if p.custom[f.Type] {
		return nil
	}
	switch f.Type {
	case content.GroupFieldType:
		obj, ok := objectOf(v)
		if !ok {
			return nil
		}
		return p.object(f.Fields, obj)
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
				rows = append(rows, p.object(f.Fields, obj))
				continue
			}
			if enabled, exists := obj[content.SetEnabledKey]; exists && enabled != true {
				continue
			}
			set, ok := setOf(&f, obj)
			if !ok {
				continue
			}
			row := p.object(set.Fields, obj)
			row[content.SetTypeKey] = set.Handle
			rows = append(rows, row)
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
