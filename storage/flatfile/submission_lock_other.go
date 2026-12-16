//go:build !darwin && !linux && !freebsd && !netbsd && !openbsd && !dragonfly

package flatfile

import (
	"errors"
	"io/fs"
	"os"
)

// On platforms without flock, never steal a lock just because it is old.
// After a crash an operator must check for writers before clearing it.
func tryFormLock(path string) (func(), error) {
	if err := os.Mkdir(path, 0700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, nil
		}
		return nil, err
	}
	return func() { os.Remove(path) }, nil
}
