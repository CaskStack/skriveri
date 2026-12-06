// Package content defines Skriveri's content model: entries, collections,
// blueprints, field types, and the closed entry query language.
//
// The package is plain Go with no dependency on Laravel Go, so storage
// drivers, console commands, and agent tools can share it and test it in
// isolation. It holds no package-level mutable state: field types live in a
// [FieldTypes] registry that the caller constructs.
package content
