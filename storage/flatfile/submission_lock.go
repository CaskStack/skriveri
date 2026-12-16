//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package flatfile

import (
	"errors"
	"os"
	"syscall"
)

// Closing the file, including on process exit, releases the lock. Never
// unlink it, as another process may already have the same inode open.
func tryFormLock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}
