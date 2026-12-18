package flatfile

// WithSubmissionsReadFile sets the function [Submissions] reads a file's
// contents with when it summarises or checks it, so a test can make a
// read fail without changing the file.
func WithSubmissionsReadFile(read func(string) ([]byte, error)) SubmissionsOption {
	return func(r *Submissions) { r.readFile = read }
}

// ExplainsOwnEvent reports whether the watch loop, looking now, would take
// an event for path as the store's own write rather than reload.
func ExplainsOwnEvent(s *Store, path string) bool {
	return s.explained(map[string]bool{path: true}, s.takeOwn())
}
