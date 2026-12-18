package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// The revisions tools' names.
const (
	ToolListRevisions   = "list_revisions"
	ToolGetRevision     = "get_revision"
	ToolRestoreRevision = "restore_revision"
	// ToolListDeletedEntries is served when the service implements
	// DeletedEntryReader.
	ToolListDeletedEntries = "list_deleted_entries"
)

// CodeRevisionNotFound: no revision has the ID; it may have been pruned.
const CodeRevisionNotFound = "revision_not_found"

// RevisionService is the part of the service layer the revisions tools
// use. When the Service given to [NewServer] implements it too, as
// (*skriveri.CMS).MCPService does, the server has the tools
// list_revisions, get_revision, and restore_revision, and the tools that
// change content take a message for the history. A revision is a snapshot
// of an entry or a global set, recorded when it changes, in collections and
// global sets that have revisions on.
type RevisionService interface {
	// WithRevisionMessage returns a copy of ctx whose changes are recorded
	// with message, saying what changed and why.
	WithRevisionMessage(ctx context.Context, message string) context.Context
	// RevisionsJSON lists a page of the revisions of an entry (collection
	// and entry set) or a global set (global set), newest first:
	// {revisions: [{id, subject, action, created_at, actor, message, title,
	// slug, status}], total}. The entry need not exist any more.
	RevisionsJSON(ctx context.Context, collection, entry, global string, limit, offset int) (map[string]any, error)
	// RevisionJSON returns a revision with its snapshot, and how it
	// differs from another version: against is "current", "previous", or
	// another revision's ID. {revision: {..., snapshot}, diff: {against,
	// older, newer, changes}}.
	RevisionJSON(ctx context.Context, id, against string) (map[string]any, error)
	// RestoreRevisionJSON makes a revision the current version again,
	// validated as a save is: {restored, recorded, dropped, recreated,
	// entry | global}. A deleted entry whose slug another entry has now is
	// an error matching storage.ErrSlugTaken.
	RestoreRevisionJSON(ctx context.Context, id string) (map[string]any, error)
}

// DeletedEntryReader is the optional part of the service layer behind
// list_deleted_entries. It is a separate interface so that RevisionService,
// which others implement, gains no method. When the Service given to
// [NewServer] implements it as well as RevisionService, as
// (*skriveri.CMS).MCPService does, the server has the tool, in read-only
// mode too.
type DeletedEntryReader interface {
	// DeletedEntriesJSON lists the entries of a collection that were deleted
	// while its revisions were on and have not been restored since, newest
	// deletion first: {collection, entries: [Revision]}. Each is the
	// revision of the deletion (the shape of list_revisions' revisions, with
	// date), whose id restore_revision takes to bring the entry back. An
	// unknown collection is an error matching storage.ErrNotFound.
	DeletedEntriesJSON(ctx context.Context, collection string) (map[string]any, error)
}

// messageProp is the message argument of the tools that change content.
func messageProp(what string) map[string]any {
	return prop("string", "Say in a sentence what you changed and why, such as \"Fixed the launch date in the summary, as asked\". It is kept in the "+what+"'s history, next to the change, when its revisions are on; people read it to understand what an agent did.")
}

// withMessage returns ctx carrying message for the history, when the
// service records one.
func (t *tools) withMessage(ctx context.Context, message string) context.Context {
	if rs, ok := t.svc.(RevisionService); ok && strings.TrimSpace(message) != "" {
		return rs.WithRevisionMessage(ctx, message)
	}

	return ctx
}

// registerRevisions adds the revisions tools when the service has them,
// leaving out restore_revision when readOnly is set.
func (t *tools) registerRevisions(add func(*sdk.Tool, handler), readOnly bool) {
	if _, ok := t.svc.(RevisionService); !ok {
		return
	}
	no := false
	readOnlyHints := &sdk.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &no}
	add(&sdk.Tool{
		Name:        ToolListRevisions,
		Title:       "List revisions",
		Description: "List the history of an entry (pass collection and entry, its ID or slug; a deleted entry's ID works too) or of a global set (pass global), newest first: each revision's id, action (created, updated, published, unpublished, restored, or deleted), created_at, actor, and message. Collections and global sets record revisions only when they have revisions: true. Read one with get_revision.",
		InputSchema: objectSchema(map[string]any{
			"collection": prop("string", "The entry's collection, such as \"blog\"."),
			"entry":      prop("string", "The entry's ID or slug."),
			"global":     prop("string", "A global set's handle, such as \"site\", instead of collection and entry."),
			"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "default": 20, "description": "The most revisions to return: 1 to 100, 20 unless set."},
			"offset":     map[string]any{"type": "integer", "minimum": 0, "default": 0, "description": "How many of the newest to skip, for paging."},
		}),
		Annotations: readOnlyHints,
	}, t.listRevisions)
	add(&sdk.Tool{
		Name:        ToolGetRevision,
		Title:       "Get a revision",
		Description: "Read a revision: its snapshot (an entry's slug, status, date, and data, or a global set's data) and how it differs from the current version, field by field (changes: [{field, change, old, new}], with lines for long text, and items: {added, removed} for lists such as terms). Rows and blocks are compared by content, not position: a list that loses its first row shows as one removed row, and a block that only changed place is a change of kind \"moved\", each list item's change carrying old_position and new_position (null where that version of the list does not have the item). against \"previous\" shows what the revision's own change did instead. Use it to check what restore_revision would bring back.",
		InputSchema: objectSchema(map[string]any{
			"id":      prop("string", "The revision's ID, from list_revisions."),
			"against": prop("string", "What to compare with: \"current\" (the default), \"previous\", or another revision's ID of the same entry or global set."),
		}, "id"),
		Annotations: readOnlyHints,
	}, t.getRevision)
	if _, ok := t.svc.(DeletedEntryReader); ok {
		add(&sdk.Tool{
			Name:        ToolListDeletedEntries,
			Title:       "List deleted entries",
			Description: "List the entries of a collection that were deleted while its revisions were on and have not been restored since, newest first. Each item is the revision of the deletion (id, action \"deleted\", created_at, actor, message, title, slug, status): pass its id to get_revision to read the entry as it was, or to restore_revision to bring it back with its ID. Collections record revisions only when they have revisions: true, so a collection without them lists nothing.",
			InputSchema: objectSchema(map[string]any{
				"collection": prop("string", "The collection's handle, such as \"blog\"; list_collections lists them."),
			}, "collection"),
			Annotations: readOnlyHints,
		}, t.listDeletedEntries)
	}
	if readOnly {
		return
	}
	yes := true
	add(&sdk.Tool{
		Name:        ToolRestoreRevision,
		Title:       "Restore a revision",
		Description: "Make a revision the current version of its entry or global set again. It is saved as an edit is: validated with the current blueprint (validation_failed when it no longer fits), and needing the permissions that edit needs, including publish for a published entry. Values of fields the blueprint no longer has are dropped and listed in dropped. Restoring a deleted entry's revision creates the entry again with its ID; it fails with slug_taken when another entry has its slug now. The restore is itself recorded, so it can be undone. Restore only when you are asked to, and say why in message.",
		InputSchema: objectSchema(map[string]any{
			"id":         prop("string", "The revision's ID, from list_revisions."),
			"if_version": ifVersionProp("get_entry or get_global, of the entry or global set as it is now (leave it out to restore a deleted entry)"),
			"message":    prop("string", "Why you are restoring this version, for the history. Without it, the history names the revision restored."),
		}, "id"),
		Annotations: &sdk.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no},
	}, t.restoreRevision)
}

func (t *tools) listRevisions(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Collection string `json:"collection"`
		Entry      string `json:"entry"`
		Global     string `json:"global"`
		Limit      *int   `json:"limit"`
		Offset     int    `json:"offset"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	switch {
	case args.Global != "" && (args.Collection != "" || args.Entry != ""):
		return nil, invalidArgs("global", "Pass either global, or collection and entry, not both.")
	case args.Global == "" && args.Collection == "":
		return nil, invalidArgs("collection", "Pass collection and entry, such as {\"collection\": \"blog\", \"entry\": \"hello-world\"}, or global, such as {\"global\": \"site\"}.")
	case args.Global == "" && args.Entry == "":
		return nil, invalidArgs("entry", "Pass entry, the entry's ID or slug, with collection.")
	}
	limit := 20
	if args.Limit != nil {
		limit = *args.Limit
	}
	if limit < 1 || limit > 100 {
		return nil, invalidArgs("limit", "The limit %d is out of range: use 1 to 100, and offset to page through more.", limit)
	}
	if args.Offset < 0 {
		return nil, invalidArgs("offset", "The offset %d must not be negative.", args.Offset)
	}
	out, err := t.svc.(RevisionService).RevisionsJSON(ctx, args.Collection, args.Entry, args.Global, limit, args.Offset)
	if err != nil {
		return nil, revisionFailure(err)
	}
	list, _ := out["revisions"].([]map[string]any)
	total, _ := out["total"].(int)
	subject := args.Global
	if subject == "" {
		subject = args.Collection + "/" + args.Entry
	}
	summary := fmt.Sprintf("Showing %d of %s of %s.", len(list), plural(total, "revision", "revisions"), subject)
	if total == 0 {
		summary = fmt.Sprintf("%s has no revisions: none were recorded, or its revisions are off (revisions: true in its collection's or global set's file turns them on).", subject)
	}
	out["limit"], out["offset"], out["has_more"] = limit, args.Offset, args.Offset+len(list) < total

	return success(summary, out), nil
}

func (t *tools) listDeletedEntries(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		Collection string `json:"collection"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("collection", args.Collection, `"blog"`); err != nil {
		return nil, err
	}
	out, err := t.svc.(DeletedEntryReader).DeletedEntriesJSON(ctx, args.Collection)
	if err != nil {
		return nil, revisionFailure(err)
	}
	list, _ := out["entries"].([]map[string]any)
	summary := fmt.Sprintf("%s deleted from %s.", plural(len(list), "entry", "entries"), args.Collection)
	if len(list) == 0 {
		summary = fmt.Sprintf("No deleted entries in %s: none were deleted while its revisions were on, or they were restored.", args.Collection)
	}

	return success(summary, out), nil
}

func (t *tools) getRevision(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		ID      string `json:"id"`
		Against string `json:"against"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("id", args.ID, `"01JBX5Q1N7M3G6T2C8V4W9Y0Z1"`); err != nil {
		return nil, err
	}
	out, err := t.svc.(RevisionService).RevisionJSON(ctx, args.ID, args.Against)
	if err != nil {
		return nil, revisionFailure(err)
	}
	n := 0
	if diff, ok := out["diff"].(map[string]any); ok {
		if changes, ok := diff["changes"].([]map[string]any); ok {
			n = len(changes)
		}
	}
	against := args.Against
	if against == "" {
		against = "current"
	}

	return success(fmt.Sprintf("Revision %s: %s against %s.", args.ID, plural(n, "field differs", "fields differ"), against), out), nil
}

func (t *tools) restoreRevision(ctx context.Context, raw json.RawMessage) (*sdk.CallToolResult, error) {
	var args struct {
		ID        string  `json:"id"`
		IfVersion *string `json:"if_version"`
		Message   string  `json:"message"`
	}
	if err := decode(raw, &args); err != nil {
		return nil, err
	}
	if err := requireArg("id", args.ID, `"01JBX5Q1N7M3G6T2C8V4W9Y0Z1"`); err != nil {
		return nil, err
	}
	ctx, err := withIfVersion(ctx, args.IfVersion, "get_entry or get_global")
	if err != nil {
		return nil, err
	}
	out, err := t.svc.(RevisionService).RestoreRevisionJSON(t.withMessage(ctx, args.Message), args.ID)
	if err != nil {
		return nil, revisionFailure(err)
	}
	summary := fmt.Sprintf("Restored revision %s.", args.ID)
	switch {
	case out["recreated"] == true:
		summary = fmt.Sprintf("Restored revision %s: the deleted entry exists again.", args.ID)
	case out["recorded"] == nil:
		summary = fmt.Sprintf("Revision %s is the same as the current version, so nothing changed.", args.ID)
	}
	if dropped, ok := out["dropped"].([]string); ok && len(dropped) > 0 {
		summary += " Not restored, because the blueprint no longer defines these values (a number is the position of a row or set, counting from 0): " + strings.Join(dropped, ", ") + "."
	}

	return success(summary, out), nil
}

// revisionFailure turns the revision errors the shared failure mapping
// does not know into tool errors: an unknown revision, and a deleted entry
// whose slug is taken. Others are returned as they are.
func revisionFailure(err error) error {
	var notFound *storage.NotFoundError
	switch {
	case errors.As(err, &notFound) && notFound.Kind == content.KindRevision:
		return &toolError{
			Code:    CodeRevisionNotFound,
			Message: fmt.Sprintf("There is no revision %q; it may have been pruned. Find revisions with list_revisions.", notFound.Key),
			Details: map[string]any{"revision": notFound.Key},
		}
	case errors.Is(err, storage.ErrSlugTaken):
		var taken *storage.SlugTakenError
		if errors.As(err, &taken) {
			return err
		}
		var details map[string]any
		var detailed interface{ ErrorDetails() map[string]any }
		if errors.As(err, &detailed) {
			details = detailed.ErrorDetails()
		}
		return &toolError{
			Code:    CodeSlugTaken,
			Message: strings.TrimPrefix(err.Error(), "skriveri: ") + ".",
			Details: details,
		}
	case err != nil && strings.Contains(err.Error(), "compare revisions of the same"):
		return invalidArgs("against", "%s.", strings.TrimPrefix(err.Error(), "skriveri: "))
	}

	return err
}
