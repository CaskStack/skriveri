package skriveri

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/caskstack/skriveri/content"
)

// handleSchemaPattern is what a handle looks like, as a JSON Schema
// pattern.
const handleSchemaPattern = "^[a-z0-9][a-z0-9_-]{0,63}$"

// quotedPattern finds the quoted words in a message.
var quotedPattern = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// FormDefinitionSchema returns a JSON Schema (draft 2020-12) of a form's
// YAML file, so an agent can learn how to write one: every top-level key,
// the sections, the fields with each registered field type and the config
// it takes, the conditions and their operators, the access restrictions,
// and the connections each registered connector takes with their settings.
// Rules the schema cannot say, such as that a condition may only name a
// field defined earlier, are checked when the form is saved
// ([CMS.SaveForm], [CMS.ValidateForm]), with messages that say what to fix.
func (c *CMS) FormDefinitionSchema() map[string]any {
	str := map[string]any{"type": "string"}
	handle := map[string]any{"type": "string", "pattern": handleSchemaPattern}
	props := map[string]any{
		"title":        map[string]any{"type": "string", "description": "The form's name, such as \"Contact\"."},
		"submit_label": map[string]any{"type": "string", "description": `The submit button's text. Default "Submit".`},
		"store":        map[string]any{"type": "boolean", "description": "Whether submissions are kept. Default true. A form that does not store only sends submissions on, through its connections, and needs an enabled connection."},
		"honeypot": map[string]any{"type": "string", "pattern": "^([a-z0-9][a-z0-9_-]{0,63})?$",
			"description": `The name of the hidden input that bots fill in. Default "fax_number"; "" turns the honeypot off. No field may have this handle.`},
		"honeypot_behavior": map[string]any{"enum": []string{"ignore", "spam"}, "description": `What happens to a submission that fills the honeypot: "ignore" drops it (the default), "spam" keeps it as spam and needs store: true.`},
		"success":           map[string]any{"type": "string", "description": `The message shown after a submission. Default "Thanks. Your submission has been received."`},
		"redirect": map[string]any{"type": "string", "pattern": `^/([^/\s\\][^\s\\]*)?$`,
			"description": `A local path to send the visitor to after a submission, such as "/thanks": it starts with one "/", and has no scheme or host.`},
		"retention_days": map[string]any{"type": "integer", "minimum": 0, "description": "Delete submissions older than this many days. 0 or absent keeps them until they are deleted."},
		"access": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"description":          "Who may submit, and when.",
			"properties": map[string]any{
				"close_at":       map[string]any{"type": "string", "format": "date-time", "description": "When the form stops taking submissions, such as 2027-01-31T23:59:00Z."},
				"limit":          map[string]any{"type": "integer", "minimum": 0, "description": "How many submissions the form takes in limit_period. 0 or absent means no limit."},
				"limit_period":   map[string]any{"enum": []string{"total", "day", "week", "month"}, "description": `What limit counts over, by the application's time zone. Default "total".`},
				"require_login":  map[string]any{"type": "boolean", "description": "Only signed-in visitors may submit."},
				"closed_message": str,
				"login_message":  str,
			},
		},
		"sections": map[string]any{
			"type":        "array",
			"description": "The form's fields in sections. Write either sections or fields, not both.",
			"items":       map[string]any{"$ref": "#/$defs/section"},
		},
		"fields": map[string]any{
			"type":        "array",
			"description": "A form with one section and no section text may list its fields here instead of sections.",
			"items":       map[string]any{"$ref": "#/$defs/field"},
		},
		"connections": c.connectionsSchema(),
		"config":      c.configSchema(),
	}

	return map[string]any{
		"$schema":              content.JSONSchemaDialect,
		"title":                "Skriveri form",
		"description":          "A form's YAML file, content/forms/<handle>.yaml. The handle is the file name.",
		"type":                 "object",
		"additionalProperties": false,
		"properties":           props,
		"not":                  map[string]any{"required": []string{"fields", "sections"}},
		"$defs": map[string]any{
			"section": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"fields"},
				"properties": map[string]any{
					"display":      map[string]any{"type": "string", "description": "The section's heading."},
					"instructions": map[string]any{"type": "string", "description": "Text under the heading."},
					"if":           map[string]any{"$ref": "#/$defs/conditions", "description": "Show the section only when these conditions are met."},
					"fields":       map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/field"}},
				},
			},
			"field":      c.fieldSchema(handle),
			"conditions": conditionsSchema(handle),
		},
	}
}

// conditionsSchema describes an `if:`.
func conditionsSchema(handle map[string]any) map[string]any {
	ops := content.ConditionOperators()
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"rules"},
		"description":          "Conditions: the thing applies when all (or any) of the rules hold. A rule may only name an input field defined earlier in the form.",
		"properties": map[string]any{
			"match": map[string]any{"enum": []string{"all", "any"}, "description": `"all" (the default) needs every rule to hold, "any" one.`},
			"rules": map[string]any{
				"type":     "array",
				"minItems": 1,
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"field", "is"},
					"properties": map[string]any{
						"field": handle,
						"is":    map[string]any{"enum": ops, "description": "The operator. empty and not_empty take no value; one_of takes a list."},
						"value": map[string]any{"description": "What the field's value is compared with."},
					},
				},
			},
		},
	}
}

// fieldSchema describes a form field: the field types, and for each the
// config it takes.
func (c *CMS) fieldSchema(handle map[string]any) map[string]any {
	names := c.forms.types.Names()
	var branches []any
	for _, name := range names {
		t, _ := c.forms.types.Get(name)
		then := map[string]any{}
		desc, schema := describeFormType(t)
		if desc != "" {
			then["description"] = desc
		}
		cfg := map[string]any{"type": "object"}
		if keys, none, ok := probeConfigKeys(t); ok {
			if none {
				cfg["maxProperties"] = 0
			} else {
				cp := make(map[string]any, len(keys))
				for _, k := range keys {
					cp[k] = map[string]any{}
				}
				cfg["properties"] = cp
				cfg["additionalProperties"] = false
			}
		}
		props := map[string]any{"config": cfg}
		if !t.Input() {
			props["required"] = map[string]any{"const": false}
		}
		then["properties"] = props
		if schema != nil {
			then["x-submission-value"] = schema
		}
		then["x-input"] = t.Input()
		branches = append(branches, map[string]any{
			"if":   map[string]any{"properties": map[string]any{"type": map[string]any{"const": name}}, "required": []string{"type"}},
			"then": then,
		})
	}

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"handle", "type"},
		"properties": map[string]any{
			"handle":       map[string]any{"type": "string", "pattern": handleSchemaPattern, "description": "The key of the field's value in a submission. Unique across the whole form, groups included. Not the honeypot's name, nor _token, _form, id, or date."},
			"type":         map[string]any{"enum": names, "description": "The field type; its config is under config."},
			"display":      map[string]any{"type": "string", "description": "The label visitors see."},
			"instructions": map[string]any{"type": "string", "description": "Help shown with the field."},
			"required":     map[string]any{"type": "boolean", "description": "The field must have a value (only for fields that take one)."},
			"config":       map[string]any{"type": "object", "description": "The type's settings. Every field that takes a value also takes placeholder, autocomplete, and width (full or half)."},
			"if":           map[string]any{"$ref": "#/$defs/conditions", "description": "Ask the field only when these conditions are met; otherwise it is not validated, stored, or sent."},
			"fields":       map[string]any{"type": "array", "description": "A group's fields, which store their values flat.", "items": map[string]any{"$ref": "#/$defs/field"}},
		},
		"allOf": branches,
	}
}

// describeFormType returns what a field type says of a value and the
// schema of one, recovering from a type that cannot describe a field with
// no config.
func describeFormType(t content.FormFieldType) (desc string, schema map[string]any) {
	defer func() {
		if recover() != nil {
			desc, schema = "", nil
		}
	}()
	f := content.Field{Handle: "field", Type: t.Name()}
	if t.Input() {
		desc = "Takes " + t.Describe(f) + "."
		schema = t.Schema(f)
	} else {
		desc = "Takes no value: it is part of the layout."
	}

	return desc, schema
}

// probeConfigKeys finds the config keys a field type takes by asking it to
// check a config with a key it cannot know, whose refusal lists them. It
// returns ok false when the type says nothing of its keys (any config is
// then described as free), and none when it takes no config at all.
func probeConfigKeys(t content.FormFieldType) (keys []string, none, ok bool) {
	cc, isChecker := t.(content.ConfigChecker)
	if !isChecker {
		return nil, false, false
	}
	var err error
	func() {
		defer func() { _ = recover() }()
		err = cc.CheckConfig(content.Field{Handle: "field", Type: t.Name(), Config: map[string]any{"x-probe": true}})
	}()
	if err == nil {
		return nil, false, false
	}
	msg := err.Error()
	if strings.Contains(msg, "takes no config") {
		return nil, true, true
	}
	_, list, found := strings.Cut(msg, "use one of ")
	if !found {
		return nil, false, false
	}
	for _, q := range quotedPattern.FindAllString(list, -1) {
		if k, err := strconv.Unquote(q); err == nil {
			keys = append(keys, k)
		}
	}

	return keys, false, len(keys) > 0
}

// connectionsSchema describes the connections: for each registered
// connector the settings it takes.
func (c *CMS) connectionsSchema() map[string]any {
	base := map[string]any{
		"id":      map[string]any{"type": "string", "pattern": "^[A-Za-z0-9_-]{1,64}$", "description": "The connection's identifier, unique across the form's connections, such as a ULID."},
		"enabled": map[string]any{"type": "boolean", "description": "Default true."},
		"if":      map[string]any{"$ref": "#/$defs/conditions", "description": "Send only the submissions that meet these conditions."},
	}
	props := map[string]any{}
	for _, conn := range c.FormConnectors() {
		items := map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"title":                conn.Title(),
			"description":          conn.Description(),
		}
		p := make(map[string]any, len(base))
		for k, v := range base {
			p[k] = v
		}
		required := []string{"id"}
		fields, err := connectorSettings(conn, &content.Form{})
		if err == nil {
			for _, f := range fields {
				ft, ok := c.forms.settingsTypes.Get(f.Type)
				if !ok {
					p[f.Handle] = map[string]any{}
					continue
				}
				sp := safeSchema(ft, f)
				if f.Display != "" {
					sp["title"] = f.Display
				}
				if f.Instructions != "" {
					sp["description"] = f.Instructions
				}
				p[f.Handle] = sp
				if f.Required {
					required = append(required, f.Handle)
				}
			}
		}
		items["properties"] = p
		items["required"] = required
		props[conn.Handle()] = map[string]any{"type": "array", "items": items, "description": fmt.Sprintf("Connections to the %s connector.", conn.Handle())}
	}

	return map[string]any{
		"type":        "object",
		"description": "What happens with a submission, by connector handle: a list of connections for each, every one with an id.",
		"properties":  props,
		"additionalProperties": map[string]any{
			"type":        "array",
			"description": "A connector that is not registered here: saving the form is refused.",
			"items":       map[string]any{"type": "object", "required": []string{"id"}, "properties": base},
		},
	}
}

// safeSchema returns a field type's schema for a field, or an empty one
// when it cannot say.
func safeSchema(t content.FieldType, f content.Field) (schema map[string]any) {
	defer func() {
		if recover() != nil || schema == nil {
			schema = map[string]any{}
		}
	}()

	return t.Schema(f)
}

// configSchema describes the settings extensions add to forms, under
// config.
func (c *CMS) configSchema() map[string]any {
	bp := c.formConfigBlueprint("")
	if bp == nil {
		return map[string]any{"type": "object", "maxProperties": 0, "description": "Settings that extensions add to forms. No installed extension adds any."}
	}
	schema := bp.JSONSchema(c.forms.settingsTypes)
	delete(schema, "$schema")
	schema["description"] = "Settings that extensions add to forms."

	return schema
}
