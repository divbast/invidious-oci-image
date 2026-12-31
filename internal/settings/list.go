// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package settings

import (
	"regexp"
	"strings"
)

// uses is which companions a text has Invidious use.
type uses int

const (
	none  uses = iota // no companion
	image             // the image's own
	other             // the operator's
	mixed             // both
)

// value is what a field holds, in YAML or JSON: in quotes or not. An address
// not in quotes may begin with the brackets of IPv6.
const value = `["']?\s*:\s*(?:"([^"]*)"|'([^']*)'|((?:http://\[::1\])?[^\s,\]}]*))`

var (
	privateURL = regexp.MustCompile(`\bprivate_url` + value)
	publicURL  = regexp.MustCompile(`\bpublic_url` + value)
	ownAddress = regexp.MustCompile(`^(?i:http://(?:127\.0\.0\.1|localhost|\[::1\])):8282/companion/?$`)
	// comment is a comment, or a text in quotes, where a # begins none.
	comment = regexp.MustCompile(`("(?:[^"\\\n]|\\.)*"|'[^'\n]*')|(?:^|\s)#[^\r\n]*`)
)

// usesOf says which companions a text names, be it a whole config file or
// the list alone, by each private_url in it. Only that list has a field of
// this name, so the text is not read as YAML, and it does not matter how the
// list is written.
func usesOf(text string) uses {
	found := none
	for _, url := range urls(privateURL, text) {
		one := other
		if ownAddress.MatchString(url) {
			one = image
		}
		if found != none && found != one {
			return mixed
		}
		found = one
	}
	return found
}

// hasPublicURL reports whether a text gives a companion a public_url other
// than the path at which Invidious passes requests on to the image's own.
func hasPublicURL(text string) bool {
	for _, url := range urls(publicURL, text) {
		// With no value, what comes next is the name of another field
		if url != "" && url != "/companion" && !strings.HasSuffix(url, ":") {
			return true
		}
	}
	return false
}

// urls returns the values of a field in a text, outside comments. JSON may
// write a slash as \/.
func urls(field *regexp.Regexp, text string) []string {
	matches := field.FindAllStringSubmatch(comment.ReplaceAllString(text, "$1"), -1)
	found := make([]string, 0, len(matches))
	for _, m := range matches {
		found = append(found, strings.ReplaceAll(m[1]+m[2]+m[3], `\/`, "/"))
	}
	return found
}
