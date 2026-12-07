package mcp

import (
	"strings"
	"unicode"
)

// maxSlug is the longest slug content.ValidSlug accepts.
const maxSlug = 200

// SlugRule describes how create_entry derives a slug from a title.
const SlugRule = `lower-case the title, write common accented Latin letters without their accents (é becomes e, æ ae, ø o, å a, ß ss), turn every run of other characters into one hyphen, trim hyphens from both ends, and cut it to 200 characters at a hyphen: "Hello, World!" becomes "hello-world"`

// folds writes letters with diacritics, and ligatures, as plain ASCII.
var folds = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ā': "a", 'ą': "a",
	'æ': "ae", 'ç': "c", 'ć': "c", 'č': "c", 'ď': "d", 'đ': "d", 'ð': "d",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ę': "e", 'ě': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ī': "i", 'ł': "l", 'ñ': "n", 'ń': "n", 'ň': "n",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o", 'ō': "o", 'ő': "o", 'œ': "oe",
	'ř': "r", 'ś': "s", 'š': "s", 'ß': "ss", 'ť': "t", 'þ': "th",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ū': "u", 'ů': "u", 'ű': "u",
	'ý': "y", 'ÿ': "y", 'ź': "z", 'ż': "z", 'ž': "z",
}

// Slugify derives a slug from a title by [SlugRule]. It returns "" when
// the title has no letters or digits it can use.
func Slugify(title string) string {
	var b strings.Builder
	hyphen := false
	write := func(s string) {
		if hyphen && b.Len() > 0 {
			b.WriteByte('-')
		}
		hyphen = false
		b.WriteString(s)
	}
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			write(string(r))
		case folds[r] != "":
			write(folds[r])
		case unicode.Is(unicode.Mn, r):
			// A combining accent belongs to the letter before it.
		default:
			hyphen = true
		}
	}
	slug := b.String()
	if len(slug) <= maxSlug {
		return slug
	}
	cut := slug[:maxSlug]
	if slug[maxSlug] != '-' {
		// The cut splits a word: drop the part of it that remains.
		if i := strings.LastIndexByte(cut, '-'); i > 0 {
			cut = cut[:i]
		}
	}

	return strings.Trim(cut, "-")
}
