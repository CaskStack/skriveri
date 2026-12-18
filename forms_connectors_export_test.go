package skriveri

import (
	"net/netip"
)

// FormDeliveryJob is the delivery job, for tests.
type FormDeliveryJob = formDeliveryJob

// CheckPublicAddress reports why a webhook may not connect to an address,
// or "" when it may.
func CheckPublicAddress(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return "not an address: " + addr
	}
	if err := checkPublicAddress(ip); err != nil {
		return err.Error()
	}

	return ""
}

// EscapeMarkdown is escapeMarkdown, for tests.
func EscapeMarkdown(s string) string { return escapeMarkdown(s) }

// UploadsPath returns the directory on the uploads disk where a
// submission's files are kept.
func UploadsPath(c *CMS, form, id string) string {
	p, _ := c.forms.uploads.(*diskUploads).dir(form, id)

	return p
}

// ForgetFormFailuresInMemory empties the failures this process met, as a
// process that did not meet them has none.
func ForgetFormFailuresInMemory(c *CMS) {
	c.forms.mu.Lock()
	c.forms.failures = nil
	c.forms.mu.Unlock()
}

// RecordFormFailureInMemory keeps a failure in this process's memory only,
// as one recorded while the cache did not answer is.
func RecordFormFailureInMemory(c *CMS, p Problem) {
	c.forms.mu.Lock()
	c.forms.failures = append(c.forms.failures, p)
	c.forms.mu.Unlock()
}
