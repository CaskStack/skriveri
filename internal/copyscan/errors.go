// Package copyscan distinguishes recoverable snapshot failures from a
// failed repository scan. Only the former permit partial publication.
package copyscan

import "strings"

// Unreadable lists skipped IDs. Decoder errors can contain private values,
// so only identify the affected entries in scheduler logs and diagnostics.
type Unreadable []string

func (ids Unreadable) Error() string {
	return "skriveri: check storage access and restore damaged working copies from backup for entries " + strings.Join(ids, ", ")
}

// Err returns nil for a complete scan.
func (ids Unreadable) Err() error {
	if len(ids) == 0 {
		return nil
	}
	return ids
}
