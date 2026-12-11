package content

import "fmt"

// The vocabulary of what a call to the service layer does: the actions on
// entries, terms, and global sets, which the service layer names when it
// asks an authorizer whether a call may go ahead, and the error a refusal
// is.

// EntryAction is an action on a collection's entries.
type EntryAction string

// The entry actions.
const (
	// ActionView allows reading a collection and its entries.
	ActionView EntryAction = "view"
	// ActionCreate allows creating draft entries.
	ActionCreate EntryAction = "create"
	// ActionEdit allows changing draft entries.
	ActionEdit EntryAction = "edit"
	// ActionDelete allows deleting entries.
	ActionDelete EntryAction = "delete"
	// ActionPublish allows publishing and unpublishing entries, and
	// changing entries that are published. Creating or changing an entry
	// needs create or edit as well.
	ActionPublish EntryAction = "publish"
	// ActionSubmit allows submitting a form: the public site's call, asked
	// of the visitor, who is usually no actor. It is not one of
	// [EntryActions].
	ActionSubmit EntryAction = "submit"
	// ActionConfigure allows changing a form's definition: its fields,
	// connections, and settings. It is not one of [EntryActions].
	ActionConfigure EntryAction = "configure"
)

// EntryActions lists the entry actions in the order they are listed to
// people.
var EntryActions = []EntryAction{ActionView, ActionCreate, ActionEdit, ActionDelete, ActionPublish}

// TermAction is an action on a taxonomy's terms.
type TermAction string

// The term actions.
const (
	// TermView allows reading a taxonomy and its terms.
	TermView TermAction = "view"
	// TermEdit allows creating and changing terms' data, and renaming
	// and merging terms, which changes the entries that use them.
	TermEdit TermAction = "edit"
	// TermDelete allows deleting terms' data, and removing terms from
	// the entries that use them.
	TermDelete TermAction = "delete"
)

// TermActions lists the term actions in the order they are listed to
// people.
var TermActions = []TermAction{TermView, TermEdit, TermDelete}

// CodeForbidden is the code of a [ForbiddenError], in the MCP tools' and
// the control panel's JSON errors.
const CodeForbidden = "forbidden"

// ForbiddenError reports a call the actor it was made for may not make:
// the permission it needs, and what it tried to do.
type ForbiddenError struct {
	// Permission is the narrowest permission that would allow the call,
	// such as "edit blog entries" or "upload assets".
	Permission string
	// Collection is the collection the call was about, or "".
	Collection string
	// Taxonomy is the taxonomy the call was about, or "".
	Taxonomy string
	// Form is the form the call was about, for a refusal to view,
	// submit to, or delete submissions of a form, or "".
	Form string
	// Site is the site the call was about, for a refusal to work in a site,
	// or "".
	Site string
	// Action is what the call tried to do, such as "edit", "publish",
	// "view", "upload", or "create collections".
	Action string
}

// Code returns [CodeForbidden].
func (e *ForbiddenError) Code() string { return CodeForbidden }

// Message says which permission is missing, without the "skriveri:"
// prefix: `you need the "edit blog entries" permission`.
func (e *ForbiddenError) Message() string {
	return fmt.Sprintf("you need the %q permission", e.Permission)
}

// Error implements error.
func (e *ForbiddenError) Error() string {
	return "skriveri: forbidden: " + e.Message()
}
