package mcp

import "github.com/caskstack/skriveri/content"

// SlugRule describes how create_entry derives a slug from a title.
const SlugRule = `lower-case the title, write common accented Latin letters without their accents (é becomes e, æ ae, ø o, å a, ß ss), turn every run of other characters into one hyphen, trim hyphens from both ends, and cut it to 200 characters at a hyphen: "Hello, World!" becomes "hello-world"`

// Slugify derives a slug from a title by [SlugRule]. It returns "" when
// the title has no letters or digits it can use. It is content.Slugify.
func Slugify(title string) string {
	return content.Slugify(title)
}
