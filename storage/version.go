package storage

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/caskstack/skriveri/content"
)

// ErrVersionConflict means that a protected write no longer matches the
// stored entry, term or global values. Read the current values before reapplying.
var ErrVersionConflict = errors.New("skriveri: content changed, reload and compare your edits before saving")

// VersionConflictError reports the expected and stored fingerprints.
// Actual is empty when the entry disappeared or the version is unavailable.
type VersionConflictError struct {
	Expected string
	Actual   string
}

func (e *VersionConflictError) Error() string { return ErrVersionConflict.Error() }

// Unwrap permits matching [ErrVersionConflict] using errors.Is.
func (e *VersionConflictError) Unwrap() error { return ErrVersionConflict }

// Code is the stable error code for scripts and agents.
func (e *VersionConflictError) Code() string { return "version_conflict" }

type expectedVersionKey struct{}

// WithExpectedVersion limits an entry or term Save or Delete, or a global Save, to
// the exact snapshot read earlier. Use the returned context for that write
// alone. An explicitly empty token always fails. Omitting the precondition
// keeps the low-level repository's unconditional write behavior.
func WithExpectedVersion(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, expectedVersionKey{}, version)
}

// ExpectedVersion returns the expected fingerprint and whether one was supplied.
func ExpectedVersion(ctx context.Context) (string, bool) {
	v, ok := ctx.Value(expectedVersionKey{}).(string)
	return v, ok
}

// EntryVersion fingerprints an entry as returned by Find, including its
// identity, site, publication state and data. This encoding is also the
// working copy base used before v0.13.0. An unavailable version is empty.
func EntryVersion(e *content.Entry) string {
	if e == nil {
		return ""
	}
	v := *e
	v.Date, v.CreatedAt, v.UpdatedAt = v.Date.UTC(), v.CreatedAt.UTC(), v.UpdatedAt.UTC()
	v.Data = content.PlainData(v.Data)
	return fingerprint(v)
}

// GlobalVersion fingerprints a set's own stored values, before applying
// fallback values from other sites. A defined set without a row has a
// version too, so two first edits cannot silently replace one another.
func GlobalVersion(g *content.GlobalValues) string {
	if g == nil {
		return ""
	}
	v := *g
	v.UpdatedAt = v.UpdatedAt.UTC()
	v.Data = content.PlainData(v.Data)
	if v.Data == nil {
		v.Data = map[string]any{}
	}
	return fingerprint(v)
}

// TermVersion fingerprints the stored term returned by Find, including
// its taxonomy and slug. TermVersion(nil) is a create-only precondition
// for a slug without stored data.
func TermVersion(t *content.Term) string {
	if t == nil {
		return fingerprint(nil)
	}
	v := *t
	v.CreatedAt, v.UpdatedAt = v.CreatedAt.UTC(), v.UpdatedAt.UTC()
	v.Data = content.PlainData(v.Data)
	return fingerprint(v)
}

func fingerprint(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// CheckVersion checks a protected write against the current fingerprint.
// A repository must retain its write lock from the read through the write.
func CheckVersion(ctx context.Context, actual string) error {
	if expected, ok := ExpectedVersion(ctx); ok && (expected == "" || expected != actual) {
		return &VersionConflictError{Expected: expected, Actual: actual}
	}
	return nil
}

// VersionedWrites is an optional capability of entry, term and global repositories.
// Only advertise it when checking the supplied version atomically with the
// write. The service layer can then reject unsupported protected writes.
type VersionedWrites interface {
	SupportsVersionedWrites() bool
}

// WithoutExpectedVersion detaches a write precondition from unrelated work.
func WithoutExpectedVersion(ctx context.Context) context.Context {
	return context.WithValue(ctx, expectedVersionKey{}, nil)
}

// Message describes how the caller can recover without losing their edits.
func (e *VersionConflictError) Message() string {
	return "Content changed. Reload the current version and compare your edits before saving."
}

// Details returns the version information for a structured conflict response.
func (e *VersionConflictError) Details() map[string]any {
	return map[string]any{"expected_version": e.Expected, "current_version": e.Actual}
}
