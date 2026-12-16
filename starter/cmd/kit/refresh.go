//go:build ignore

// Update checksums after reviewing changes in a clean checkout. To ship a
// new file, add a line containing "-  path/from/starter" to files.sha256.
package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
)

func main() {
	const path = "files.sha256"
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	var sums strings.Builder
	for line := range strings.Lines(string(data)) {
		_, name, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "  ")
		if !ok {
			panic(line)
		}
		b, err := os.ReadFile("../../" + name)
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), name)
	}
	if err := os.WriteFile(path, []byte(sums.String()), 0644); err != nil {
		panic(err)
	}
}
