package mcp

import (
	"context"
	"encoding/json"
	"errors"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// Working copy tool names.
const (
	ToolGetWorkingCopy     = "get_working_copy"
	ToolSaveWorkingCopy    = "save_working_copy"
	ToolPublishWorkingCopy = "publish_working_copy"
	ToolDiscardWorkingCopy = "discard_working_copy"
)

// WorkingCopyChange edits a published entry's proposed changes. Data
// replaces top-level fields. Date and PublishAt accept "none" to clear.
type WorkingCopyChange struct {
	ID        string         `json:"id"`
	Version   string         `json:"version"`
	Data      map[string]any `json:"data"`
	Slug      string         `json:"slug"`
	Date      string         `json:"date"`
	PublishAt string         `json:"publish_at"`
}

// WorkingCopyService adds versioned editing of a published entry to a server.
type WorkingCopyService interface {
	WorkingCopyJSON(context.Context, string) (map[string]any, error)
	SaveWorkingCopyJSON(context.Context, WorkingCopyChange) (map[string]any, error)
	PublishWorkingCopy(context.Context, string, string) (*content.Entry, error)
	DiscardWorkingCopy(context.Context, string, string) error
}

func (t *tools) registerWorkingCopies(add func(*sdk.Tool, handler), readOnly bool) {
	svc, ok := t.svc.(WorkingCopyService)
	if !ok {
		return
	}
	no, yes := false, true
	id := func() map[string]any { return prop("string", "Published entry ID from get_entry.") }
	version := func() map[string]any {
		return prop("string", "Latest version from get_working_copy or save_working_copy.")
	}
	add(&sdk.Tool{
		Name:        ToolGetWorkingCopy,
		Title:       "Read proposed entry changes",
		Description: "Read a working copy, its version, stale flag and publish_at time. If exists=false, entry and version describe the live starting point. Use get_entry to see what is live.",
		InputSchema: objectSchema(map[string]any{"id": id()}, "id"),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct {
			ID string `json:"id"`
		}
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("id", args.ID, "a published entry ID"); err != nil {
			return nil, err
		}
		out, err := svc.WorkingCopyJSON(ctx, args.ID)
		if err != nil {
			return nil, err
		}
		return success("Working copy state for "+args.ID+".", out), nil
	})
	if readOnly {
		return
	}
	add(&sdk.Tool{
		Name:        ToolSaveWorkingCopy,
		Title:       "Save or schedule proposed entry changes",
		Description: "Draft changes to a published entry without replacing the live entry. Existing schedules require an explicit publish_at. Only schedule when asked. On working_copy_conflict, read the copy and live entry again.",
		InputSchema: objectSchema(map[string]any{
			"id": id(), "version": version(),
			"data":       prop("object", "Replace the given fields. Null removes a field. Send complete groups, grids and replicators."),
			"slug":       prop("string", "New entry slug."),
			"date":       prop("string", "Entry date, RFC 3339 or YYYY-MM-DD. Use none to remove."),
			"publish_at": prop("string", "Future RFC 3339 time with offset, or none to cancel the schedule."),
		}, "id", "version"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args WorkingCopyChange
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("id", args.ID, "a published entry ID"); err != nil {
			return nil, err
		}
		if err := requireArg("version", args.Version, "the version from get_working_copy"); err != nil {
			return nil, err
		}
		out, err := svc.SaveWorkingCopyJSON(ctx, args)
		if err != nil {
			return nil, workingCopyFailure(err, args.ID, args.Version)
		}
		return success("Saved proposed changes. Use the returned version for the next operation.", out), nil
	})
	add(&sdk.Tool{
		Name:        ToolPublishWorkingCopy,
		Title:       "Publish a working copy now",
		Description: "Replace the live entry now and remove its working copy and schedule. Publish only when asked.",
		InputSchema: objectSchema(map[string]any{"id": id(), "version": version(), "message": prop("string", "Reason for publishing, recorded in revision history.")}, "id", "version"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct{ ID, Version, Message string }
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("id", args.ID, "a published entry ID"); err != nil {
			return nil, err
		}
		if err := requireArg("version", args.Version, "the version from get_working_copy"); err != nil {
			return nil, err
		}
		if _, err := svc.PublishWorkingCopy(t.withMessage(ctx, args.Message), args.ID, args.Version); err != nil {
			return nil, workingCopyFailure(err, args.ID, args.Version)
		}
		return success("Published the working copy.", map[string]any{"published": args.ID}), nil
	})
	add(&sdk.Tool{
		Name:        ToolDiscardWorkingCopy,
		Title:       "Discard a working copy",
		Description: "Delete the working copy and its schedule without changing the live entry. Discard only when asked.",
		InputSchema: objectSchema(map[string]any{"id": id(), "version": version()}, "id", "version"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, func(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
		var args struct{ ID, Version string }
		if err := decode(raw, &args); err != nil {
			return nil, err
		}
		if err := requireArg("id", args.ID, "a published entry ID"); err != nil {
			return nil, err
		}
		if err := requireArg("version", args.Version, "the version from get_working_copy"); err != nil {
			return nil, err
		}
		if err := svc.DiscardWorkingCopy(ctx, args.ID, args.Version); err != nil {
			return nil, workingCopyFailure(err, args.ID, args.Version)
		}
		return success("Discarded the working copy.", map[string]any{"discarded": args.ID}), nil
	})
}

// workingCopyFailure adds the entry and the version that were sent to a
// working_copy_conflict, so the agent knows what to read again. Other errors
// are returned as they are.
func workingCopyFailure(err error, id, version string) error {
	if !errors.Is(err, storage.ErrWorkingCopyConflict) {
		return err
	}

	return &toolError{
		Code:    "working_copy_conflict",
		Message: "Read get_working_copy and get_entry again and reconcile the changes before retrying.",
		Details: map[string]any{"id": id, "version": version},
	}
}
