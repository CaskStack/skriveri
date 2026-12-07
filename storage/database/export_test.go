package database

// WithPlanObserver tells observe, for every Query and Count, whether it ran
// entirely in SQL (conditions, search, order, limit, and offset) rather than
// loading rows and finishing in memory.
func WithPlanObserver(observe func(inSQL bool)) Option {
	return func(r *Entries) { r.planned = observe }
}
