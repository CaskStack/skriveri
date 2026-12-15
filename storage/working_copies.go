package storage

import (
	"context"
	"errors"
	"time"

	"github.com/caskstack/skriveri/content"
)

// ErrWorkingCopyConflict means a concurrent edit won or the submitted
// version is stale. Reload the current copy before trying another edit.
var ErrWorkingCopyConflict = errors.New("skriveri: working copy changed, reload before saving")

// WorkingCopyRepository is an optional capability of an EntryRepository.
// There is one private copy per entry ID, separate from entry queries,
// transfers and public rendering. Field values return in plain form.
type WorkingCopyRepository interface {
	// FindWorkingCopy returns ErrNotFound when no copy exists.
	FindWorkingCopy(ctx context.Context, id string) (*content.WorkingCopy, error)
	// SaveWorkingCopy inserts when expected is empty. Otherwise the old
	// version must match expected. Supply a fresh, non-empty Version.
	SaveWorkingCopy(ctx context.Context, w *content.WorkingCopy, expected string) error
	// DeleteWorkingCopy removes only the supplied version.
	DeleteWorkingCopy(ctx context.Context, id, expected string) error
	// CommitWorkingCopy locks this version while publish writes the entry
	// using the supplied context. It removes the copy only on success.
	CommitWorkingCopy(ctx context.Context, id, expected string, publish func(context.Context) error) error
	// DueWorkingCopies returns scheduled copies through now in ascending
	// publication time, then entry ID order, across all sites.
	DueWorkingCopies(ctx context.Context, now time.Time) ([]*content.WorkingCopy, error)
}
