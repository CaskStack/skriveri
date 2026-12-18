package skriveri

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"go.laravel.com/validation"

	"github.com/caskstack/skriveri/content"
)

// The control panel words validation errors for the people using it. The
// service layer's messages are written for agents and scripts: precise,
// naming the stored values a field accepts and what it got. The panel shows
// the field already, with its label and options, so it says briefly what
// to change, built from the error's rule and params and the field's config
// rather than from the message. Rules it doesn't know, such as those of an
// application's own field types, keep the service layer's message.

// panelMessage returns the control panel's wording of a validation error.
// bp is the blueprint of the entry's collection, or nil. A nested field's
// error is worded from its own field when the blueprint is enough to find
// it; see errorScope for the data that makes it certain.
func panelMessage(fe content.FieldError, bp *content.Blueprint) string {
	return errorScope{bp: bp}.message(fe)
}

// errorScope is what a validation error is read against: the blueprint,
// the data that was posted (to tell which set a row is), and the field
// types. data and types may be nil.
type errorScope struct {
	types *content.FieldTypes
	bp    *content.Blueprint
	data  map[string]any
}

// message words an error for the people using the panel.
func (s errorScope) message(fe content.FieldError) string {
	switch fe.Field {
	case content.AttrSlug:
		if fe.Rule == "slug" {
			return "Use lowercase letters, digits, and single hyphens, such as my-first-post."
		}
	case content.AttrStatus:
		if fe.Rule == "status" {
			return "Choose Draft or Published."
		}
	case content.AttrDate:
		switch fe.Rule {
		case "date":
			return "Enter a date between the years 1 and 9999."
		case dateFormatRule:
			return "Enter a valid date."
		}
	}
	if msg := s.setMessage(fe); msg != "" {
		return msg
	}
	f, _ := s.field(fe.Field)
	if _, isItem := content.PathIndex(content.PathBase(fe.Field)); isItem && fe.Rule == "type" && f.Nests() {
		return "This item can't be read. Remove it and add it again."
	}
	if msg := fieldMessage(s.types, fe, f); msg != "" {
		return msg
	}

	return sentence(fe.Message)
}

// field returns the definition of the field a value path names, and
// whether the blueprint has it. A path to a list's item ("cast.0") names
// the list's field.
func (s errorScope) field(path string) (content.Field, bool) {
	if s.bp == nil {
		return content.Field{}, false
	}
	if dp, ok := content.DefinitionPath(s.types, s.bp.Fields, s.data, path); ok {
		if f, ok := s.bp.FieldAt(dp); ok {
			return f, true
		}
		if f, ok := s.bp.FieldAt(content.PathParent(dp)); ok {
			// A path to a replicator's set names the replicator.
			return f, true
		}
	}
	if s.data == nil {
		return s.guess(path)
	}

	return content.Field{}, false
}

// guess finds a field by a value path without the data: a list's
// positions are skipped, and a replicator's set is the first that has the
// next handle.
func (s errorScope) guess(path string) (content.Field, bool) {
	fields := s.bp.Fields
	var sets []content.FieldSet
	var f content.Field
	found := false
	for i, seg := range content.SplitPath(path) {
		if _, isIndex := content.PathIndex(seg); isIndex && i > 0 {
			continue
		}
		found = false
		for _, c := range fields {
			if c.Handle == seg {
				f, found = c, true
				break
			}
		}
		for _, set := range sets {
			for _, c := range set.Fields {
				if !found && c.Handle == seg {
					f, found = c, true
				}
			}
		}
		if !found {
			return content.Field{}, false
		}
		fields, sets = f.Fields, f.Sets
	}

	return f, found
}

// setMessage words the errors of a replicator's set itself, at
// "blocks.2.type" or "blocks.2.enabled", or returns "".
func (s errorScope) setMessage(fe content.FieldError) string {
	base := content.PathBase(fe.Field)
	if base != content.SetTypeKey && base != content.SetEnabledKey {
		return ""
	}
	item := content.PathParent(fe.Field)
	if _, isIndex := content.PathIndex(content.PathBase(item)); !isIndex {
		return ""
	}
	list, ok := s.field(content.PathParent(item))
	if !ok || len(list.Sets) == 0 {
		return ""
	}
	if base == content.SetEnabledKey {
		return "Turn this block on or off."
	}
	names := make([]string, len(list.Sets))
	for i, set := range list.Sets {
		names[i] = cmp.Or(set.Display, titleize(set.Handle))
	}
	if fe.Rule == "required" {
		return "Choose the kind of block: " + strings.Join(names, ", ") + "."
	}

	return "Choose one of the blocks: " + strings.Join(names, ", ") + "."
}

// label returns the path to a value as a person reads it, such as
// "Blocks › 3rd set (Image) › Caption": each field by its display, each
// list item by its position and, in a replicator, its set. It reads the
// set of an item from s's data, so it names the set only when it has the
// data.
func (s errorScope) label(path string) string {
	var parts []string
	var fields []content.Field
	if s.bp != nil {
		fields = s.bp.Fields
	}
	var value any = s.data
	var list *content.Field
	for _, seg := range content.SplitPath(path) {
		if list != nil {
			l := *list
			list = nil
			if idx, ok := content.PathIndex(seg); ok {
				item, _ := content.ValueAt(map[string]any{"v": value}, "v."+seg)
				value = item
				fields = l.Fields
				name := ordinal(idx+1) + " row"
				if len(l.Sets) > 0 {
					name, fields = ordinal(idx+1)+" block", nil
					row, _ := item.(map[string]any)
					t, _ := row[content.SetTypeKey].(string)
					for _, set := range l.Sets {
						if set.Handle == t {
							name += " (" + cmp.Or(set.Display, titleize(set.Handle)) + ")"
							fields = set.Fields
						}
					}
				}
				parts = append(parts, name)
				continue
			}
		}
		obj, _ := value.(map[string]any)
		value = obj[seg]
		var f content.Field
		known := false
		for _, c := range fields {
			if c.Handle == seg {
				f, known = c, true
				break
			}
		}
		if !known {
			parts = append(parts, titleize(seg))
			fields = nil
			continue
		}
		parts = append(parts, fieldDisplay(f))
		fields = nil
		switch shape, _ := compoundShape(s.types, f); {
		case shape == content.ShapeGroup:
			fields = f.Fields
		case shape == content.ShapeGrid || shape == content.ShapeReplicator || len(f.Sets) > 0:
			list = &f
		case f.Nests() && isListValue(value):
			list = &f
		case f.Nests():
			fields = f.Fields
		}
	}

	return strings.Join(parts, " › ")
}

func isListValue(v any) bool {
	switch v.(type) {
	case []any, []map[string]any:
		return true
	}

	return false
}

// ordinal writes n as "1st", "2nd", "3rd", "4th", "11th", "21st".
func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}

	return strconv.Itoa(n) + suffix
}

// errorLabelPrefix starts the keys that carry a nested error's label.
const errorLabelPrefix = "label."

// addError adds a validation error to invalid under key, keeping the first
// message of a key. A key of a nested value (its path has more than one
// segment) also gets its label under errorLabelPrefix + key.
func (s errorScope) addError(invalid *validation.Errors, key string, fe content.FieldError) {
	if len(invalid.Messages(key)) > 0 {
		return
	}
	invalid.Add(key, s.message(fe))
	if strings.Contains(fe.Field, content.PathSeparator) {
		invalid.Add(errorLabelPrefix+key, s.label(fe.Field))
	}
}

// fieldMessage words an error with a data field, or returns "" for a rule
// it doesn't know.
func fieldMessage(types *content.FieldTypes, fe content.FieldError, f content.Field) string {
	switch fe.Rule {
	case "required":
		switch shape, _ := compoundShape(types, f); shape {
		case content.ShapeGrid:
			return "Add at least one row."
		case content.ShapeReplicator:
			return "Add at least one block."
		case content.ShapeGroup:
			return "Fill in at least one field in this group."
		}
		return "This field is required."
	case "min_rows":
		if n, ok := param(fe, f, "min", "min_rows"); ok {
			return fmt.Sprintf("Add at least %s.", count(n, "row", "rows"))
		}
	case "max_rows":
		if n, ok := param(fe, f, "max", "max_rows"); ok {
			return fmt.Sprintf("Use %s or fewer.", count(n, "row", "rows"))
		}
	case "max_sets":
		if n, ok := param(fe, f, "max", "max_sets"); ok {
			return fmt.Sprintf("Use %s or fewer.", count(n, "block", "blocks"))
		}
	case "set_type":
		return "Choose one of the available blocks."
	case "set_copy":
		return "This block's type is no longer available, so it can be kept or moved but not copied. Remove the copy."
	case "max_length":
		if n, ok := param(fe, f, "max", "max_length"); ok {
			return fmt.Sprintf("Must be %d characters or fewer.", n)
		}
	case "single_line":
		return "Must be a single line, without line breaks."
	case "nul_character":
		return "Contains an invisible null character. Remove it, or retype the text instead of pasting it."
	case "options":
		labels := optionLabels(f)
		if len(labels) == 0 {
			return ""
		}
		if multiple, _ := f.Config["multiple"].(bool); multiple {
			return "Choose only from: " + strings.Join(labels, ", ") + "."
		}
		return "Choose one of: " + strings.Join(labels, ", ") + "."
	case "max_items":
		n, ok := param(fe, f, "max", "max_items")
		switch shape, _ := compoundShape(types, f); shape {
		case content.ShapeGrid, content.ShapeGroup:
			return fmt.Sprintf("Use %s or fewer.", count(cmp.Or(n, content.MaxListItems), "row", "rows"))
		case content.ShapeReplicator:
			return fmt.Sprintf("Use %s or fewer.", count(cmp.Or(n, content.MaxListItems), "block", "blocks"))
		}
		if !ok {
			return ""
		}
		if f.Type == "assets" {
			return fmt.Sprintf("Add %s or fewer.", count(n, "item", "items"))
		}
		if f.Type == content.TermsFieldType {
			return fmt.Sprintf("Add %s or fewer.", count(n, "term", "terms"))
		}
		return fmt.Sprintf("Choose %s or fewer.", count(n, "item", "items"))
	case "unique":
		switch f.Type {
		case "select", "entries", "assets", content.TermsFieldType:
			return "Each item can be chosen only once."
		}
	case "min", "max":
		lo, hasLo := toInt(f.Config["min"])
		hi, hasHi := toInt(f.Config["max"])
		if hasLo && hasHi {
			return fmt.Sprintf("Must be between %d and %d.", lo, hi)
		}
		if n, ok := param(fe, f, fe.Rule, fe.Rule); ok {
			if fe.Rule == "min" {
				return fmt.Sprintf("Must be %d or more.", n)
			}
			return fmt.Sprintf("Must be %d or less.", n)
		}
	case "date":
		if withTime, _ := f.Config["time"].(bool); withTime {
			return "Enter a valid date and time."
		}
		return "Enter a valid date, without a time of day."
	case "slug":
		return "Use lowercase letters, digits, and single hyphens, such as my-first-post."
	case "entry_id":
		return "Choose entries from the list."
	case "term":
		return "Each term needs a letter or digit, such as Laravel Go."
	case "path":
		return "Use paths relative to the assets directory, with forward slashes, such as images/cover.jpg."
	case "unknown":
		return "This field isn't in the blueprint, so it can't be saved. Remove its value, or add the field to the blueprint."
	case "type":
		switch f.Type {
		case "text", "textarea", "markdown", "slug":
			return "Must be text."
		case "toggle":
			return "Must be on or off."
		case "integer":
			return "Must be a whole number."
		case "date":
			return "Enter a valid date."
		case "select":
			if labels := optionLabels(f); len(labels) > 0 {
				return "Choose one of: " + strings.Join(labels, ", ") + "."
			}
		case "entries":
			return "Choose entries from the list."
		case "assets":
			return "Must be a list of asset paths."
		case content.TermsFieldType:
			return "Must be a list of terms."
		}
		switch shape, _ := compoundShape(types, f); shape {
		case content.ShapeGroup:
			return "Must be a group of fields."
		case content.ShapeGrid:
			return "Must be a list of rows."
		case content.ShapeReplicator:
			return "Must be a list of blocks."
		}
	}

	return ""
}

// param returns an integer from the error's params, or else from the
// field's config.
func param(fe content.FieldError, f content.Field, key, configKey string) (int64, bool) {
	if v, ok := fe.Params[key]; ok {
		if n, ok := toInt(v); ok {
			return n, true
		}
	}

	return toInt(f.Config[configKey])
}

func toInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case uint64:
		return int64(n), true
	case float64:
		return int64(n), n == float64(int64(n))
	}

	return 0, false
}

// optionLabels returns a select field's option labels, in order.
func optionLabels(f content.Field) []string {
	var labels []string
	for _, o := range selectOptions(f.Config["options"]) {
		labels = append(labels, o["label"])
	}

	return labels
}

func count(n int64, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}

	return fmt.Sprintf("%d %s", n, many)
}

// assetPanelMessage words an asset error for the people using the panel.
// The service layer's message names settings and tools for agents and
// scripts; the panel says briefly what to do.
func assetPanelMessage(e *content.AssetError) string {
	name := e.Name
	if name == "" {
		name = "This file"
	}
	switch e.Code {
	case content.AssetTypeNotAllowed:
		if e.Expected != "" {
			return fmt.Sprintf("%s doesn't look like %s. Upload the original file.", name, e.Expected)
		}
		return fmt.Sprintf("%s is not a type you can upload. Allowed: %s.", name, strings.Join(e.Allowed, ", "))
	case content.AssetTooLarge:
		return fmt.Sprintf("%s is larger than %s, the most a file may be.", name, formatBytes(e.MaxBytes))
	case content.AssetPathInvalid:
		switch e.Field {
		case "name":
			if strings.Contains(e.Message, "not a valid file or folder name") {
				return "Use a single folder name, without slashes or a leading dot, such as photos or 2024."
			}
			return "Use a folder name with letters or digits, such as photos or 2024."
		case "file":
			return fmt.Sprintf("%s isn't a valid file name. Rename it without slashes or a leading dot, such as photo.jpg.", name)
		case "dir":
			return "That folder isn't a valid asset folder."
		}
		return "That isn't a valid asset path."
	case content.AssetNotFound:
		if e.Field == "dir" || strings.Contains(e.Message, "no folder") {
			return fmt.Sprintf("The folder %q doesn't exist.", e.Path)
		}
		return fmt.Sprintf("The asset %q doesn't exist.", e.Path)
	case content.FolderNotEmpty:
		return fmt.Sprintf("The folder %q isn't empty. Delete what's in it first.", e.Path)
	case content.AssetsUnavailable:
		return sentence(e.Message)
	}

	return sentence(e.Message)
}
