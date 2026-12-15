package content

import "fmt"

// CheckFieldset checks a reusable group of fields. A fieldset must contain
// at least one field and cannot import another fieldset.
func (b *Blueprint) CheckFieldset(types *FieldTypes) error {
	if err := b.Check(types); err != nil {
		if e, ok := err.(*ConfigError); ok {
			e.Kind = "fieldset"
		}
		return err
	}
	e := &ConfigError{Kind: "fieldset", Handle: b.Handle}
	if len(b.Imports) != 0 {
		e.Problems = append(e.Problems, "fieldsets cannot import other fieldsets; list imports on the blueprint")
	}
	if len(b.Fields) == 0 {
		e.Problems = append(e.Problems, "add at least one field")
	}
	if len(e.Problems) > 0 {
		return e
	}
	return nil
}

// ResolveBlueprint expands a source blueprint into an independent definition
// with imported fields first, in import order, then the locally defined fields.
// Imports must resolve to fieldsets keyed by handle. Call Check with the
// application's field types to check the expanded type-specific settings.
func ResolveBlueprint(b *Blueprint, sets map[string]*Blueprint) (*Blueprint, error) {
	if b == nil {
		return nil, &ConfigError{Kind: "blueprint", Problems: []string{"provide a blueprint"}}
	}
	if err := b.Check(nil); err != nil {
		return nil, err
	}
	if len(b.Imports) == 0 {
		return b.Clone(), nil
	}
	out := &Blueprint{Handle: b.Handle, Title: b.Title}
	for _, name := range b.Imports {
		set := sets[name]
		if set == nil || set.Handle != name {
			return nil, &ConfigError{Kind: "blueprint", Handle: b.Handle, Problems: []string{fmt.Sprintf("import %q: define fieldsets/%s.yaml or remove the import", name, name)}}
		}
		if err := set.CheckFieldset(nil); err != nil {
			return nil, &ConfigError{Kind: "blueprint", Handle: b.Handle, Err: err}
		}
		out.Fields = append(out.Fields, set.Fields...)
	}
	out.Fields = append(out.Fields, b.Fields...)
	if err := out.Check(nil); err != nil {
		return nil, err
	}
	return out.Clone(), nil
}
