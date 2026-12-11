package database

// WithPlanObserver tells observe, for every Query and Count, whether it ran
// entirely in SQL (conditions, search, order, limit, and offset) rather than
// loading rows and finishing in memory.
func WithPlanObserver(observe func(inSQL bool)) Option {
	return func(r *Entries) { r.planned = observe }
}

// WithReindexBatchHook calls after once Reindex has written each batch of
// rows, so a test can change a blueprint while it runs.
func WithReindexBatchHook(after func()) Option {
	return func(r *Entries) { r.reindexed = after }
}

// EncodeData is encodeData, which writes the data column.
var EncodeData = encodeData

// DecodeAndEncode decodes a stored data column and encodes it again, as
// the unchanged checks do.
func DecodeAndEncode(raw string) (string, error) {
	m, err := decodeData(raw)
	if err != nil {
		return "", err
	}
	return encodeData(m)
}
