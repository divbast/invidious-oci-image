// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package settings

import (
	"regexp"
	"strings"
)

// list is what a config file says of the companions Invidious is to use.
type list int

const (
	none  list = iota // no list, or an empty one
	image             // the image's own companion, as Invidious saves it
	other             // any other list
)

// saved is how Invidious writes the image's own list, below its key, when
// an admin saves the preferences page.
const saved = `
- private_url: http://127.0.0.1:8282/companion
  public_url: /companion
  builtin_proxy: true`

var (
	// comment is a comment, to the end of its line.
	comment = regexp.MustCompile(`(?:^|[ \t])#.*$`)
	// topKey is the key at the top level, in quotes or not, and in YAML's
	// long form or with a tag or not. Its value is the rest of its line and
	// the lines below that are part of it.
	topKey = regexp.MustCompile(`(?m)^(?:[?&!]\S*[ \t]+)*["']?invidious_companion["']?[ \t]*(?::(?:[ \t]+(.*))?)?$((?:\n[] :-].*)*)`)
	// empty is a value that Invidious takes for no list.
	empty = regexp.MustCompile(`^\s*(?:~|null|Null|NULL|\[\s*\])?$`)

	// quotedOrComment and anyKey are for a text in brackets, as JSON is,
	// where a key can stand anywhere in a line.
	quotedOrComment = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'[^']*'|(?:^|\s)#[^\n]*`)
	anyKey          = regexp.MustCompile(`(?:^|[{,\s])["']?invidious_companion["']?\s*:\s*(~|null|\[\s*\])?`)
)

// listIn says which companions the text of a config file names. It is no
// reader of YAML: it looks for the one key among those at the top level,
// where the last one counts. In a text in brackets, or one that merges
// settings into its top level, it looks for the key at any depth. A list it
// does not know for the image's own is another's, whatever is in it.
func listIn(text string) list {
	var document strings.Builder // without comments, and its top level not indented
	top := -1                    // how far the top level is indented, once it is known
	for line := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		line = strings.TrimRight(comment.ReplaceAllString(strings.TrimRight(line, "\r\n"), ""), " \t")
		if marker, rest, _ := strings.Cut(line, " "); marker == "---" || marker == "..." {
			if top >= 0 {
				break
			}
			if line = rest; !strings.HasPrefix(line, "{") {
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
		if indent == top && (key[0] == '{' || strings.HasPrefix(key, "<<")) {
			return listAnywhere(text)
		}
		document.WriteString(line[min(top, indent):] + "\n")
	}
	found := none
	for _, m := range topKey.FindAllStringSubmatch(document.String(), -1) {
		switch {
		case empty.MatchString(m[1] + m[2]):
			found = none
		case m[1] == "" && m[2] == saved:
			found = image
		default:
			found = other
		}
	}
	return found
}

// listAnywhere is listIn for a text where the key can be anywhere.
func listAnywhere(text string) list {
	text = quotedOrComment.ReplaceAllStringFunc(text, func(part string) string {
		if part[0] == '"' || part[0] == '\'' {
			return part
		}
		return ""
	})
	found := none
	for _, m := range anyKey.FindAllStringSubmatch(text, -1) {
		if found = other; m[1] != "" {
			found = none
		}
	}
	return found
}
