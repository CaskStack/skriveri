package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Handler is a tool's logic: it decodes its raw arguments and returns a
// result, or an error that becomes a tool error. An error the service
// layer returns, an [*Error], or any error with Code and Message methods
// (and optionally Details) becomes {code, message, ...details}.
type Handler func(ctx context.Context, args json.RawMessage) (*sdk.CallToolResult, error)

// Tool is a tool an [Extension] adds.
type Tool struct {
	// Tool describes the tool: its name, title, description, input
	// schema, and annotations.
	Tool *sdk.Tool
	// Handler runs it.
	Handler Handler
	// Writes marks a tool that changes content, which a read-only server
	// leaves out.
	Writes bool
}

// Extension adds to a server: tools of its own, a wrapper around every
// tool's handler, and instructions. Pass extensions in
// [Options.Extensions]; (*skriveri.CMS).MCPOptions collects them from the
// CMS's extensions.
type Extension struct {
	// Instructions are added to the end of the server's instructions,
	// after a blank line.
	Instructions string
	// Tools are added after the built-in ones.
	Tools []Tool
	// Wrap, when set, wraps every tool's handler, built-in or not, in
	// the order the extensions are listed. It may change the tool's
	// description and input schema, such as to add an argument, before
	// the server lists it; it returns h to leave a tool as it is.
	Wrap func(tool *sdk.Tool, h Handler) Handler
}

// Error is a failed tool call: a code, a message, and details an agent can
// act on. It becomes a result with isError set, whose structured content
// is {code, message, ...details} and whose text says the same. A Handler
// returns one for a failure the service layer's errors don't describe.
type Error struct {
	// Code is the error's code, such as "invalid_arguments".
	Code string
	// Message says what is wrong and what to do about it.
	Message string
	// Details are more keys of the structured content.
	Details map[string]any
	// Lines are extra lines for the text rendering, such as one per
	// failing field.
	Lines []string
}

// toolError is the package's own name for an Error.
type toolError = Error

// coded is an error that carries its own code and message, such as the
// content package's errors, and an extension's.
type coded interface {
	error
	Code() string
	Message() string
}

// detailed is a coded error with details for the structured content.
type detailed interface {
	Details() map[string]any
}

// codedFailure returns the tool error of an error that carries its own
// code, or nil.
func codedFailure(err error) *toolError {
	var c coded
	if !errors.As(err, &c) {
		return nil
	}
	te := &toolError{Code: c.Code(), Message: c.Message()}
	if d, ok := c.(detailed); ok {
		te.Details = d.Details()
	}

	return te
}

// Success returns a tool's result: a summary line, then structured as
// JSON, which is also the result's structured content.
func Success(summary string, structured map[string]any) *sdk.CallToolResult {
	return success(summary, structured)
}

// Decode reads a tool's arguments into v, refusing unknown arguments and
// keeping numbers exact (as json.Number). Its errors are
// invalid_arguments errors that name the argument and what it should be.
func Decode(raw json.RawMessage, v any) error {
	return decode(raw, v)
}

// ObjectSchema returns the JSON Schema of a tool's arguments: an object
// with the given properties, of which required are required, and no
// others.
func ObjectSchema(props map[string]any, required ...string) map[string]any {
	return objectSchema(props, required...)
}

// Prop returns the JSON Schema of an argument of a type, such as "string",
// with a description.
func Prop(typ, description string) map[string]any {
	return prop(typ, description)
}

// MessageProp returns the schema of the message argument of a tool that
// changes content; what is "entry" or "global set". Pass the argument to
// [WithMessage].
func MessageProp(what string) map[string]any {
	return messageProp(what)
}

// WithMessage returns ctx carrying message for the history of the change
// a tool makes, when svc records one.
func WithMessage(ctx context.Context, svc Service, message string) context.Context {
	return (&tools{svc: svc}).withMessage(ctx, message)
}

// InvalidArgs returns an invalid_arguments error about one argument.
func InvalidArgs(argument, message string) *Error {
	return &Error{Code: CodeInvalidArguments, Message: message, Details: map[string]any{"argument": argument}}
}

// RequireArg returns an invalid_arguments error unless s is set; example
// is a valid value, such as `"no"`.
func RequireArg(name, s, example string) error {
	return requireArg(name, s, example)
}

// EntryJSON presents an entry as get_entry does.
func EntryJSON(ctx context.Context, svc Service, id string) (map[string]any, error) {
	t := &tools{svc: svc}
	e, err := svc.Entry(ctx, id)
	if err != nil {
		return nil, err
	}

	return t.entryJSON(ctx, e)
}

// AddProp adds an argument to a tool's input schema, as an
// [Extension.Wrap] does before the server lists the tool.
func AddProp(tool *sdk.Tool, name string, schema map[string]any) {
	if s, ok := tool.InputSchema.(map[string]any); ok {
		if props, ok := s["properties"].(map[string]any); ok {
			props[name] = schema
		}
	}
}

// TakeArg removes an argument from a tool's raw arguments and decodes it
// into v, reporting whether it was there. Handlers of the arguments an
// [Extension.Wrap] adds use it, so the wrapped handler, which refuses
// unknown arguments, never sees them.
func TakeArg(raw json.RawMessage, name string, v any) (json.RawMessage, bool, error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return raw, false, nil
	}
	val, ok := args[name]
	if !ok {
		return raw, false, nil
	}
	if err := json.Unmarshal(val, v); err != nil {
		return raw, true, InvalidArgs(name, "The argument \""+name+"\" has the wrong type: "+strings.TrimPrefix(err.Error(), "json: "))
	}
	delete(args, name)
	rest, err := json.Marshal(args)
	if err != nil {
		return raw, true, err
	}

	return rest, true, nil
}

// Failure returns the tool error the server makes of err, a handler's
// error, so that an [Extension.Wrap] can change it, such as to reword a
// refusal.
func Failure(ctx context.Context, svc Service, err error) *Error {
	return (&tools{svc: svc}).fail(ctx, err)
}

// Restructure changes a successful result's structured content with
// change, and rewrites its text to match, so that an [Extension.Wrap] can
// add to what a tool returns. A result without structured content, or an
// error result, is returned as it is.
func Restructure(res *sdk.CallToolResult, change func(structured map[string]any)) *sdk.CallToolResult {
	if res == nil || res.IsError {
		return res
	}
	structured, ok := res.StructuredContent.(map[string]any)
	if !ok {
		return res
	}
	change(structured)
	summary := ""
	if len(res.Content) > 0 {
		if tc, ok := res.Content[0].(*sdk.TextContent); ok {
			summary, _, _ = strings.Cut(tc.Text, "\n\n")
		}
	}

	return success(summary, structured)
}
