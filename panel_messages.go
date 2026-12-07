package skriveri

import (
	"fmt"
	"strings"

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
// bp is the blueprint of the entry's collection, or nil.
func panelMessage(fe content.FieldError, bp *content.Blueprint) string {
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
	var f content.Field
	if bp != nil {
		f, _ = bp.Field(fe.Field)
	}
	if msg := fieldMessage(fe, f); msg != "" {
		return msg
	}

	return sentence(fe.Message)
}

// fieldMessage words an error with a data field, or returns "" for a rule
// it doesn't know.
func fieldMessage(fe content.FieldError, f content.Field) string {
	switch fe.Rule {
	case "required":
		return "This field is required."
	case "max_length":
		if n, ok := param(fe, f, "max", "max_length"); ok {
			return fmt.Sprintf("Must be %d characters or fewer.", n)
		}
	case "single_line":
		return "Must be a single line, without line breaks."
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
		return "Each item can be chosen only once."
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
