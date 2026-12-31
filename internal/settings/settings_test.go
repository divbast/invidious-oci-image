// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package settings

import (
	"bytes"
	"cmp"
	_ "embed"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// secret is in every value a test gives that no error and no note may hold.
const secret = "s3cret"

// otherList is a list of companions as an operator writes it.
const otherList = "invidious_companion:\n  - private_url: http://" + secret + ":8282/companion\n"

// adminSave is the config file Invidious itself wrote when an admin saved
// the preferences page, with the settings Load gives it. Its footer is
// text that says invidious_companion, folded over two lines.
//
//go:embed testdata/admin-save.yml
var adminSave string

// companionNames are some of the names in the image's SETTINGS.
var companionNames = []string{"HOST", "PORT", "PROXY", "SERVER_VERIFY_REQUESTS", "YOUTUBE_SESSION_COOKIES"}

// random gives the key abcdefghijklmnop, after two bytes that would make
// some letters likelier than others and must not be used.
func random() *bytes.Reader {
	b := bytes.NewBuffer([]byte{255, 248})
	for i := range byte(48) {
		b.WriteByte(i)
	}
	return bytes.NewReader(b.Bytes())
}

// file writes text to a new file and returns its name.
func file(t *testing.T, text string) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// environ is base with more on top, as a program is given it.
func environ(base map[string]string, more ...string) []string {
	all := maps.Clone(base)
	for _, variable := range more {
		name, value, _ := strings.Cut(variable, "=")
		all[name] = value
	}
	list := make([]string, 0, len(all))
	for name, value := range all {
		list = append(list, name+"="+value)
	}
	slices.Sort(list)
	return list
}

func TestLoad(t *testing.T) {
	t.Parallel()
	invidious := map[string]string{
		"INVIDIOUS_PORT":           "3000",
		"INVIDIOUS_SOCKET_BINDING": "null",
		"INVIDIOUS_HOST_BINDING":   "0.0.0.0",
	}
	paired := maps.Clone(invidious)
	paired["INVIDIOUS_INVIDIOUS_COMPANION"] = `[{private_url: "http://127.0.0.1:8282/companion"}]`
	paired["INVIDIOUS_INVIDIOUS_COMPANION_KEY"] = "abcdefghijklmnop"
	companion := map[string]string{
		"HOST":                 "127.0.0.1",
		"PORT":                 "8282",
		"SERVER_BASE_PATH":     "/companion",
		"SERVER_SECRET_KEY":    "abcdefghijklmnop",
		"CACHE_DIRECTORY":      "/tmp",
		"DENO_DIR":             "/app/companion/.deno",
		"DENO_NO_UPDATE_CHECK": "1",
		"DENO_NO_PROMPT":       "1",
	}
	const (
		notStarted = "this image's own is not started"
		setToNone  = "set to use no companion"
		notUsed    = "public_url"
		savesLost  = "preferences page are lost"
	)
	text := file(t, secret+"\r\n\n")
	another, saved := file(t, otherList), file(t, adminSave)
	for name, tt := range map[string]struct {
		env    []string // the container's environment
		config string   // the config file

		invidious, companion []string // what each gets on top of the usual
		other                bool     // another companion is in use
		notes                []string // a part of each note
		interval             time.Duration
		refused              string // a part of the error
	}{
		"nothing set": {},
		"the operator's key": {
			env:       []string{"INVIDIOUS_INVIDIOUS_COMPANION_KEY=0123456789ABCDEF"},
			invidious: []string{"INVIDIOUS_INVIDIOUS_COMPANION_KEY=0123456789ABCDEF"},
			companion: []string{"SERVER_SECRET_KEY=0123456789ABCDEF"},
		},
		"a short key":            {env: []string{"INVIDIOUS_INVIDIOUS_COMPANION_KEY=" + secret}, refused: "INVIDIOUS_INVIDIOUS_COMPANION_KEY"},
		"a key with a sign":      {env: []string{"INVIDIOUS_INVIDIOUS_COMPANION_KEY=" + secret + "-123456789"}, refused: "INVIDIOUS_INVIDIOUS_COMPANION_KEY"},
		"a variable nobody gave": {env: []string{"INVIDIOUS_INVIDIOUS_COMPANION_KEY=", "INVIDIOUS_CONFIG=", "HOST=", "RESTART_INTERVAL="}},

		"another companion by variable": {
			env:       []string{"INVIDIOUS_INVIDIOUS_COMPANION=[{private_url: http://" + secret + "}]", "INVIDIOUS_INVIDIOUS_COMPANION_KEY=" + secret, "PROXY=x"},
			invidious: []string{"INVIDIOUS_INVIDIOUS_COMPANION=[{private_url: http://" + secret + "}]", "INVIDIOUS_INVIDIOUS_COMPANION_KEY=" + secret},
			other:     true,
			notes:     []string{notStarted},
		},
		"no companion by variable": {
			env:       []string{"INVIDIOUS_INVIDIOUS_COMPANION=[]"},
			config:    adminSave,
			invidious: []string{"INVIDIOUS_INVIDIOUS_COMPANION=[]"},
			other:     true,
			notes:     []string{setToNone},
		},
		"the image's own companion by variable":       {env: []string{`INVIDIOUS_INVIDIOUS_COMPANION=[{"private_url":"http://localhost:8282/companion"}]`}, config: otherList},
		"the image's own by variable, with a comment": {env: []string{"INVIDIOUS_INVIDIOUS_COMPANION=# - private_url: http://c\n- private_url: http://localhost:8282/companion"}},
		"the image's own at a public address": {
			config: "invidious_companion:\n- private_url: http://localhost:8282/companion\n  public_url: http://" + secret + "\n",
			notes:  []string{notUsed},
		},
		"the image's own and another": {
			env:     []string{"INVIDIOUS_INVIDIOUS_COMPANION=[{private_url: http://127.0.0.1:8282/companion}, {private_url: http://" + secret + "}]"},
			refused: "INVIDIOUS_INVIDIOUS_COMPANION",
		},
		"the key where it is not read": {config: "a:\n  invidious_companion: " + secret + "\n", notes: []string{"mentions invidious_companion"}},
		"another companion in INVIDIOUS_CONFIG": {
			env:       []string{"INVIDIOUS_CONFIG=" + otherList},
			invidious: []string{"INVIDIOUS_CONFIG=" + otherList},
			other:     true,
			notes:     []string{notStarted, savesLost},
		},
		"another companion in the file": {config: otherList, other: true, notes: []string{notStarted}},
		"another companion in the file the operator names": {
			env:       []string{"INVIDIOUS_CONFIG_FILE=" + another},
			invidious: []string{"INVIDIOUS_CONFIG_FILE=" + another},
			other:     true,
			notes:     []string{notStarted, savesLost},
		},
		"INVIDIOUS_CONFIG goes before every file": {
			env:       []string{"INVIDIOUS_CONFIG=hmac_key: " + secret, "INVIDIOUS_CONFIG_FILE=" + another},
			config:    otherList,
			invidious: []string{"INVIDIOUS_CONFIG=hmac_key: " + secret, "INVIDIOUS_CONFIG_FILE=" + another},
			notes:     []string{savesLost},
		},
		"a file named goes before the usual one": {
			env:       []string{"INVIDIOUS_CONFIG_FILE=" + saved},
			config:    otherList,
			invidious: []string{"INVIDIOUS_CONFIG_FILE=" + saved},
			notes:     []string{savesLost},
		},
		"the file an admin save wrote": {config: adminSave},
		"a file that is not there":     {env: []string{"INVIDIOUS_CONFIG_FILE=/none/" + secret}, refused: "INVIDIOUS_CONFIG_FILE"},

		"INVIDIOUS_PORT":           {env: []string{"INVIDIOUS_PORT=" + secret}, refused: "INVIDIOUS_PORT"},
		"a port from Kubernetes":   {env: []string{"INVIDIOUS_PORT=tcp://" + secret}, refused: "enableServiceLinks"},
		"INVIDIOUS_SOCKET_BINDING": {env: []string{"INVIDIOUS_SOCKET_BINDING=" + secret}, refused: "INVIDIOUS_SOCKET_BINDING"},
		"every address":            {env: []string{"INVIDIOUS_HOST_BINDING=0.0.0.0"}},
		// Invidious reads the variable as YAML, where a bare :: is a mapping
		"every address, IPv6 too": {env: []string{"INVIDIOUS_HOST_BINDING=::"}, invidious: []string{`INVIDIOUS_HOST_BINDING="::"`}},
		"IPv6, quoted for YAML":   {env: []string{`INVIDIOUS_HOST_BINDING="::"`}, invidious: []string{`INVIDIOUS_HOST_BINDING="::"`}},
		"one address":             {env: []string{"INVIDIOUS_HOST_BINDING=" + secret}, refused: "INVIDIOUS_HOST_BINDING"},

		"each program's own settings": {
			env:       []string{"INVIDIOUS_DOMAIN=example.org", "INVIDIOUS_BANNER=", "POSTGRES_PASSWORD=" + secret, "SERVER_VERIFY_REQUESTS=true"},
			invidious: []string{"INVIDIOUS_DOMAIN=example.org", "INVIDIOUS_BANNER=", "POSTGRES_PASSWORD=" + secret},
			companion: []string{"SERVER_VERIFY_REQUESTS=true"},
		},
		"settings for both": {
			env:       []string{"TZ=UTC", "HTTP_PROXY=b", "HTTPS_PROXY=c", "NO_PROXY=d", "ALL_PROXY=h", "http_proxy=e", "https_proxy=f", "no_proxy=g"},
			invidious: []string{"TZ=UTC", "HTTP_PROXY=b", "HTTPS_PROXY=c", "NO_PROXY=d", "ALL_PROXY=h", "http_proxy=e", "https_proxy=f", "no_proxy=g"},
			companion: []string{"TZ=UTC", "HTTP_PROXY=b", "HTTPS_PROXY=c", "NO_PROXY=d", "ALL_PROXY=h", "http_proxy=e", "https_proxy=f", "no_proxy=g"},
		},

		"certificates": {
			env:       []string{"SSL_CERT_FILE=/a", "DENO_CERT=/b", "DENO_TLS_CA_STORE=system"},
			invidious: []string{"SSL_CERT_FILE=/a"},
			companion: []string{"DENO_CERT=/b", "DENO_TLS_CA_STORE=system"},
		},

		"settings from files": {
			env:       []string{"INVIDIOUS_DATABASE_URL_FILE=" + text, "YOUTUBE_SESSION_COOKIES_FILE=" + text, "PROXY_FILE=" + text},
			invidious: []string{"INVIDIOUS_DATABASE_URL=" + secret},
			companion: []string{"YOUTUBE_SESSION_COOKIES=" + secret, "PROXY=" + secret},
		},
		"a file form of no setting here": {env: []string{"POSTGRES_PASSWORD_FILE=" + text}, invidious: []string{"POSTGRES_PASSWORD_FILE=" + text}},
		"an empty variable and its file": {
			env:       []string{"INVIDIOUS_HMAC_KEY=", "INVIDIOUS_HMAC_KEY_FILE=" + text},
			invidious: []string{"INVIDIOUS_HMAC_KEY=" + secret},
		},
		"a variable and no name of a file": {env: []string{"PROXY=" + secret, "PROXY_FILE="}, companion: []string{"PROXY=" + secret}},
		"a variable and its file":          {env: []string{"PROXY=" + secret, "PROXY_FILE=" + text}, refused: "PROXY_FILE"},
		"a setting's file that is missing": {env: []string{"INVIDIOUS_HMAC_KEY_FILE=/none/" + secret}, refused: "INVIDIOUS_HMAC_KEY_FILE"},
		"a setting's file with a null":     {env: []string{"INVIDIOUS_HMAC_KEY_FILE=" + file(t, secret+"\x00")}, refused: "INVIDIOUS_HMAC_KEY_FILE"},
		"a setting's file not in UTF-8":    {env: []string{"INVIDIOUS_HMAC_KEY_FILE=" + file(t, secret+"\xff")}, refused: "INVIDIOUS_HMAC_KEY_FILE"},
		"a setting's file that is empty":   {env: []string{"INVIDIOUS_HMAC_KEY_FILE=" + file(t, "\n")}, refused: "INVIDIOUS_HMAC_KEY_FILE"},
		"a setting's file that is huge":    {env: []string{"INVIDIOUS_HMAC_KEY_FILE=" + file(t, strings.Repeat(secret, 1<<15))}, refused: "INVIDIOUS_HMAC_KEY_FILE"},
		"cookies on two lines":             {env: []string{"YOUTUBE_SESSION_COOKIES_FILE=" + file(t, secret+"\n"+secret)}, refused: "YOUTUBE_SESSION_COOKIES_FILE"},
		"a list over lines from a file":    {env: []string{"INVIDIOUS_ADMINS_FILE=" + file(t, "- a\n- b\n")}, invidious: []string{"INVIDIOUS_ADMINS=- a\n- b"}},

		"no planned restarts":  {env: []string{"RESTART_INTERVAL=0"}, interval: -1},
		"restarts by the half": {env: []string{"RESTART_INTERVAL=12h"}, interval: 12 * time.Hour},
		"a time before now":    {env: []string{"RESTART_INTERVAL=-1h"}, refused: "RESTART_INTERVAL"},
		"no time at all":       {env: []string{"RESTART_INTERVAL=" + secret}, refused: "RESTART_INTERVAL"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := Load(tt.env, companionNames, file(t, tt.config), random())
			said := strings.Join(got.Notes, "\n")
			if err != nil {
				said += err.Error()
			}
			if strings.Contains(said, secret) {
				t.Errorf("a line holds a value: %s", said)
			}
			if tt.refused != "" {
				if err == nil || !strings.Contains(err.Error(), tt.refused) {
					t.Errorf("Load() = %v, want an error that names %s", err, tt.refused)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantInvidious, wantCompanion := environ(paired, tt.invidious...), environ(companion, tt.companion...)
			if tt.other {
				wantInvidious, wantCompanion = environ(invidious, tt.invidious...), nil
			}
			if !slices.Equal(got.Invidious, wantInvidious) {
				t.Errorf("Invidious gets\n%q, want\n%q", got.Invidious, wantInvidious)
			}
			if !slices.Equal(got.Companion, wantCompanion) {
				t.Errorf("the companion gets\n%q, want\n%q", got.Companion, wantCompanion)
			}
			if want := max(0, cmp.Or(tt.interval, 24*time.Hour)); got.RestartInterval != want {
				t.Errorf("RestartInterval = %v, want %v", got.RestartInterval, want)
			}
			if !slices.EqualFunc(got.Notes, tt.notes, strings.Contains) {
				t.Errorf("Notes = %q, want one with each of %q", got.Notes, tt.notes)
			}
		})
	}
}

// The image sets these itself, so each is refused by its name, and so is the
// name of a file for it.
func TestRefusedNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"HOST", "PORT", "SERVER_BASE_PATH", "CACHE_DIRECTORY", "SERVER_SECRET_KEY",
		"SERVER_USE_UNIX_SOCKET", "SERVER_UNIX_SOCKET_PATH", "CONFIG_FILE",
		"HOST_FILE", "SERVER_SECRET_KEY_FILE", "INVIDIOUS_PORT_FILE",
	} {
		_, err := Load([]string{name + "=" + secret}, companionNames, file(t, ""), random())
		if err == nil || !strings.HasPrefix(err.Error(), name+" ") || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: Load() = %v, want an error that names it alone", name, err)
		}
	}
}

func TestNoCompanionNames(t *testing.T) {
	t.Parallel()
	if _, err := Load(nil, nil, file(t, ""), random()); err == nil {
		t.Error("Load() took an empty list of the companion's settings")
	}
}

// The file Invidious saves to, under another name, is read again at the next
// start, so there is nothing to note.
func TestSavesAreRead(t *testing.T) {
	t.Parallel()
	configFile, link := file(t, ""), filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(configFile, link); err != nil {
		t.Fatal(err)
	}
	if got, err := Load([]string{"INVIDIOUS_CONFIG_FILE=" + link}, companionNames, configFile, random()); err != nil || got.Notes != nil {
		t.Errorf("Load() notes %q, %v, want nothing", got.Notes, err)
	}
}

// Which companions the text of a config file names. Each text was given to
// Invidious itself, which said whether it saw a list there.
func TestListIn(t *testing.T) {
	t.Parallel()
	const (
		item = "- private_url: http://c\n"
		own  = "- private_url: http://localhost:8282/companion\n"
		key  = "invidious_companion:\n"
		// unread is a text that mentions the key where Invidious may not read it
		unread uses = -1
	)
	for name, tt := range map[string]struct {
		text string
		want uses
	}{
		"key alone":                {"invidious_companion_key: a\n", none},
		"comment":                  {"a: b\n#invidious_companion:\n#" + item, none},
		"comment after a value":    {"a: b # invidious_companion: [c]\n", none},
		"empty":                    {"a: b\ninvidious_companion: [ ] # none\n", none},
		"empty on the next line":   {"invidious_companion:\n  []\n", none},
		"empty, closed lower down": {"invidious_companion: [\n]\na: b\n", none},
		"null":                     {"invidious_companion: ~\na: b\n", none},
		"no value":                 {"invidious_companion:\na: b\n", none},
		"the last of two is empty": {key + item + "invidious_companion: []\n", none},
		"after the document":       {"---\na: b\n---\n" + key + item, none},
		"JSON, key alone":          {`{"a":"b","invidious_companion_key":"c"}`, none},
		"in a text":                {"banner: |\n  invidious_companion:\n    " + item, unread},
		"in another setting":       {"a:\n  invidious_companion:\n    " + item, unread},
		"in another in brackets":   {"a:\n  {invidious_companion: [c]}\n", unread},
		"old Mac line ends":        {"a: b\r" + "invidious_companion:\r- private_url: http://c\r", other},
		"plain":                    {"a: b\n" + key + item, other},
		"quoted":                   {"\"invidious_companion\":\n" + item, other},
		"quoted once":              {"'invidious_companion' :\n" + item, other},
		"every line indented":      {"# c\n  a: b\n  invidious_companion:\n    " + item, other},
		"after a comment":          {"invidious_companion: # c\n\n  # d\n  " + item, other},
		"in brackets":              {"invidious_companion: [{private_url: http://c}]\n", other},
		"in brackets lower down":   {"invidious_companion: [\n{private_url: http://c}\n]\na: b\n", other},
		"the last of two has one":  {"invidious_companion: []\n" + key + item, other},
		"after the start mark":     {"%YAML 1.1\n--- # c\n" + key + item + "---\na: b\n", other},
		"after a byte order mark":  {"\ufeff" + key + item, other},
		"Windows line ends":        {"a: b\r\ninvidious_companion:\r\n- private_url: http://c\r\n", other},
		"long form of a key":       {"? invidious_companion\n: " + item, other},
		"merged":                   {"a: &a\n  invidious_companion:\n    " + item + "<<: *a\n", other},
		"merged, in quotes":        {"a: &a\n  invidious_companion:\n    " + item + "\"<<\": *a\n", other},
		"JSON":                     {`{"a":"b # c","invidious_companion":[{"private_url":"http://c"}],"d":{"invidious_companion":[]}}`, other},
		"JSON with a tag":          {"---\t!!map {invidious_companion: [{private_url: http://c}]}", other},
		"brackets over lines":      {"--- {a: b, # c\n# invidious_companion: []\ninvidious_companion: [{private_url: http://c}]}", other},

		"own":                    {"a: b\n" + key + own, image},
		"own, saved by an admin": {adminSave, image},
		"own, in the example of upstream": {
			"#\n" + key + "  - private_url: \"http://localhost:8282/companion\"\n  # Uncomment for a reverse proxy\n  # public_url: \"http://localhost:8282/companion\"\n\n", image,
		},
		"own, with a field unknown here": {key + own + "  weight: 1\n", image},
		"own, beside another setting":    {key + own + "a:\n  {b: c}\n", image},
		"own, twice":                     {key + own + "- private_url: 'http://127.0.0.1:8282/companion/'\n", image},
		"own, IPv6":                      {key + "- private_url: http://[::1]:8282/companion # c\n", image},
		"own, in brackets":               {"invidious_companion: [private_url: http://127.0.0.1:8282/companion]\n", image},
		"own, IPv6 in brackets":          {`invidious_companion: [{private_url: "http://[::1]:8282/companion"}]`, image},
		"own, on the next line":          {key + "- private_url:\n    http://127.0.0.1:8282/companion\n", image},
		"own, in JSON":                   {`{"a": "b # c", "invidious_companion":[{"private_url":"http:\/\/127.0.0.1:8282\/companion"}]}`, image},
		"own and another":                {key + own + item, mixed},
		"another port":                   {key + "- private_url: http://127.0.0.1:8283/companion\n", other},
		"another path":                   {key + "- private_url: http://127.0.0.1:8282/\n", other},
		"a longer path":                  {key + "- private_url: http://127.0.0.1:8282/companions\n", other},
		"another scheme":                 {key + "- private_url: https://127.0.0.1:8282/companion\n", other},
		"a longer host":                  {key + "- private_url: http://localhost.example.org:8282/companion\n", other},
		"own as the public one alone":    {key + "- public_url: http://localhost:8282/companion\n", other},
	} {
		value, mentioned := listIn(tt.text)
		got := usesOf(value)
		if mentioned {
			got = unread
		}
		if got != tt.want {
			t.Errorf("%s: %q is %v, want %v", name, value, got, tt.want)
		}
	}
}

// A public_url of the operator's own is dropped with the list, and noted.
func TestPublicURL(t *testing.T) {
	t.Parallel()
	const own = "- private_url: http://localhost:8282/companion\n"
	for list, want := range map[string]bool{
		own: false,
		own + "  public_url: /companion\n  builtin_proxy: true": false,
		own + "  public_url:\n  builtin_proxy: true":            false,
		own + "  public_url: \"\"\n":                            false,
		own + "  # public_url: https://a.example\n":             false,
		own + "  public_url: https://a.example\n":               true,
		`[{"public_url":"https://a.example"}]`:                  true,
	} {
		if got := hasPublicURL(list); got != want {
			t.Errorf("hasPublicURL(%q) = %v, want %v", list, got, want)
		}
	}
}

func TestWriteStarting(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.yml")
	for _, wantWritten := range []bool{true, false} {
		written, err := WriteStarting(path, "https://example.org/source", random())
		if err != nil || written != wantWritten {
			t.Fatalf("WriteStarting() = %v, %v, want %v", written, err, wantWritten)
		}
		const want = "hmac_key: \"abcdefghijklmnopqrstuvwxyzABCDEF\"\ncheck_tables: true\nmodified_source_code_url: \"https://example.org/source\"\n"
		if got, err := os.ReadFile(path); err != nil || string(got) != want { //nolint:gosec // G304: the test's own file
			t.Errorf("the file holds %q, %v, want %q", got, err, want)
		}
		if info, err := os.Stat(path); err != nil || info.Mode() != 0o600 {
			t.Errorf("the file has mode %v, %v", info.Mode(), err)
		}
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 1 {
		t.Errorf("the folder holds %v, %v, want the file alone", left, err)
	}
}

// An existing file is the operator's, whatever it is, and stays as it is.
func TestWriteStartingLeavesWhatIsThere(t *testing.T) {
	t.Parallel()
	existing, link := file(t, "not: ours"), filepath.Join(t.TempDir(), "config.yml")
	if err := os.Symlink("nowhere", link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{existing, link} {
		if written, err := WriteStarting(path, "", random()); err != nil || written {
			t.Errorf("WriteStarting() = %v, %v, want nothing written", written, err)
		}
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "not: ours" { //nolint:gosec // G304: the test's own file
		t.Errorf("the file holds %q, %v", got, err)
	}
	if to, err := os.Readlink(link); err != nil || to != "nowhere" {
		t.Errorf("the link leads to %q, %v", to, err)
	}
}
