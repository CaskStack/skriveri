package skriveri

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.laravel.com/validation"

	"github.com/caskstack/skriveri/content"
)

// The control panel's forms pages word what is wrong with a form for the
// people editing it, and attach each problem to the part of the page it is
// about. The service layer reports a form's problems as a
// *content.ConfigError: a list of messages, written for agents, that name
// where they are ("field "email": ...", "section 2: if: ...",
// "connection email[0]: ..."). The functions here read those names back,
// and what they cannot place goes under the key "form".

// keyForm is the error key of a problem that belongs to no field.
const keyForm = "form"

var (
	namedFieldProblem = regexp.MustCompile(`^field ("(?:[^"\\]|\\.)*"): (.*)$`)
	posFieldProblem   = regexp.MustCompile(`^field (\d+): (.*)$`)
	sectionProblem    = regexp.MustCompile(`^section (\d+): (.*)$`)
	connectionProblem = regexp.MustCompile(`^connection ([a-z0-9][a-z0-9_-]*)\[(\d+)\](?: \(id [^)]*\))?: (.*)$`)
	ruleProblem       = regexp.MustCompile(`^rule (\d+): (.*)$`)
	optionDuplicate   = regexp.MustCompile(`^config "options" lists ("(?:[^"\\]|\\.)*") more than once`)
	optionItem        = regexp.MustCompile(`^config "options" item (\d+) (?:has an empty value|needs a value)`)
)

// problemsOf returns the problems a service call reported, or the call's
// error as one problem, and false when err is not about the definition.
func problemsOf(err error) ([]string, bool) {
	var cerr *content.ConfigError
	if !errors.As(err, &cerr) {
		return nil, false
	}
	problems := append([]string{}, cerr.Problems...)
	if cerr.Err != nil {
		problems = append(problems, cerr.Err.Error())
	}

	return problems, true
}

// addErrorOnce adds a message under a key unless the key has one already.
func addErrorOnce(invalid *validation.Errors, key, message string) {
	if len(invalid.Messages(key)) == 0 {
		invalid.Add(key, message)
	}
}

// builderErrors maps the problems of a form's fields to the keys the
// builder attaches them to:
//
//	fields.<handle>        a problem with the field with that handle
//	fields.<handle>.if     one with its condition
//	fields.<handle>.config one with its settings
//	sections.<index>.if    one with a section's condition (index from 0)
//	form                   everything else
//
// Handles are unique across the form, groups included, so a handle names
// one field wherever it is. A field is named by its handle in the
// service's messages; one without a handle (or whose handle is not
// valid) can only be placed by its position in its section or group, which
// is not a path, so its problem goes under "form".
func builderErrors(problems []string) validation.Errors {
	var invalid validation.Errors
	for _, p := range problems {
		key, msg := builderProblem(p)
		addErrorOnce(&invalid, key, msg)
	}

	return invalid
}

// builderProblem places one problem.
func builderProblem(p string) (key, message string) {
	if m := namedFieldProblem.FindStringSubmatch(p); m != nil {
		handle, err := strconv.Unquote(m[1])
		if err == nil {
			key, rest := "fields."+handle, m[2]
			if cond, ok := strings.CutPrefix(rest, "if: "); ok {
				return key + ".if", conditionMessage(cond)
			}
			if strings.HasPrefix(rest, "config ") {
				key += ".config"
			}

			return key, fieldProblemMessage(rest)
		}
	}
	if m := posFieldProblem.FindStringSubmatch(p); m != nil {
		return keyForm, fmt.Sprintf("Field %s of a section or group can't be saved: %s", m[1], lowerFirst(fieldProblemMessage(m[2])))
	}
	if m := sectionProblem.FindStringSubmatch(p); m != nil {
		n, _ := strconv.Atoi(m[1])
		if cond, ok := strings.CutPrefix(m[2], "if: "); ok {
			return fmt.Sprintf("sections.%d.if", n-1), conditionMessage(cond)
		}

		return fmt.Sprintf("sections.%d", n-1), sentence(m[2])
	}
	if m := connectionProblem.FindStringSubmatch(p); m != nil {
		return keyForm, fmt.Sprintf("The %s connection %s no longer fits the form (change it on the Connect tab): %s", m[1], ordinalOf(m[2]), lowerFirst(sentence(m[3])))
	}

	return keyForm, sentence(p)
}

// ordinalOf words a zero-based index as "number N".
func ordinalOf(index string) string {
	n, _ := strconv.Atoi(index)

	return fmt.Sprintf("number %d", n+1)
}

// lowerFirst makes the first letter of s lower case, to continue a
// sentence.
func lowerFirst(s string) string {
	if s == "" {
		return s
	}

	return strings.ToLower(s[:1]) + s[1:]
}

// fieldProblemMessage words a problem with a field for the builder.
func fieldProblemMessage(rest string) string {
	switch {
	case strings.HasPrefix(rest, "handle ") && strings.Contains(rest, " is invalid: "):
		return "Use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, up to 64 characters."
	case strings.Contains(rest, " is reserved for the form itself"):
		name, _, _ := strings.Cut(rest, " is reserved")
		return name + " is reserved for the form itself, so a field can't use it as a handle. Choose another."
	case strings.HasPrefix(rest, "the handle is the form's honeypot name"):
		return "This is the name of the form's hidden spam-trap input, so a field can't use it. Choose another handle, or rename the spam trap in the form's settings."
	case strings.HasPrefix(rest, "handle is used more than once"):
		return "Another field has this handle. Handles must differ across the whole form, groups included."
	case strings.HasPrefix(rest, "unknown type "):
		return "The form can't use this field type. Choose another type."
	case rest == "type is required":
		return "Choose a field type."
	case strings.Contains(rest, "takes no value, so it cannot be required"):
		return "This field only shows content and takes no answer, so it can't be required."
	case strings.HasPrefix(rest, "only a group has fields"):
		return "Only a group can contain other fields."
	case strings.HasPrefix(rest, `config "options" is required`), strings.HasPrefix(rest, `config "options" must list at least one value`):
		return "Add at least one option."
	case strings.HasPrefix(rest, `config "dictionary"`):
		return "Choose which list to pick from."
	}
	if m := optionDuplicate.FindStringSubmatch(rest); m != nil {
		return fmt.Sprintf("Two options have the value %s. Give each option its own value.", m[1])
	}
	if m := optionItem.FindStringSubmatch(rest); m != nil {
		n, _ := strconv.Atoi(m[1])
		return fmt.Sprintf("Option %d needs a value.", n+1)
	}

	return sentence(rest)
}

// conditionMessage words a problem with a condition.
func conditionMessage(rest string) string {
	if m := ruleProblem.FindStringSubmatch(rest); m != nil {
		n, body := m[1], m[2]
		switch {
		case strings.HasPrefix(body, "field is required"):
			return fmt.Sprintf("Rule %s needs a field to look at.", n)
		case strings.HasPrefix(body, "field ") && strings.Contains(body, "takes no value"):
			return fmt.Sprintf("Rule %s looks at a field that takes no answer. Choose a field the visitor fills in.", n)
		case strings.HasPrefix(body, "field ") && (strings.Contains(body, "is not an input field of the form") || strings.Contains(body, "comes later in the form")):
			return fmt.Sprintf("Rule %s looks at a field that isn't above this one. Choose a field that comes earlier in the form.", n)
		case strings.HasPrefix(body, "operator ") && strings.Contains(body, "needs a value"):
			return fmt.Sprintf("Rule %s needs a value to compare with.", n)
		case strings.HasPrefix(body, "operator ") && strings.Contains(body, "is unknown"):
			return fmt.Sprintf("Rule %s has an operator the form doesn't know. Choose one from the list.", n)
		case strings.HasPrefix(body, "is is required"):
			return fmt.Sprintf("Rule %s needs an operator, such as \"is\" or \"contains\".", n)
		}

		return fmt.Sprintf("Rule %s: %s", n, lowerFirst(sentence(body)))
	}
	switch {
	case strings.HasPrefix(rest, "rules is empty"):
		return "Add at least one rule, or turn the condition off."
	case strings.HasPrefix(rest, "match is "):
		return `Choose "all" or "any".`
	case strings.HasPrefix(rest, "has ") && strings.Contains(rest, " rules: use at most "):
		return "There are too many rules. Remove some."
	}

	return sentence(rest)
}

// settingsErrors maps the problems of a form's settings to the keys of the
// settings page: title, submit_label, store, retention_days, success,
// redirect, honeypot, honeypot_behavior, access.<key>, config.<field>, and
// form for everything else.
func settingsErrors(problems []string) validation.Errors {
	var invalid validation.Errors
	for _, p := range problems {
		key, msg := settingsProblem(p)
		addErrorOnce(&invalid, key, msg)
	}

	return invalid
}

// settingsProblem places one problem.
func settingsProblem(p string) (key, message string) {
	switch {
	case strings.HasPrefix(p, "honeypot_behavior "):
		if strings.Contains(p, "needs store: true") {
			return "honeypot_behavior", `Keeping caught submissions as spam needs the form to keep submissions. Turn "Keep submissions" on, or choose "Ignore it".`
		}

		return "honeypot_behavior", `Choose "Ignore it" or "Keep it as spam".`
	case strings.HasPrefix(p, "honeypot "):
		return "honeypot", "Use lowercase letters, digits, hyphens, and underscores, starting with a letter or digit, or leave it empty to turn the spam trap off."
	case strings.HasPrefix(p, "retention_days "):
		return "retention_days", "Use a whole number of days, or 0 to keep submissions until they are deleted."
	case strings.HasPrefix(p, "redirect "):
		return "redirect", `Use a path on this site that starts with a single "/", such as /thanks.`
	case strings.HasPrefix(p, "access: limit_period "):
		return "access.limit_period", "Choose how the limit is counted."
	case strings.HasPrefix(p, "access: limit "):
		return "access.limit", "Use a whole number of submissions, or 0 for no limit."
	case strings.HasPrefix(p, "config: "):
		field, rest, _ := strings.Cut(strings.TrimPrefix(p, "config: "), " ")

		return "config." + field, sentence(rest)
	}
	if m := namedFieldProblem.FindStringSubmatch(p); m != nil && strings.HasPrefix(m[2], "the handle is the form's honeypot name") {
		return "honeypot", "A field of the form already has this name. Choose another name for the spam trap."
	}

	return keyForm, sentence(p)
}

// connectorErrors maps the problems of a form's connections, after one
// connector's list was replaced, to the keys of its page:
// connections.<index>.<field>, with if, id, and enabled for the
// connection's own keys, and form for everything else, such as a problem
// with another connector's connections.
func connectorErrors(connector string, problems []string) validation.Errors {
	var invalid validation.Errors
	for _, p := range problems {
		key, msg := connectorProblem(connector, p)
		addErrorOnce(&invalid, key, msg)
	}

	return invalid
}

// connectorProblem places one problem.
func connectorProblem(connector, p string) (key, message string) {
	if m := connectionProblem.FindStringSubmatch(p); m != nil {
		if m[1] != connector {
			return keyForm, fmt.Sprintf("The %s connection %s no longer fits the form (change it on its page): %s", m[1], ordinalOf(m[2]), lowerFirst(sentence(m[3])))
		}
		base := "connections." + m[2]
		switch rest := m[3]; {
		case strings.HasPrefix(rest, "if: "):
			return base + ".if", conditionMessage(strings.TrimPrefix(rest, "if: "))
		case strings.HasPrefix(rest, "id "):
			if strings.Contains(rest, "already used") {
				return base + ".id", "Another connection has this id."
			}

			return base + ".id", `Use 1 to 64 letters, digits, "_" and "-".`
		case strings.HasPrefix(rest, "enabled "):
			return base + ".enabled", "Turn the connection on or off."
		default:
			field, tail, _ := strings.Cut(rest, " ")

			return base + "." + field, sentence(tail)
		}
	}

	return keyForm, sentence(p)
}
