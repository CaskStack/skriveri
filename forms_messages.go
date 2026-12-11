package skriveri

import (
	"fmt"
	"strings"

	"github.com/caskstack/skriveri/content"
)

// The public site words a form's validation errors for the people filling
// it in. The service layer's messages are written for agents and scripts:
// they name the stored values a field accepts and what it got. A visitor
// sees the field already, with its label and options, so the message says
// briefly what to change. It is built from the error's rule and params and
// the field's config, as the control panel's messages are (see
// panel_messages.go), and shares its helpers. A rule it does not know, such
// as one of a field type an application added, keeps the service layer's
// message.

// formMessage returns the words for a validation error of a form's field.
// ff is the field the error is about; its zero value stands for an error
// that names no field of the form.
func formMessage(fe content.FieldError, ff content.FormField) string {
	if msg := formFieldMessage(fe, ff); msg != "" {
		return msg
	}

	return sentence(fe.Message)
}

// formFieldMessage words an error by its rule, or returns "" for a rule it
// does not know.
func formFieldMessage(fe content.FieldError, ff content.FormField) string {
	f := ff.Field
	switch fe.Rule {
	case "required":
		return requiredMessage(ff.Type)
	case "max_length":
		if n, ok := param(fe, f, "max", "max_length"); ok {
			return fmt.Sprintf("Use %s or fewer.", count(n, "character", "characters"))
		}

		return "This is too long."
	case "single_line":
		return "Use a single line, without line breaks."
	case "email":
		return "Enter an email address, such as name@example.com."
	case "url":
		return "Enter a web address that starts with http:// or https://."
	case "phone":
		return "Enter a phone number using digits, spaces, and + - ( ) . only."
	case "decimals":
		n, ok := param(fe, f, "decimals", "decimals")
		switch {
		case ok && n == 0:
			return "Enter a whole number, without decimals."
		case ok:
			return fmt.Sprintf("Use at most %s.", count(n, "decimal place", "decimal places"))
		}

		return "Use fewer decimal places."
	case "min", "max":
		return rangeMessage(fe, ff)
	case "date":
		return "Enter a date, such as 2027-01-31."
	case "time":
		return "Enter a time, such as 09:30."
	case "options":
		return optionsMessage(ff)
	case "min_items":
		if n, ok := param(fe, f, "min", "min_items"); ok {
			return fmt.Sprintf("Choose at least %d.", n)
		}

		return "Choose more options."
	case "max_items":
		n, ok := param(fe, f, "max", "max_items")
		switch {
		case ok && ff.Type == "upload":
			return fmt.Sprintf("Upload %s or fewer.", count(n, "file", "files"))
		case ok:
			return fmt.Sprintf("Choose %d or fewer.", n)
		}

		return "Choose fewer options."
	case "max_files":
		if n, ok := param(fe, f, "max", "max_files"); ok {
			return fmt.Sprintf("Upload %s or fewer.", count(n, "file", "files"))
		}

		return "Upload fewer files."
	case "unique":
		return "Choose each option only once."
	case "ranking":
		return "Rank every option once: give each its own position."
	case "file_size":
		if n, ok := param(fe, f, "max", "max_size"); ok && n > 0 {
			return fmt.Sprintf("This file is too large. A file can be at most %s.", formatBytes(n))
		}

		return "This file is too large."
	case "file_type":
		if exts := uploadExtensions(f); len(exts) > 0 {
			return "This type of file can't be uploaded. Use one of: " + strings.Join(exts, ", ") + "."
		}

		return "This type of file can't be uploaded, or the file isn't what its name says."
	case "unknown":
		return "This isn't a question of the form, so it was not accepted."
	case "field_type", "config":
		return "This question is set up incorrectly. Please tell the site's owner."
	case "type":
		return typeMessage(ff)
	}

	return ""
}

// requiredMessage words a missing answer for a field type.
func requiredMessage(fieldType string) string {
	switch fieldType {
	case "select", "radio", "dictionary", "yes_no", "scale", "rating", "image_choice":
		return "Choose an answer."
	case "checkboxes":
		return "Choose at least one option."
	case "toggle":
		return "Turn this on to continue."
	case "ranking":
		return "Rank every option."
	case "upload":
		return "Choose a file to upload."
	}

	return "This field is required."
}

// typeMessage words a value of the wrong kind.
func typeMessage(ff content.FormField) string {
	switch ff.Type {
	case "yes_no":
		return "Choose Yes or No."
	case "toggle":
		return "Turn this on or off."
	case "number", "currency", "scale", "rating":
		return "Enter a number."
	case "text", "textarea", "name", "email", "url", "phone":
		return "Enter text, without unusual characters."
	case "upload":
		return "Choose a file to upload."
	}

	return "Check this answer and try again."
}

// optionsMessage words an answer that is not among the options.
func optionsMessage(ff content.FormField) string {
	if ff.Type == "dictionary" {
		return "Choose an answer from the list."
	}
	opts, err := content.FormOptions(ff.Field)
	if err != nil || len(opts) == 0 {
		return "Choose an answer from the list."
	}
	labels := make([]string, len(opts))
	for i, o := range opts {
		labels[i] = o.Label
	}
	multiple, _ := ff.Config["multiple"].(bool)
	if ff.Type == "checkboxes" || multiple {
		return "Choose only from: " + strings.Join(labels, ", ") + "."
	}

	return "Choose one of: " + strings.Join(labels, ", ") + "."
}

// rangeMessage words a number or date outside its bounds. The service
// layer's params carry the bound that was broken.
func rangeMessage(fe content.FieldError, ff content.FormField) string {
	f := ff.Field
	bound := func(key string) (string, bool) {
		if v, ok := fe.Params[key]; ok && v != nil {
			return fmt.Sprint(v), true
		}
		if v, ok := f.Config[key]; ok && v != nil {
			if s := fmt.Sprint(v); s != "today" {
				return s, true
			}
		}

		return "", false
	}
	lo, hasLo := bound("min")
	hi, hasHi := bound("max")
	if ff.Type == "date" {
		switch {
		case fe.Rule == "min" && hasLo:
			return "Choose a date on or after " + lo + "."
		case fe.Rule == "max" && hasHi:
			return "Choose a date on or before " + hi + "."
		}

		return "Choose a date within the allowed range."
	}
	if ff.Type == "scale" || ff.Type == "rating" {
		return "Choose one of the listed answers."
	}
	cfgLo, cfgHi := f.Config["min"], f.Config["max"]
	switch {
	case cfgLo != nil && cfgHi != nil && hasLo && hasHi:
		return fmt.Sprintf("Enter a number from %s to %s.", lo, hi)
	case fe.Rule == "min" && hasLo:
		return "Enter " + lo + " or more."
	case fe.Rule == "max" && hasHi:
		return "Enter " + hi + " or less."
	}

	return "Enter a number within the allowed range."
}

// uploadExtensions returns the extensions an upload field allows.
func uploadExtensions(f content.Field) []string {
	switch v := f.Config["extensions"].(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}

		return out
	}

	return nil
}

// Wording that is not about one field.
const (
	// formForbiddenMessage is what a visitor is told who may not submit.
	formForbiddenMessage = "You don't have permission to use this form."
	// formDeliveryMessage is what a visitor is told when nothing could
	// take their submission.
	formDeliveryMessage = "This form can't take your submission right now. Please try again later."
	// formNotFoundMessage is what a visitor is told about an unknown form.
	formNotFoundMessage = "This form doesn't exist."
)

// formProblemsMessage summarises a failed submission for a JSON client: the
// first problem and how many more there are.
func formProblemsMessage(messages []string) string {
	switch len(messages) {
	case 0:
		return "Check the form and try again."
	case 1:
		return messages[0]
	case 2:
		return messages[0] + " (and 1 more problem)"
	}

	return fmt.Sprintf("%s (and %d more problems)", messages[0], len(messages)-1)
}
