package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
)

// The preview tools' names.
const (
	ToolPreviewEntry = "preview_entry"
	ToolEndPreview   = "end_preview"
)

// PreviewInput is what a preview shows: an entry's values as an agent
// proposes them, before they are saved.
type PreviewInput struct {
	// Collection is the collection's handle.
	Collection string
	// Entry is the ID of the stored entry, or empty for one not saved yet.
	Entry string
	// Values are the entry's field values by handle, as create_entry takes
	// them.
	Values map[string]any
	// Slug is the entry's slug, or empty to derive it from the title.
	Slug string
	// Status is the entry's status: draft or published; empty when the
	// caller gave none (see KeepStatus).
	Status content.Status
	// Date is the entry's date, or the zero time for none.
	Date time.Time
	// KeepSlug, KeepStatus, KeepDate, and KeepValues are set when the
	// caller left the attribute out: Slug, Status, Date, or Values is
	// ignored, and the service fills it in, the same for every surface:
	// the stored entry's when Entry names one, a preview's own slug,
	// status, and date when updating one, and otherwise a slug derived
	// from the title, the status draft, no date, and no values.
	KeepSlug, KeepStatus, KeepDate, KeepValues bool
}

// PreviewResult is a preview that has been started or updated.
type PreviewResult struct {
	// Token identifies the preview, for updating or ending it.
	Token string
	// URL is the entry's public page, with the preview's token, which a
	// person signed in to the control panel can open.
	URL string
	// ExpiresAt is when the preview ends unless it is updated first.
	ExpiresAt time.Time
	// Problems lists the values the preview left out because their fields
	// refuse them, or nil when none was left out.
	Problems *content.ValidationError
}

// PreviewService is the part of the service layer the preview tools use.
// When the Service given to [NewServer] implements it too, as
// (*skriveri.CMS).MCPService does, the server has the tools preview_entry
// and end_preview: they show a proposed change on the entry's public page
// without saving it.
type PreviewService interface {
	// PreviewStart keeps in as a new preview, and returns its token and URL.
	// A refused slug, status, or date is an error; a value its field refuses
	// is left out and listed in the result's Problems.
	PreviewStart(ctx context.Context, in PreviewInput) (*PreviewResult, error)
	// PreviewUpdate replaces the values of the preview with token, and keeps
	// it for longer. An unknown or expired token is an error.
	PreviewUpdate(ctx context.Context, token string, in PreviewInput) (*PreviewResult, error)
	// PreviewEnd ends the preview with token, so its URL shows the page as
	// visitors see it.
	PreviewEnd(ctx context.Context, token string) error
}

// PreviewJSON presents a preview as the preview tools and the
// skriveri:entry:preview command return it: token, url, expires_at (RFC
// 3339, in UTC), and problems. problems is null when no value was left out;
// otherwise it has the collection, entry, blueprint, and errors of a
// validation error, each error with its field, rule, message, and, for a
// nested value, its path.
func PreviewJSON(p *PreviewResult) map[string]any {
	out := map[string]any{
		"token":      p.Token,
		"url":        p.URL,
		"expires_at": p.ExpiresAt.UTC().Format(time.RFC3339),
		"problems":   nil,
	}
	if verr := p.Problems; verr != nil {
		list, _ := fieldErrors(verr.Errors)
		out["problems"] = map[string]any{
			"collection": orNull(verr.Collection),
			"entry":      orNull(verr.Entry),
			"blueprint":  orNull(verr.Blueprint),
			"errors":     list,
		}
	}

	return out
}

// registerPreview adds the preview tools when the service has them, unless
// readOnly is set: a read-only server offers none of the tools that write.
func (t *tools) registerPreview(add func(*sdk.Tool, handler), readOnly bool) {
	if _, ok := t.svc.(PreviewService); !ok || readOnly {
		return
	}
	no := false
	add(&sdk.Tool{
		Name:        ToolPreviewEntry,
		Title:       "Preview an entry's change",
		Description: "Show a proposed change to an entry on its public page before it is saved. It does not save anything: it returns a link that a person signed in to the control panel can open to see the entry's page with these values. The link expires 30 minutes after the last update. Pass token to update that preview instead of starting one (slug, status, and date you leave out stay as the preview has them), and end_preview to end it.",
		InputSchema: objectSchema(map[string]any{
			"collection": prop("string", "The entry's collection handle, such as \"blog\"."),
			"id":         prop("string", "The stored entry's ID, a 26-character ULID, when the change is to an existing entry. Leave it out for an entry that does not exist yet."),
			"data": map[string]any{
				"type":        "object",
				"description": "The entry's field values by handle, as create_entry takes them: the whole set the preview shows, not a merge. Omitted with id, the stored entry's values are shown.",
			},
			"slug":   prop("string", "The entry's slug. Omitted with id, the stored entry's slug; otherwise derived from data.title. With token, omitted keeps the preview's slug."),
			"status": enumProp("The entry's status. Omitted with id, the stored entry's status; otherwise draft. With token, omitted keeps the preview's status.", "draft", "published"),
			"date":   prop("string", "The entry's publication date: RFC 3339, or YYYY-MM-DD. Omitted with id, the stored entry's date; \"\" for none. With token, omitted keeps the preview's date."),
			"token":  prop("string", "A preview's token from an earlier call: update that preview with this change instead of starting one. Without id, data is required. data replaces the preview's values; slug, status, and date you omit stay as the preview has them."),
		}, "collection"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no},
	}, t.previewEntry)

	add(&sdk.Tool{
		Name:        ToolEndPreview,
		Title:       "End a preview",
		Description: "End a preview that preview_entry started, so that its link shows the entry's page as visitors see it. The preview's link stops showing the proposed values.",
		InputSchema: objectSchema(map[string]any{
			"token": prop("string", "The preview's token, from preview_entry."),
		}, "token"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &no, IdempotentHint: true, OpenWorldHint: &no},
	}, t.endPreview)
}

// previewEntry starts a preview, or updates one when token is given. What
// the arguments leave out, the service fills in: with an entry's ID, the
// stored entry's, as update_entry leaves out what it does not change; when
// it updates a preview, the slug, status, and date left out are the
// preview's own; and a new entry is a draft.
func (t *tools) previewEntry(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Collection string         `json:"collection"`
		ID         string         `json:"id"`
		Data       map[string]any `json:"data"`
		Slug       string         `json:"slug"`
		Status     *string        `json:"status"`
		Date       *string        `json:"date"`
		Token      string         `json:"token"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("collection", args.Collection, `"blog"`); err != nil {
		return nil, err
	}
	// What the call leaves out, the service fills in: the stored entry's,
	// or the preview's own, the same for the console command.
	in := PreviewInput{Collection: args.Collection, Entry: args.ID, Values: args.Data, Slug: args.Slug,
		KeepSlug: args.Slug == "", KeepStatus: args.Status == nil, KeepDate: args.Date == nil, KeepValues: args.Data == nil}
	if args.Status != nil {
		in.Status = content.Status(*args.Status)
		in.KeepStatus = in.Status == ""
	}
	if args.Date != nil && *args.Date != "" {
		d, problem := parseDate(*args.Date)
		if problem != nil {
			return nil, &content.ValidationError{Collection: args.Collection, Entry: args.ID, Errors: []content.FieldError{*problem}}
		}
		in.Date = d
	}
	if args.Token != "" && args.ID == "" && args.Data == nil {
		return nil, invalidArgs("data", "Pass data: an update replaces the values the preview shows, and without id there is no stored entry to show instead.")
	}

	svc := t.svc.(PreviewService)
	var res *PreviewResult
	var err error
	if args.Token != "" {
		res, err = svc.PreviewUpdate(ctx, args.Token, in)
	} else {
		res, err = svc.PreviewStart(ctx, in)
	}
	if err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("Preview ready at %s, expiring %s. Nothing was saved.", res.URL, res.ExpiresAt.UTC().Format(time.RFC3339))
	if res.Problems != nil {
		summary += fmt.Sprintf(" %s left out: see problems.", plural(len(res.Problems.Errors), "value was", "values were"))
	}

	return success(summary, PreviewJSON(res)), nil
}

// endPreview ends the preview a token names.
func (t *tools) endPreview(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Token string `json:"token"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("token", args.Token, `"<the token preview_entry returned>"`); err != nil {
		return nil, err
	}
	if err := t.svc.(PreviewService).PreviewEnd(ctx, args.Token); err != nil {
		return nil, err
	}

	return success("Ended the preview: its link shows the page as visitors see it.", map[string]any{"ended": true}), nil
}
