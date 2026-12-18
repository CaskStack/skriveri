//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package flatfile

import (
	"os"
	"path/filepath"
	"syscall"
)

// heldName is the file in a lock directory that its holder keeps an
// exclusive flock on. The system drops a flock when its process ends, so
// a lock directory whose file can be flocked has lost its holder.
const heldName = "held"

// holdLock flocks a new file in the lock directory, then renames it into
// place. The file has its flock before anyone can open it by name.
func holdLock(lock string) (*os.File, error) {
	f, err := os.CreateTemp(lock, ".holding-*")
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	if err := os.Rename(f.Name(), filepath.Join(lock, heldName)); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// reclaimLock takes over a lock directory whose holder has died. It
// reports false while the holder lives, for a lock left by a version
// without the held file, and when the directory changed meanwhile.
func reclaimLock(lock string) (*os.File, bool) {
	path := filepath.Join(lock, heldName)
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, false
	}
	// The holder may have released the lock, and another process taken a
	// new one, after the file was opened: take over only the same file.
	opened, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, false
	}
	current, err := os.Stat(path)
	if err != nil || !os.SameFile(opened, current) {
		f.Close()
		return nil, false
	}
	return f, true
}
