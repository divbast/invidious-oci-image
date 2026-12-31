// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package settings

import (
	"regexp"
	"strings"
)

// uses is what a list of companions has Invidious use.
type uses int

const (
	none  uses = iota // no companion
	image             // the image's own
	other             // the operator's
	mixed             // both
)

// The patterns below are for YAML, which JSON is too. A value of urlField's
// is in quotes or not, and an address in the brackets of IPv6 may be in it.
const (
	urlField = `["']?\s*:\s*(?:"([^"]*)"|'([^']*)'|((?:http://\[::1\])?[^\s,\]}]*))`
	keyMarks = `^(?:[?&!]\S*[ \t]+)*` // YAML's long form of a key, an anchor, a tag
)

var (
	// comment is a comment, or a text in quotes, where a # begins none.
	comment = regexp.MustCompile(`("(?:[^"\\]|\\.)*"|'[^']*')|(?:^|\s)#[^\n]*`)
	marker  = regexp.MustCompile(`^(?:-{3}|\.{3})(?:\s|$)`)
	mention = regexp.MustCompile(`invidious_companion\b`)
	// listKey is the key at the top level. Its value is the rest of its line
	// and the lines below that are part of it.
	listKey = regexp.MustCompile(`(?m)` + keyMarks + `["']?invidious_companion["']?[ \t]*(?::(?:[ \t]+(.*))?)?$((?:\n[] :-].*)*)`)
	// anywhere begins a text in brackets, or a line that merges settings into
	// the top level: the key can then be at any depth.
	anywhere = regexp.MustCompile(keyMarks + `(?:\{|["']?<<)`)

	empty      = regexp.MustCompile(`^\s*(?:~|null|Null|NULL|\[\s*\])?\s*$`)
	privateURL = regexp.MustCompile(`private_url` + urlField)
	publicURL  = regexp.MustCompile(`public_url` + urlField)
	ownAddress = regexp.MustCompile(`^(?i:http://(?:127\.0\.0\.1|localhost|\[::1\])):8282/companion/?$`)

	lineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

// listIn returns the list of companions in the text of a config file, and
// whether the text only mentions one, in a place not read here. It is no
// reader of YAML: it looks for the one key at the top level, where the last
// one counts. Where the key can be at any depth, the whole text is the list.
func listIn(text string) (value string, mentioned bool) {
	text = lineEnds.Replace(strings.TrimPrefix(text, "\ufeff"))
	var document strings.Builder // without comments, and its top level not indented
	top := -1                    // how far the top level is indented, once it is known
	for line := range strings.Lines(text) {
		line = strings.TrimRight(comment.ReplaceAllString(line, "$1"), " \t\n")
		if marker.MatchString(line) {
			if top >= 0 {
				break
			}
			if line = strings.TrimSpace(line[3:]); !anywhere.MatchString(line) {
				continue
			}
		}
		key := strings.TrimLeft(line, " ")
		if key == "" || top < 0 && key[0] == '%' {
			continue
		}
		indent := len(line) - len(key)
		if top < 0 {
			top = indent
		}
		if indent == top && anywhere.MatchString(key) {
			if text = comment.ReplaceAllString(text, "$1"); mention.MatchString(text) {
				return text, false
			}
			return "", false
		}
		document.WriteString(line[min(top, indent):] + "\n")
	}
	keys := listKey.FindAllStringSubmatch(document.String(), -1)
	if len(keys) == 0 {
		return "", mention.MatchString(document.String())
	}
	last := keys[len(keys)-1]
	return last[1] + last[2], false
}

// usesOf says which companions a list names, by their addresses alone, so
// that it does not matter how the list is written or what else is in it.
func usesOf(list string) uses {
	list = comment.ReplaceAllString(list, "$1")
	if empty.MatchString(list) {
		return none
	}
	own, others := false, false
	for _, url := range urls(privateURL, list) {
		if ownAddress.MatchString(url) {
			own = true
		} else {
			others = true
		}
	}
	switch {
	case own && others:
		return mixed
	case own:
		return image
	}
	return other
}

// hasPublicURL reports whether a list gives a companion a public_url other
// than the path at which Invidious passes requests on to the image's own.
func hasPublicURL(list string) bool {
	for _, url := range urls(publicURL, comment.ReplaceAllString(list, "$1")) {
		// With no value, what comes next is the name of another field
		if url != "" && url != "/companion" && !strings.HasSuffix(url, ":") {
			return true
		}
	}
	return false
}

// urls returns the values of a field in a list, in which JSON may write a
// slash as \/.
func urls(field *regexp.Regexp, list string) []string {
	matches := field.FindAllStringSubmatch(list, -1)
	found := make([]string, 0, len(matches))
	for _, m := range matches {
		found = append(found, strings.ReplaceAll(m[1]+m[2]+m[3], `\/`, "/"))
	}
	return found
}
