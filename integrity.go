package skriveri

import (
	"context"
	"errors"

	"github.com/caskstack/skriveri/content"
	"github.com/caskstack/skriveri/storage"
)

// ErrVersionConflict is matched by a protected write when its snapshot
// differs from the one on disk. Read the current values before retrying.
var ErrVersionConflict = storage.ErrVersionConflict

// VersionConflictError describes a mismatch between the expected and
// stored versions. It matches [ErrVersionConflict].
type VersionConflictError = storage.VersionConflictError

// WithExpectedVersion protects an entry or global write with the opaque
// version obtained before editing. Pass the resulting context only to the
// intended operation. An empty version fails closed. Both built-in drivers
// compare again at the point of mutation. Custom repositories must honor
// [storage.ExpectedVersion] for the same guarantee.
func WithExpectedVersion(ctx context.Context, version string) context.Context {
	return storage.WithExpectedVersion(ctx, version)
}

// EntryVersion returns the version of a stored entry. Capture it before
// editing the entry, even if UpdatedAt has not changed.
func EntryVersion(e *content.Entry) string {
	return storage.EntryVersion(e)
}

// GlobalVersion returns the version of a global set's own values in the
// current site. Editing an inherited value creates a local override.
func GlobalVersion(g *Global) string {
	if g == nil || g.Set == nil {
		return ""
	}
	return storage.GlobalVersion(&content.GlobalValues{
		Handle: g.Set.Handle, Site: g.Site, Data: g.Own(), UpdatedAt: g.UpdatedAt,
	})
}

// ErrVersioningUnavailable means a custom repository does not advertise
// atomic version checks. A protected write must not silently become unconditional.
var ErrVersioningUnavailable = errors.New("skriveri: protected write requires a repository implementing storage.VersionedWrites")

func requireVersioning(ctx context.Context, repo any) error {
	if _, protected := storage.ExpectedVersion(ctx); protected {
		if v, ok := repo.(storage.VersionedWrites); !ok || !v.SupportsVersionedWrites() {
			return ErrVersioningUnavailable
		}
	}
	return nil
}

// protectSnapshot guards the read-modify-write interval even without a
// client precondition. Check an explicit token before interpreting paths:
// a row may have moved, disappeared or changed type since the caller read it.
func protectSnapshot(ctx context.Context, actual string) (context.Context, error) {
	if err := storage.CheckVersion(ctx, actual); err != nil {
		return nil, err
	}
	return WithExpectedVersion(ctx, actual), nil
}
