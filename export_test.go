package skriveri

// SetWarn makes c send the warnings it would log to warn.
func SetWarn(c *CMS, warn func(msg string)) { c.warn = warn }
