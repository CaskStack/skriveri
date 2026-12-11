package skriveri

import "context"

// SetWarn makes c send the warnings it would log to warn.
func SetWarn(c *CMS, warn func(msg string)) { c.warn = warn }

// SetExportPageSize makes exports read n submissions at a time.
func SetExportPageSize(c *CMS, n int) { c.forms.exportPage = n }

// RunPruneJob runs the scheduled job that prunes submissions.
func RunPruneJob(ctx context.Context) error { return pruneSubmissionsJob{}.Handle(ctx) }
