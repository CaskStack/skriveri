package skriveri

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/mcp"
)

// Path-level edits. An agent or a script that wants to change one caption in
// a page of two hundred blocks sends one operation naming the value's path
// (see content.JoinPath: "blocks.2.caption"), rather than reading and
// sending back the whole field. PatchEntry and PatchGlobal apply an ordered
// list of operations to the stored data in memory, then save the result
// once through the normal save path: the same abilities, validation,
// revision, and typed errors as SaveEntry and SaveGlobal. If any operation,
// precondition, or the validation fails, nothing is saved.

// The operations a [PatchOp] may name.
const (
	// PatchSet puts Value at Path: a leaf, a whole row or set, or a whole
	// field. The value at the path is replaced; a key it has none of is
	// added.
	PatchSet = "set"
	// PatchRemove removes the value at Path: a key (the field then has no
	// value) or a list item, which shifts the items after it up.
	PatchRemove = "remove"
	// PatchInsert puts Value into the list at Path, at position Index or,
	// without one, at the end, which shifts the items after it down. The
	// list is a grid or replicator field, or a field of several values, such
	// as terms. A row is an object of its fields; a set an object with its
	// "type".
	PatchInsert = "insert"
	// PatchMove moves the item at position From of the list at Path to
	// position To, as the list is after the move.
	PatchMove = "move"
	// PatchTestOp changes nothing: it fails the patch unless the value at
	// Path equals Value (nil: unless there is no value there). It guards
	// the operations after it.
	PatchTestOp = "test"
)

// MaxPatchOps is the most operations one patch may hold.
const MaxPatchOps = 500

// PatchOp is one operation of a [Patch]. In JSON its keys are op, path,
// value, index, from, to, and test; a key that is not one of them is an
// error, so a typo does not go unnoticed.
type PatchOp struct {
	// Op is PatchSet, PatchRemove, PatchInsert, PatchMove, or PatchTestOp.
	Op string `json:"op"`
	// Path is the value path (such as "blocks.2.caption") of the value to
	// set, remove, or test, or of the list to insert into or move within.
	// Its first segment is a data field's handle: an entry's attributes
	// (slug, status, date) are not data, and change with an ordinary update.
	Path string `json:"path"`
	// Value is what set and insert put in, and what test expects. It is
	// never nil for set and insert; remove one with PatchRemove.
	Value any `json:"value,omitempty"`
	// Index is where insert puts the item; nil adds it at the end.
	Index *int `json:"index,omitempty"`
	// From is the position move takes an item from.
	From *int `json:"from,omitempty"`
	// To is the position move puts the item at.
	To *int `json:"to,omitempty"`
	// Test is a precondition checked just before this operation: the patch
	// fails unless the value at its path equals its value.
	Test *PatchTest `json:"test,omitempty"`
}

// PatchTest is a precondition: the value at Path must equal Value, which is
// nil when there must be no value. It guards against editing the wrong
// block after positions shifted: {"path": "blocks.2.type", "value":
// "image"}. Without a Path, an operation's own path is tested.
type PatchTest struct {
	// Path is the value path to read; the operation's own when empty.
	Path string `json:"path,omitempty"`
	// Value is what the path must hold; nil when it must hold nothing.
	Value any `json:"value"`
}

// Patch is an ordered list of operations to apply to one entry or global
// set, and what must still be true for them to apply.
type Patch struct {
	// Operations are applied in order, each to the result of the one before.
	Operations []PatchOp
	// IfUpdatedAt, when set, is the updated_at (RFC 3339, as get_entry and
	// skriveri:entry --json show it) of the version the caller read: the
	// patch is refused with a *PatchError whose rule is "stale" when the
	// entry or set has changed since. It has the resolution of the
	// timestamp, a second; a test of the value an operation changes (see
	// [PatchTest]) is the sharper guard.
	IfUpdatedAt string
}

// Rules a [PatchError] reports in Rule.
const (
	// PatchRuleInvalid: the operation is malformed: an unknown op, a
	// missing path, value, or index, or a key it does not take.
	PatchRuleInvalid = "invalid_operation"
	// PatchRuleAttribute: the path names an entry attribute, not data.
	PatchRuleAttribute = "attribute"
	// PatchRulePathNotFound: nothing is at the path, or a step of it.
	PatchRulePathNotFound = "path_not_found"
	// PatchRuleUnknownField: the path names a field the blueprint does not
	// have there.
	PatchRuleUnknownField = "unknown_field"
	// PatchRuleNotAList: insert or move at a path that holds no list.
	PatchRuleNotAList = "not_a_list"
	// PatchRuleNotAContainer: the path goes through a value that has no
	// children, such as a string.
	PatchRuleNotAContainer = "not_a_container"
	// PatchRuleOutOfRange: a position is past the list's end.
	PatchRuleOutOfRange = "index_out_of_range"
	// PatchRuleUnknownSet: an inserted set has no type, or one the field
	// does not have.
	PatchRuleUnknownSet = "unknown_set"
	// PatchRuleNotAnObject: a row or set that is not an object.
	PatchRuleNotAnObject = "not_an_object"
	// PatchRuleTestFailed: a precondition does not hold.
	PatchRuleTestFailed = "test_failed"
	// PatchRuleStale: the entry or set changed since IfUpdatedAt.
	PatchRuleStale = "stale"
)

// Codes of a [PatchError].
const (
	// CodeInvalidPatch is the code of a patch whose operation or
	// precondition failed, in the console's JSON errors and the MCP tools'.
	CodeInvalidPatch = "invalid_patch"
	// CodeStalePatch is the code of a patch refused because the entry or set
	// changed since the caller read it.
	CodeStalePatch = "stale_update"
)

// PatchError is the error of a patch that could not be applied. It names the
// operation (by its position in the patch, from 0), its path, the rule that
// failed, and what would be valid, and nothing was saved. A patch that
// applies but whose result is invalid fails as a save does, with a
// *content.ValidationError.
type PatchError struct {
	// Operation is the failing operation's position, from 0; -1 for an
	// error of the patch as a whole.
	Operation int
	// Op is the failing operation's op, when it has one.
	Op string
	// Path is the value path the failure is about, as written.
	Path string
	// Rule is one of the PatchRule constants.
	Rule string
	// Reason says what is wrong and what a valid value looks like.
	Reason string
	// Params holds what a program needs: "length" of a list, "sets" and
	// "fields" that exist, "expected" and "actual" values of a failed test.
	Params map[string]any
	// Collection and Entry name the entry, or Global the set, once known.
	Collection, Entry, Global string
}

// Error returns the error's message, prefixed "skriveri: ".
func (e *PatchError) Error() string { return "skriveri: " + e.Message() }

// Code returns CodeStalePatch for a stale patch and CodeInvalidPatch for
// anything else.
func (e *PatchError) Code() string {
	if e.Rule == PatchRuleStale {
		return CodeStalePatch
	}

	return CodeInvalidPatch
}

// Message names the operation and says what to fix. Nothing was saved.
func (e *PatchError) Message() string {
	var b strings.Builder
	if e.Operation >= 0 {
		fmt.Fprintf(&b, "operation %d", e.Operation)
		switch {
		case e.Op != "" && e.Path != "":
			fmt.Fprintf(&b, " (%s %s)", e.Op, e.Path)
		case e.Op != "":
			fmt.Fprintf(&b, " (%s)", e.Op)
		}
		b.WriteString(": ")
	}
	b.WriteString(e.Reason)
	b.WriteString(" Nothing was saved.")

	return b.String()
}

// Details returns the keys of the error's structured form: operation, op,
// field (the path as written), path (its segments), rule, params, and the
// entry or set.
func (e *PatchError) Details() map[string]any {
	d := map[string]any{"rule": e.Rule}
	if e.Operation >= 0 {
		d["operation"] = e.Operation
	}
	if e.Op != "" {
		d["op"] = e.Op
	}
	if e.Path != "" {
		d["field"] = e.Path
		d["path"] = content.SplitPath(e.Path)
	}
	if len(e.Params) > 0 {
		d["params"] = e.Params
	}
	if e.Collection != "" {
		d["collection"] = e.Collection
	}
	if e.Entry != "" {
		d["entry"] = e.Entry
	}
	if e.Global != "" {
		d["global"] = e.Global
	}

	return d
}

// ParsePatchOps reads operations from JSON: each argument is one operation
// (an object) or a list of them, and the result holds them all, in order.
// Numbers keep their exact text, as a tool's arguments do. An operation
// with a key that is not one of PatchOp's, or of the wrong type, is a
// *PatchError naming its position.
func ParsePatchOps(raw ...[]byte) ([]PatchOp, error) {
	var items []json.RawMessage
	for i, r := range raw {
		r = bytes.TrimSpace(r)
		switch {
		case len(r) == 0:
			return nil, &PatchError{Operation: -1, Rule: PatchRuleInvalid, Reason: fmt.Sprintf("the operations given as argument %d are empty: give an operation such as {\"op\": \"set\", \"path\": \"blocks.2.caption\", \"value\": \"New caption\"}, or a list of them.", i+1)}
		case r[0] == '[':
			var list []json.RawMessage
			if err := json.Unmarshal(r, &list); err != nil {
				return nil, &PatchError{Operation: -1, Rule: PatchRuleInvalid, Reason: fmt.Sprintf("the operations are not valid JSON: %v.", err)}
			}
			items = append(items, list...)
		default:
			items = append(items, r)
		}
	}
	ops := make([]PatchOp, len(items))
	for i, item := range items {
		dec := json.NewDecoder(bytes.NewReader(item))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		if err := dec.Decode(&ops[i]); err != nil {
			return nil, &PatchError{Operation: i, Rule: PatchRuleInvalid, Reason: fmt.Sprintf("the operation is not valid: %v. An operation is an object with op (set, remove, insert, move, or test), path, and value, index, from, to, or test as the op needs.", err)}
		}
	}

	return ops, nil
}

// PatchEntry applies a patch to the entry with the given ID and saves the
// result once, as [CMS.SaveEntry] would save an update, returning the entry
// as stored. The operations see the entry's data as stored; paths are value
// paths, whose first segment is a data field (see [PatchOp]).
//
// An actor in ctx needs what an update needs: view and edit on the
// collection, and publish as well when the entry is published. The check
// comes before the operations. The patch records one revision, with the
// message [WithRevisionMessage] gives, when the collection's revisions are
// on.
//
// A path may cross a replicator set that is hidden from the site
// ("enabled": false) as any other: the set is still content. The set's own
// "enabled" is a value like its others, so setting it to false hides the
// set, and removing it shows it again.
//
// An operation that cannot be applied returns a *PatchError, a failed
// precondition too, and a result that fails validation returns the
// *content.ValidationError a save does, with the failing values' paths. In
// every case nothing was saved. The write checks the version read at the
// start of the patch. To guard changes since an earlier read by the caller,
// supply that version via [WithExpectedVersion].
func (c *CMS) PatchEntry(ctx context.Context, id string, patch Patch) (*content.Entry, error) {
	e, err := c.Entry(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := c.allowSave(ctx, e); err != nil {
		return nil, err
	}
	ctx, err = protectSnapshot(ctx, EntryVersion(e))
	if err != nil {
		return nil, err
	}
	if err := checkIfUpdatedAt(patch.IfUpdatedAt, e.UpdatedAt); err != nil {
		err.Collection, err.Entry = e.Collection, e.ID
		return nil, err
	}
	bp, err := c.Blueprint(ctx, e.Collection)
	if err != nil {
		return nil, err
	}
	data, perr := applyPatch(c.FieldTypes(), bp, e.Data, patch.Operations, true)
	if perr != nil {
		perr.Collection, perr.Entry = e.Collection, e.ID
		return nil, perr
	}
	next := e.Clone()
	next.Data = data

	return c.SaveEntry(ctx, next)
}

// checkIfUpdatedAt returns a stale *PatchError unless ifUpdatedAt is empty
// or names the time the version was last updated, to the second.
func checkIfUpdatedAt(ifUpdatedAt string, updated time.Time) *PatchError {
	if strings.TrimSpace(ifUpdatedAt) == "" {
		return nil
	}
	want, err := time.Parse(time.RFC3339, ifUpdatedAt)
	if err != nil {
		return &PatchError{Operation: -1, Rule: PatchRuleInvalid, Params: map[string]any{"if_updated_at": ifUpdatedAt},
			Reason: fmt.Sprintf("if_updated_at %q is not a time: use the updated_at you read, RFC 3339, such as \"2024-05-01T14:30:00Z\".", ifUpdatedAt)}
	}
	now := "never (it has no values yet)"
	if !updated.IsZero() {
		now = updated.UTC().Format(time.RFC3339)
	}
	if updated.IsZero() || want.UTC().Unix() != updated.UTC().Unix() {
		return &PatchError{Operation: -1, Rule: PatchRuleStale, Params: map[string]any{"if_updated_at": ifUpdatedAt, "updated_at": now},
			Reason: fmt.Sprintf("it changed since you read it: it was updated at %s, not %s. Read it again, check that your operations still mean what you intended, and send them with the new updated_at.", now, ifUpdatedAt)}
	}

	return nil
}

// applyPatch applies ops to a copy of data and returns the copy; data
// itself is not changed. entry is true for an entry's data, whose paths may
// not start with a built-in attribute's name.
func applyPatch(types *content.FieldTypes, bp *content.Blueprint, data map[string]any, ops []PatchOp, entry bool) (map[string]any, *PatchError) {
	if len(ops) == 0 {
		return nil, &PatchError{Operation: -1, Rule: PatchRuleInvalid, Reason: "there are no operations: give at least one, such as {\"op\": \"set\", \"path\": \"blocks.2.caption\", \"value\": \"New caption\"}."}
	}
	if len(ops) > MaxPatchOps {
		return nil, &PatchError{Operation: -1, Rule: PatchRuleInvalid, Params: map[string]any{"max": MaxPatchOps},
			Reason: fmt.Sprintf("a patch has at most %d operations, got %d: split it into several calls.", MaxPatchOps, len(ops))}
	}
	cloned, _ := canonical(data).(map[string]any)
	if cloned == nil {
		cloned = map[string]any{}
	}
	p := &patcher{types: types, bp: bp, data: cloned, entry: entry}
	for i, op := range ops {
		p.i, p.op = i, op
		if err := p.apply(); err != nil {
			return nil, err
		}
	}

	return p.data, nil
}

// patcher applies operations to its data, which it owns.
type patcher struct {
	types *content.FieldTypes
	bp    *content.Blueprint
	data  map[string]any
	entry bool
	i     int
	op    PatchOp
}

// fail returns an error about the current operation.
func (p *patcher) fail(path, rule string, params map[string]any, format string, args ...any) *PatchError {
	return &PatchError{Operation: p.i, Op: p.op.Op, Path: path, Rule: rule, Params: params, Reason: fmt.Sprintf(format, args...)}
}

// apply applies the current operation.
func (p *patcher) apply() *PatchError {
	op := p.op
	switch op.Op {
	case PatchSet, PatchRemove, PatchInsert, PatchMove, PatchTestOp:
	case "":
		return p.fail(op.Path, PatchRuleInvalid, map[string]any{"ops": patchOpNames}, "the operation has no op: use one of %s.", strings.Join(patchOpNames, ", "))
	default:
		return p.fail(op.Path, PatchRuleInvalid, map[string]any{"ops": patchOpNames}, "%q is not an operation: use one of %s.", op.Op, strings.Join(patchOpNames, ", "))
	}
	if strings.TrimSpace(op.Path) == "" {
		return p.fail("", PatchRuleInvalid, nil, "the operation has no path: name the value, such as \"blocks.2.caption\" (a field's handle, then a list item's position from 0 and a child field's handle, joined by dots).")
	}
	segs := content.SplitPath(op.Path)
	for _, s := range segs {
		if s == "" {
			return p.fail(op.Path, PatchRuleInvalid, nil, "the path %q has an empty segment: write field handles and positions joined by single dots, such as \"blocks.2.caption\".", op.Path)
		}
	}
	if p.entry && content.IsReserved(segs[0]) {
		return p.fail(op.Path, PatchRuleAttribute, nil, "%q is an entry attribute, not a data field: change slug, status, and date with update_entry (or the panel); a patch edits data fields.", segs[0])
	}
	if err := p.checkKeys(); err != nil {
		return err
	}
	if t := op.Test; t != nil {
		if err := p.test(cmpPath(t.Path, op.Path), t.Value); err != nil {
			return err
		}
	}
	switch op.Op {
	case PatchTestOp:
		if op.Index != nil || op.From != nil || op.To != nil {
			return p.fail(op.Path, PatchRuleInvalid, nil, "a test takes only path and value.")
		}
		return p.test(op.Path, op.Value)
	case PatchSet:
		return p.set(segs)
	case PatchRemove:
		return p.remove(segs)
	case PatchInsert:
		return p.insert(segs)
	default:
		return p.move(segs)
	}
}

// patchOpNames lists the operations, for messages.
var patchOpNames = []string{PatchSet, PatchRemove, PatchInsert, PatchMove, PatchTestOp}

func cmpPath(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// checkKeys refuses the keys an operation does not take, and a value it
// needs and lacks.
func (p *patcher) checkKeys() *PatchError {
	op := p.op
	extra := func(keys ...string) *PatchError {
		return p.fail(op.Path, PatchRuleInvalid, nil, "%s takes %s; remove the other keys.", op.Op, strings.Join(keys, ", "))
	}
	switch op.Op {
	case PatchSet:
		if op.Value == nil {
			return p.fail(op.Path, PatchRuleInvalid, nil, "set needs a value: give the new value, or use remove to take the value away.")
		}
		if op.Index != nil || op.From != nil || op.To != nil {
			return extra("op, path, value (and test)")
		}
	case PatchRemove:
		if op.Value != nil || op.Index != nil || op.From != nil || op.To != nil {
			return extra("op, path (and test)")
		}
	case PatchInsert:
		if op.Value == nil {
			return p.fail(op.Path, PatchRuleInvalid, nil, "insert needs a value: the row, or the set with its \"type\", such as {\"type\": \"text\", \"body\": \"...\"}.")
		}
		if op.From != nil || op.To != nil {
			return extra("op, path, value, index (and test)")
		}
	case PatchMove:
		if op.From == nil || op.To == nil {
			return p.fail(op.Path, PatchRuleInvalid, nil, "move needs from and to: the item's position now and where it goes, from 0, such as {\"op\": \"move\", \"path\": \"blocks\", \"from\": 3, \"to\": 0}.")
		}
		if op.Value != nil || op.Index != nil {
			return extra("op, path, from, to (and test)")
		}
	}

	return nil
}

// lookup returns the value at segs in root, and whether there is one.
func lookup(root map[string]any, segs []string) (any, bool) {
	var cur any = root
	for _, s := range segs {
		switch v := cur.(type) {
		case map[string]any:
			next, ok := v[s]
			if !ok || next == nil {
				return nil, false
			}
			cur = next
		case []any:
			i, ok := content.PathIndex(s)
			if !ok || i >= len(v) {
				return nil, false
			}
			cur = v[i]
			if cur == nil {
				return nil, false
			}
		default:
			return nil, false
		}
	}

	return cur, true
}

// test fails unless the value at path equals want (nil: there is none).
func (p *patcher) test(path string, want any) *PatchError {
	segs := content.SplitPath(path)
	if len(segs) == 0 {
		return p.fail(path, PatchRuleInvalid, nil, "the test has no path: name the value to check, such as \"blocks.2.type\".")
	}
	// A test reads values as the caller does: as get_entry shows them, so a
	// date is the text "2024-05-01", not a time.
	got, ok := lookup(canonical(dataJSON(p.data, p.bp)).(map[string]any), segs)
	if want == nil && !ok || ok && want != nil && sameValue(got, canonical(want)) {
		return nil
	}
	params := map[string]any{"expected": want}
	var actual any
	if ok {
		actual = got
	}
	params["actual"] = actual
	// A failed test is reported as a test, whichever operation carried it.
	perr := p.fail(path, PatchRuleTestFailed, params,
		"the value at %q is %s, not %s: the content changed since you read it, or the position moved. Read the entry again (get_entry) and work out the operations afresh.", path, describeValue(actual), describeValue(want))
	perr.Op = PatchTestOp

	return perr
}

// describeValue writes a value for a message: JSON, shortened.
func describeValue(v any) string {
	if v == nil {
		return "empty (no value)"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	s := string(b)
	if len(s) > 80 {
		s = s[:77] + "..."
	}

	return s
}

// sameValue reports whether two canonical values are equal, a number
// being the same however it was written (3, 3.0).
func sameValue(a, b any) bool {
	return reflect.DeepEqual(numbers(a), numbers(b))
}

// numbers returns v with every number as a float64.
func numbers(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = numbers(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = numbers(e)
		}
		return out
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}
		return string(x)
	case int:
		return float64(x)
	case int8:
		return float64(x)
	case int16:
		return float64(x)
	case int32:
		return float64(x)
	case int64:
		return float64(x)
	case uint:
		return float64(x)
	case uint8:
		return float64(x)
	case uint16:
		return float64(x)
	case uint32:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	}

	return v
}

// canonical returns a deep copy of v in the plain shapes the patcher edits:
// map[string]any, []any, and scalars.
func canonical(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = canonical(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = canonical(e)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = canonical(e)
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[fmt.Sprint(k)] = canonical(e)
		}
		return out
	}

	return v
}

// pathTo returns the path of the first n segments.
func pathTo(segs []string, n int) string { return content.JoinPath(segs[:n]...) }

// descend returns the container at segs, with a function that replaces it in
// its parent. With create, a group that has no value yet is made on the
// way.
func (p *patcher) descend(segs []string, create bool) (cur any, put func(any), err *PatchError) {
	cur = p.data
	for n, s := range segs {
		here := pathTo(segs, n+1)
		switch v := cur.(type) {
		case map[string]any:
			if keys, what, ok := p.childKeys(pathTo(segs, n)); ok && !slices.Contains(keys, s) {
				return nil, nil, p.unknownField(here, s, keys, what)
			}
			next, ok := v[s]
			if !ok || next == nil {
				if create && p.isGroup(here) {
					next = map[string]any{}
					v[s] = next
				} else {
					return nil, nil, p.fail(p.op.Path, PatchRulePathNotFound, nil, "there is no value at %q: %s", here, p.hintMissing(pathTo(segs, n), s))
				}
			}
			key := s
			cur, put = next, func(x any) { v[key] = x }
		case []any:
			i, ok := content.PathIndex(s)
			if !ok {
				return nil, nil, p.fail(p.op.Path, PatchRuleInvalid, map[string]any{"length": len(v)}, "%q is a list of %d items, so %q must be a position from 0 to %d, not %q.", pathTo(segs, n), len(v), here, len(v)-1, s)
			}
			if i >= len(v) {
				return nil, nil, p.outOfRange(pathTo(segs, n), i, len(v), false)
			}
			cur, put = v[i], func(x any) { v[i] = x }
		default:
			return nil, nil, p.fail(p.op.Path, PatchRuleNotAContainer, nil, "%q holds %s, which has nothing at %q: the path must follow the blueprint's fields.", pathTo(segs, n), kind(cur), s)
		}
	}

	return cur, put, nil
}

// kind names a value's kind for a message.
func kind(v any) string {
	switch v.(type) {
	case nil:
		return "no value"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case map[string]any:
		return "an object"
	case []any:
		return "a list"
	case json.Number, int, int64, float64:
		return "a number"
	}

	return fmt.Sprintf("a %T", v)
}

// unknownField reports a key the blueprint does not define.
func (p *patcher) unknownField(path, key string, keys []string, what string) *PatchError {
	return p.fail(p.op.Path, PatchRuleUnknownField, map[string]any{"fields": keys},
		"%q is not a field of %s: use one of %s.", key, what, quoteList(keys))
}

func quoteList(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = strconv.Quote(s)
	}

	return strings.Join(q, ", ")
}

// hintMissing says what to do about a key that has no value yet.
func (p *patcher) hintMissing(parentPath, key string) string {
	here := content.JoinPath(parentPath, key)
	if f, ok := p.fieldAtValue(here); ok && p.isList(f) {
		return fmt.Sprintf("%q has no items yet: use insert at %q to add the first.", here, here)
	}
	if parentPath == "" {
		return fmt.Sprintf("the entry has no value for %q: use set at %q with the whole value.", key, key)
	}

	return fmt.Sprintf("%q has no value for %q: use set at %q with the whole value.", parentPath, key, here)
}

// outOfRange reports a position past a list's end. Insert may use the
// position just after the last item.
func (p *patcher) outOfRange(list string, index, length int, insert bool) *PatchError {
	params := map[string]any{"length": length, "index": index}
	switch {
	case insert && length == 0:
		return p.fail(p.op.Path, PatchRuleOutOfRange, params, "index %d is out of range for %q, which is empty: use 0, or leave index out to add at the end.", index, list)
	case insert:
		return p.fail(p.op.Path, PatchRuleOutOfRange, params, "index %d is out of range for %q, a list of %d items: use 0 to %d (%d adds at the end), or leave index out.", index, list, length, length, length)
	case length == 0:
		return p.fail(p.op.Path, PatchRuleOutOfRange, params, "position %d is out of range: %q is an empty list; use insert to add its first item.", index, list)
	}

	return p.fail(p.op.Path, PatchRuleOutOfRange, params, "position %d is out of range for %q, a list of %d items: use 0 to %d (insert adds new items).", index, list, length, length-1)
}

// childKeys returns the keys an object at the value path may have, and
// what it is, when the blueprint says: the top-level fields for "", a
// group's fields, a grid row's, or a set's (with its type and enabled).
func (p *patcher) childKeys(path string) (keys []string, what string, ok bool) {
	handles := func(fields []content.Field) []string {
		out := make([]string, len(fields))
		for i, f := range fields {
			out[i] = f.Handle
		}
		return out
	}
	if path == "" {
		if len(p.bp.Fields) == 0 {
			return nil, "", false
		}
		return handles(p.bp.Fields), "the entry", true
	}
	def, found := content.DefinitionPath(p.types, p.bp.Fields, p.data, path)
	if !found {
		return nil, "", false
	}
	if _, isItem := content.PathIndex(content.PathBase(path)); isItem {
		if set, found := p.bp.SetAt(def); found {
			return append(handles(set.Fields), content.SetTypeKey, content.SetEnabledKey), fmt.Sprintf("set %q", set.Handle), true
		}
		if f, found := p.bp.FieldAt(def); found && len(f.Fields) > 0 {
			return handles(f.Fields), fmt.Sprintf("a row of %q", f.Handle), true
		}
		return nil, "", false
	}
	if f, found := p.bp.FieldAt(def); found && len(f.Fields) > 0 && len(f.Sets) == 0 && !p.isList(f) {
		return handles(f.Fields), fmt.Sprintf("the group %q", f.Handle), true
	}

	return nil, "", false
}

// fieldAtValue returns the field definition of the value at a value path
// that names a field (not a row or set).
func (p *patcher) fieldAtValue(path string) (content.Field, bool) {
	def, ok := content.DefinitionPath(p.types, p.bp.Fields, p.data, path)
	if !ok {
		return content.Field{}, false
	}

	return p.bp.FieldAt(def)
}

// isList reports whether a field holds a list: a grid, a replicator, or a
// field of several values such as terms or assets.
func (p *patcher) isList(f content.Field) bool {
	if p.types != nil {
		if ct, ok := p.types.Compound(f.Type); ok {
			return ct.Shape() != content.ShapeGroup
		}
	}
	if len(f.Sets) > 0 {
		return true
	}
	if len(f.Fields) > 0 {
		return false
	}

	return true
}

// isGroup reports whether the value path names a group field, which a set
// may make when it has no value yet.
func (p *patcher) isGroup(path string) bool {
	if _, isItem := content.PathIndex(content.PathBase(path)); isItem {
		return false
	}
	f, ok := p.fieldAtValue(path)
	if !ok || len(f.Fields) == 0 || len(f.Sets) > 0 {
		return false
	}

	return !p.isList(f)
}

// set puts the value at the path.
func (p *patcher) set(segs []string) *PatchError {
	parent, _, err := p.descend(segs[:len(segs)-1], true)
	if err != nil {
		return err
	}
	last := segs[len(segs)-1]
	value := canonical(p.op.Value)
	switch v := parent.(type) {
	case map[string]any:
		if keys, what, ok := p.childKeys(pathTo(segs, len(segs)-1)); ok && !slices.Contains(keys, last) {
			return p.unknownField(p.op.Path, last, keys, what)
		}
		v[last] = value
	case []any:
		i, ok := content.PathIndex(last)
		if !ok {
			return p.fail(p.op.Path, PatchRuleInvalid, map[string]any{"length": len(v)}, "%q is a list of %d items, so the last segment must be a position from 0 to %d, not %q.", pathTo(segs, len(segs)-1), len(v), len(v)-1, last)
		}
		if i >= len(v) {
			return p.outOfRange(pathTo(segs, len(segs)-1), i, len(v), false)
		}
		v[i] = value
	default:
		return p.fail(p.op.Path, PatchRuleNotAContainer, nil, "%q holds %s, which has nothing at %q.", pathTo(segs, len(segs)-1), kind(parent), last)
	}

	return nil
}

// remove takes away the value at the path.
func (p *patcher) remove(segs []string) *PatchError {
	parentSegs := segs[:len(segs)-1]
	parent, put, err := p.descend(parentSegs, false)
	if err != nil {
		return err
	}
	last := segs[len(segs)-1]
	switch v := parent.(type) {
	case map[string]any:
		if keys, what, ok := p.childKeys(pathTo(segs, len(segs)-1)); ok && !slices.Contains(keys, last) {
			return p.unknownField(p.op.Path, last, keys, what)
		}
		if v[last] == nil {
			return p.fail(p.op.Path, PatchRulePathNotFound, nil, "there is no value at %q to remove.", p.op.Path)
		}
		delete(v, last)
	case []any:
		i, ok := content.PathIndex(last)
		if !ok {
			return p.fail(p.op.Path, PatchRuleInvalid, map[string]any{"length": len(v)}, "%q is a list of %d items, so the last segment must be a position from 0 to %d, not %q.", pathTo(segs, len(segs)-1), len(v), len(v)-1, last)
		}
		if i >= len(v) {
			return p.outOfRange(pathTo(segs, len(segs)-1), i, len(v), false)
		}
		put(slices.Delete(v, i, i+1))
	default:
		return p.fail(p.op.Path, PatchRuleNotAContainer, nil, "%q holds %s, which has nothing at %q.", pathTo(segs, len(segs)-1), kind(parent), last)
	}

	return nil
}

// list returns the list at segs for insert and move, with the function that
// puts a changed list back. A field with no values yet, that the blueprint
// says holds a list, is an empty list when create is set.
func (p *patcher) list(segs []string, create bool) ([]any, func([]any), *PatchError) {
	last := segs[len(segs)-1]
	if _, isItem := content.PathIndex(last); isItem && len(segs) > 1 {
		return nil, nil, p.fail(p.op.Path, PatchRuleNotAList, nil, "%q is a list item, not a list: name the list, %q, and give the position as index (insert) or from and to (move).", p.op.Path, pathTo(segs, len(segs)-1))
	}
	parent, _, err := p.descend(segs[:len(segs)-1], create)
	if err != nil {
		return nil, nil, err
	}
	obj, ok := parent.(map[string]any)
	if !ok {
		return nil, nil, p.fail(p.op.Path, PatchRuleNotAList, nil, "%q is not a list: the path must end at a list field such as a grid or replicator.", p.op.Path)
	}
	if keys, what, ok := p.childKeys(pathTo(segs, len(segs)-1)); ok && !slices.Contains(keys, last) {
		return nil, nil, p.unknownField(p.op.Path, last, keys, what)
	}
	put := func(l []any) { obj[last] = l }
	switch v := obj[last].(type) {
	case []any:
		return v, put, nil
	case nil:
		if f, ok := p.fieldAtValue(p.op.Path); ok && p.isList(f) && create {
			return []any{}, put, nil
		}
		return nil, nil, p.fail(p.op.Path, PatchRulePathNotFound, map[string]any{"length": 0}, "%q has no items: there is nothing to move there; use insert to add the first.", p.op.Path)
	default:
		return nil, nil, p.fail(p.op.Path, PatchRuleNotAList, nil, "%q holds %s, not a list: use set to change it, or give the path of a grid, replicator, or other list field.", p.op.Path, kind(v))
	}
}

// insert puts a value into a list.
func (p *patcher) insert(segs []string) *PatchError {
	list, put, err := p.list(segs, true)
	if err != nil {
		return err
	}
	at := len(list)
	if p.op.Index != nil {
		at = *p.op.Index
	}
	if at < 0 || at > len(list) {
		return p.outOfRange(p.op.Path, at, len(list), true)
	}
	item := canonical(p.op.Value)
	if err := p.checkItem(item); err != nil {
		return err
	}
	put(slices.Insert(list, at, item))

	return nil
}

// checkItem checks a row or set about to go into the list at the current
// operation's path, when the blueprint says what it must be.
func (p *patcher) checkItem(item any) *PatchError {
	f, ok := p.fieldAtValue(p.op.Path)
	if !ok {
		return nil
	}
	obj, isObj := item.(map[string]any)
	switch {
	case len(f.Sets) > 0:
		sets := make([]string, len(f.Sets))
		for i, s := range f.Sets {
			sets[i] = s.Handle
		}
		if !isObj {
			return p.fail(p.op.Path, PatchRuleNotAnObject, map[string]any{"sets": sets}, "a block of %q is an object with a \"type\" naming one of its sets (%s) and that set's fields, not %s.", f.Handle, quoteList(sets), kind(item))
		}
		t, _ := obj[content.SetTypeKey].(string)
		if !slices.Contains(sets, t) {
			got := "has none"
			if t != "" {
				got = fmt.Sprintf("is %q", t)
			}
			return p.fail(p.op.Path, PatchRuleUnknownSet, map[string]any{"sets": sets}, "the inserted block's \"type\" %s: use one of %s.", got, quoteList(sets))
		}
	case len(f.Fields) > 0 && p.isList(f):
		if !isObj {
			keys := make([]string, len(f.Fields))
			for i, c := range f.Fields {
				keys[i] = c.Handle
			}
			return p.fail(p.op.Path, PatchRuleNotAnObject, map[string]any{"fields": keys}, "a row of %q is an object with the fields %s, not %s.", f.Handle, quoteList(keys), kind(item))
		}
	}

	return nil
}

// move moves a list item.
func (p *patcher) move(segs []string) *PatchError {
	list, put, err := p.list(segs, false)
	if err != nil {
		return err
	}
	from, to := *p.op.From, *p.op.To
	for _, pos := range []struct {
		name string
		n    int
	}{{"from", from}, {"to", to}} {
		if pos.n < 0 || pos.n >= len(list) {
			e := p.outOfRange(p.op.Path, pos.n, len(list), false)
			e.Reason = strings.Replace(e.Reason, "position", pos.name, 1)
			e.Params["position"] = pos.name
			return e
		}
	}
	item := list[from]
	list = slices.Delete(list, from, from+1)
	put(slices.Insert(list, to, item))

	return nil
}

// --- the MCP surface ---

var _ mcp.PatchService = mcpService{}

// PatchEntryJSON applies the operations (JSON, as [ParsePatchOps] reads
// them) to an entry as [CMS.PatchEntry] does, and returns the entry as
// get_entry shows it.
func (s mcpService) PatchEntryJSON(ctx context.Context, id, ifUpdatedAt string, ops json.RawMessage) (map[string]any, error) {
	parsed, err := ParsePatchOps(ops)
	if err != nil {
		return nil, err
	}
	e, err := s.PatchEntry(ctx, id, Patch{Operations: parsed, IfUpdatedAt: ifUpdatedAt})
	if err != nil {
		return nil, err
	}
	bp, err := s.Blueprint(ctx, e.Collection)
	if err != nil {
		return nil, err
	}

	return s.fullEntryJSON(ctx, e, bp), nil
}
