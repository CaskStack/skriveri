// Package durable makes a rename survive a crash: after a file is renamed
// into a directory, the directory itself must reach the disk too.
package durable

// SyncDir flushes the directory at path, so that a rename or a new file in
// it survives a power loss. Where the system cannot sync a directory (on
// Windows, or a filesystem that refuses), it does nothing.
func SyncDir(path string) error {
	return syncDir(path)
}
