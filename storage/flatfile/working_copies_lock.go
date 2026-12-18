package flatfile

import (
	"errors"
	"io/fs"
	"os"

	"github.com/caskstack/skriveri/storage"
)

// lockCopy takes the lock directory of one working copy, and returns the
// function that releases it. A lock held by a live process is a conflict.
// A lock whose holder died is taken over where the system can prove the
// death (holdLock and reclaimLock); never on a timer, because publication
// can include a slow external hook.
func lockCopy(lock string) (release func(), err error) {
	if err := os.Mkdir(lock, 0700); err != nil {
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		hold, ok := reclaimLock(lock)
		if !ok {
			return nil, storage.ErrWorkingCopyConflict
		}
		return releaser(lock, hold), nil
	}
	hold, err := holdLock(lock)
	if err != nil {
		os.RemoveAll(lock)
		return nil, err
	}
	return releaser(lock, hold), nil
}

// releaser removes the lock directory before it lets go of the hold, so a
// process waiting to reclaim it finds the directory gone, not unheld.
func releaser(lock string, hold *os.File) func() {
	return func() {
		os.RemoveAll(lock)
		if hold != nil {
			hold.Close()
		}
	}
}
