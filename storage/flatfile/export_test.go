package flatfile

// WithSubmissionsReadFile sets the function [Submissions] reads a file's
// contents with when it summarises or checks it, so a test can make a
// read fail without changing the file.
func WithSubmissionsReadFile(read func(string) ([]byte, error)) SubmissionsOption {
	return func(r *Submissions) { r.readFile = read }
}
