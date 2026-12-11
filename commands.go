package skriveri

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The console commands. Each prints a tidy table for people and, with
// --json, stable JSON on standard output for scripts and agents, in the
// shapes of docs/control-panel-contract.md. Messages go to standard error.

// commands returns the package's console commands, bound to c.
func (c *CMS) commands() []laravel.Command {
	return c.extendCommands(append([]laravel.Command{
		&collectionsCommand{cms: c},
		&entriesCommand{cms: c},
		&entryCommand{cms: c},
		&schemaCommand{cms: c},
		&doctorCommand{cms: c},
		&makeCollectionCommand{cms: c},
		&exportCommand{cms: c},
		&importCommand{cms: c},
		&assetsCommand{cms: c},
		&assetAddCommand{cms: c},
		&assetDeleteCommand{cms: c},
	}, append(append(append(c.taxonomyCommands(), c.globalCommands()...), c.revisionCommands()...), c.formCommands()...)...))
}

// WriteJSON writes v to a command's standard output as indented JSON,
// without escaping HTML, as every skriveri:* command's --json output is.
func WriteJSON(con *console.Console, v any) error {
	return writeJSON(con, v)
}

// writeJSON writes v to standard output as indented JSON.
func writeJSON(con *console.Console, v any) error {
	enc := json.NewEncoder(con.Stdout())
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	return enc.Encode(v)
}

// Error codes in a command's JSON error. They match the MCP tools' codes
// where the two share a meaning.
const (
	codeInvalidArguments   = "invalid_arguments"
	codeCollectionNotFound = "collection_not_found"
	codeEntryNotFound      = "entry_not_found"
	codeValidationFailed   = "validation_failed"
	codeInvalidConfig      = "invalid_config"
	codeExists             = "exists"
	codeDatabase           = "database_unavailable"
	codeFailed             = "failed"
)

// commandError is a problem a command reports to whoever runs it: a
// message for people, and with --json the object
// {"error": {"code", "message", ...details}} on standard output.
type commandError struct {
	code    string
	message string
	details map[string]any
	// exit is the status the command exits with: 2 for a mistake in the
	// command line, 1 otherwise.
	exit int
}

func (e *commandError) Error() string { return e.message }

// CommandError is a problem a command reports to whoever runs it, which
// [CMS.FinishCommand] prints as a message, or with --json as
// {"error": {"code", "message", ...details}}, before exiting with Exit.
// An extension's commands return one for a mistake that no error of the
// service layer describes.
type CommandError struct {
	// Code is the error's code, such as "invalid_arguments".
	Code string
	// Message says what is wrong and how to fix it, starting
	// "skriveri: ".
	Message string
	// Details are more keys of the JSON error object.
	Details map[string]any
	// Exit is the status the command exits with: 2 for a mistake in the
	// command line, 1 (the default) otherwise.
	Exit int
}

// Error returns the message.
func (e *CommandError) Error() string { return e.Message }

// UsageError returns the error of a mistake in a command line, such as an
// invalid flag value: code invalid_arguments, naming the argument, and
// exit status 2.
func UsageError(argument, message string) *CommandError {
	return &CommandError{Code: codeInvalidArguments, Message: message, Details: map[string]any{"argument": argument}, Exit: 2}
}

// usageError reports a mistake in the command line, such as an invalid
// flag value. The command exits with status 2.
// required returns a usage error naming argument when the command got no
// arguments; example shows a complete command line. Commands declare their
// arguments optional to the framework and check them here, so a missing one
// is reported as the command's other errors are, in JSON with --json.
func required(con *console.Console, argument, example string) error {
	if len(con.Args) > 0 {
		return nil
	}
	return usageError(argument, "skriveri: the %s argument is missing: run it as %s", argument, example)
}

func usageError(argument, format string, args ...any) *commandError {
	return &commandError{
		code:    codeInvalidArguments,
		message: fmt.Sprintf(format, args...),
		details: map[string]any{"argument": argument},
		exit:    2,
	}
}

// commandError explains err for whoever runs a command, or returns nil
// when err is not one they can fix, such as a failed write.
func (c *CMS) commandError(ctx context.Context, err error) *commandError {
	var ce *commandError
	var exported *CommandError
	var notFound *storage.NotFoundError
	var verr *content.ValidationError
	var cerr *content.ConfigError
	if errors.As(err, &exported) {
		return &commandError{code: exported.Code, message: exported.Message, details: exported.Details, exit: cmp.Or(exported.Exit, 1)}
	}
	if ae := assetCommandError(err); ae != nil {
		return ae
	}
	if te := c.taxonomyCommandError(ctx, err); te != nil {
		return te
	}

	switch {
	case errors.As(err, &ce):
		return ce
	case errors.As(err, &notFound) && notFound.Kind == "collection":
		return c.unknownCollection(ctx, notFound.Key)
	case errors.As(err, &notFound) && notFound.Kind == content.KindGlobalSet:
		return c.unknownGlobal(ctx, notFound.Key)
	case errors.As(err, &notFound) && notFound.Kind == "entry":
		return &commandError{
			code:    codeEntryNotFound,
			message: fmt.Sprintf("skriveri: there is no entry %s: list a collection's entries with skriveri:entries <collection>", notFound.Key),
			details: map[string]any{"key": notFound.Key},
			exit:    1,
		}
	case errors.As(err, &verr):
		list := make([]map[string]any, len(verr.Errors))
		for i, fe := range verr.Errors {
			list[i] = map[string]any{"field": fe.Field, "rule": fe.Rule, "message": fe.Message}
		}
		return &commandError{code: codeValidationFailed, message: err.Error(), details: map[string]any{"errors": list}, exit: 1}
	case errors.As(err, &cerr):
		return &commandError{
			code:    codeInvalidConfig,
			message: err.Error(),
			details: map[string]any{"kind": cerr.Kind, "handle": cerr.Handle, "problems": cerr.Problems},
			exit:    1,
		}
	case asForbidden(err) != nil:
		ferr := asForbidden(err)
		return &commandError{code: content.CodeForbidden, message: err.Error(), details: map[string]any{"permission": ferr.Permission}, exit: 1}
	case errors.Is(err, ErrExists):
		return &commandError{code: codeExists, message: err.Error(), exit: 1}
	}
	var coded interface {
		error
		Code() string
		Message() string
	}
	if errors.As(err, &coded) {
		// Any other error that names its own code, such as an
		// extension's: its message, prefixed as the commands' are.
		ce := &commandError{code: coded.Code(), message: "skriveri: " + coded.Message(), exit: 1}
		if d, ok := coded.(interface{ Details() map[string]any }); ok {
			ce.details = d.Details()
		}
		return ce
	}

	return nil
}

// unknownCollection explains that no collection has a handle, listing
// those that exist.
func (c *CMS) unknownCollection(ctx context.Context, handle string) *commandError {
	handles := []string{}
	if cols, err := c.Collections(ctx); err == nil {
		for _, col := range cols {
			handles = append(handles, col.Handle)
		}
	}
	msg := fmt.Sprintf("skriveri: there is no collection %q: ", handle)
	if len(handles) == 0 {
		msg += "there are no collections yet; create one with skriveri:make:collection"
	} else {
		msg += "use one of " + strings.Join(handles, ", ")
	}

	return &commandError{
		code:    codeCollectionNotFound,
		message: msg,
		details: map[string]any{"collection": handle, "collections": handles},
		exit:    1,
	}
}

// finish reports the error a command's work returned. A problem the person
// running the command can fix is printed, as text or, with --json, as a
// JSON error object on standard output, and the command exits with status
// 1 (or 2 for a mistake in the command line) without reporting an
// application error. Any other error is returned, so the application
// reports it as usual; with --json its JSON error object is printed first.
func (c *CMS) finish(ctx context.Context, con *console.Console, asJSON bool, err error) error {
	return c.FinishCommand(ctx, con, asJSON, err)
}

// FinishCommand reports the error a command's work returned, as the
// skriveri:* commands do. A problem the person running the command can
// fix (an error of the service layer, a [*CommandError], or any error with
// Code and Message methods) is printed, as text or, with asJSON, as a JSON
// error object on standard output, and the command exits with status 1
// (or 2 for a mistake in the command line) without reporting an
// application error. Any other error is returned, so the application
// reports it as usual; with asJSON its JSON error object is printed first.
// An extension's commands end their Run with it.
func (c *CMS) FinishCommand(ctx context.Context, con *console.Console, asJSON bool, err error) error {
	var exit *console.ExitError
	if err == nil || errors.As(err, &exit) {
		// A command that chose its exit status has said what it had to.
		return err
	}
	ce := c.commandError(ctx, err)
	if ce == nil {
		if asJSON {
			_ = writeJSON(con, map[string]any{"error": map[string]any{"code": codeFailed, "message": err.Error()}})
		}
		return err
	}
	if asJSON {
		obj := map[string]any{"code": ce.code, "message": ce.message}
		for k, v := range ce.details {
			obj[k] = v
		}
		if err := writeJSON(con, map[string]any{"error": obj}); err != nil {
			return err
		}
	} else {
		con.Error(ce.message)
	}

	return console.Exit(ce.exit)
}

// statusText is an entry's status for people: draft, published, or
// scheduled for a published entry dated after now.
func statusText(e *content.Entry, now time.Time) string {
	if scheduled(e, now) {
		return "scheduled"
	}

	return status(e)
}

// problemKindText describes a problem's kind for people.
func problemKindText(kind string) string {
	switch kind {
	case ProblemUnreadable:
		return "unreadable (skipped)"
	case ProblemInvalid:
		return "invalid (still in use)"
	case ProblemMissing:
		return "missing (no content)"
	}

	return kind
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}

	return "no"
}

// valueText writes a data value on one line: strings as they are, other
// values as JSON.
func valueText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}

	return string(b)
}

// compoundSummary describes a compound value for a table cell: a group's
// map as "N fields", a grid's or replicator's list as "N items". It reports
// false for any other value, and for a list with no map in it.
func compoundSummary(v any) (string, bool) {
	isMap := func(e any) bool {
		_, ok := e.(map[string]any)

		return ok
	}
	switch x := v.(type) {
	case map[string]any:
		return fmt.Sprintf("%d fields", len(x)), true
	case []map[string]any:
		return fmt.Sprintf("%d items", len(x)), len(x) > 0
	case []any:
		if slices.ContainsFunc(x, isMap) {
			return fmt.Sprintf("%d items", len(x)), true
		}
	}

	return "", false
}

// tableValue is valueText for a table cell: a compound value shows its
// summary, and printCompound prints the value in full after the table.
func tableValue(v any) string {
	if s, ok := compoundSummary(v); ok {
		return s
	}

	return valueText(v)
}

// printCompound prints a compound value after a table, under the field's
// handle, as indented YAML with its dates in plain form, as --json shows
// them. Control characters are replaced, as printable does.
func printCompound(con *console.Console, handle string, v any) {
	b, err := content.EncodeYAML(content.PlainValue(v))
	if err != nil {
		con.Line(handle + ": " + printable(valueText(v)))

		return
	}
	con.Line(handle + ":")
	for line := range strings.SplitSeq(strings.TrimRight(printable(string(b)), "\n"), "\n") {
		con.Line("  " + line)
	}
}

// doctorCommand reports content problems.
type doctorCommand struct {
	cms  *CMS
	json bool
}

func (*doctorCommand) Name() string { return "skriveri:doctor" }
func (*doctorCommand) Description() string {
	return "Check the content for problems; exits with status 1 when there are any (--json for machine-readable output)"
}

func (cmd *doctorCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.json, "json", false, `Print a JSON array of {path, message, kind}, empty when all is well; kind is unreadable (the file was skipped), invalid (it is in use, with values that break its blueprint), or missing (the content directory was not found)`)
}

func (cmd *doctorCommand) Run(ctx context.Context, con *console.Console) error {
	problems := cmd.cms.Problems(ctx)
	if cmd.json {
		if problems == nil {
			problems = []Problem{}
		}
		if err := writeJSON(con, problems); err != nil {
			return err
		}
	} else if len(problems) > 0 {
		rows := make([][]string, len(problems))
		for i, p := range problems {
			rows[i] = []string{p.Path, problemKindText(p.Kind), p.Message}
		}
		con.Table([]string{"Path", "Kind", "Problem"}, rows)
	}
	if len(problems) > 0 {
		if len(problems) == 1 {
			con.Error("Found 1 problem.")
		} else {
			con.Errorf("Found %d problems.", len(problems))
		}
		return console.Exit(1)
	}
	if !cmd.json {
		con.Success("No problems found.")
	}

	return nil
}
