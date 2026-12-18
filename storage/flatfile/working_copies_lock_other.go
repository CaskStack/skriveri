//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package flatfile

import "os"

// Without flock a lock's holder cannot be proven dead: a stale lock stays
// until someone removes it by hand.
func holdLock(string) (*os.File, error) { return nil, nil }

func reclaimLock(string) (*os.File, bool) { return nil, false }
