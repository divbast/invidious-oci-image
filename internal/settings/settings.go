// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package settings turns the container's environment and Invidious' config
// file into the environment of each of the two programs, so that neither
// gets the other's settings. It also writes the config file a first start
// needs. No error and no note of its own holds what a setting says, since
// that can be a password.
package settings

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// invidiousDir is the folder Invidious runs in, where a relative name
	// in INVIDIOUS_CONFIG_FILE starts.
	invidiousDir = "/app/invidious"

	// The names of the variables this package reads, and does not only pass
	// on. An empty one counts as not set, as in a compose file that passes
	// on a variable nobody gave.
	configText  = "INVIDIOUS_CONFIG"
	configName  = "INVIDIOUS_CONFIG_FILE"
	companions  = "INVIDIOUS_INVIDIOUS_COMPANION"
	sharedKey   = "INVIDIOUS_INVIDIOUS_COMPANION_KEY"
	hostBinding = "INVIDIOUS_HOST_BINDING"
	interval    = "RESTART_INTERVAL"

	// imageList is the value of companions that names the image's own.
	imageList = `[{private_url: "http://127.0.0.1:8282/companion"}]`
	// keyLength is what Invidious and the companion both ask of the key.
	keyLength = 16
	// longest is the most the kernel takes in one variable, its name and the
	// zero byte at its end included.
	longest = 128 << 10
	// letters is what the key may hold, since the companion takes no other.
	letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

// refused holds the variables the image sets itself, and why an operator's
// is not taken.
var refused = map[string]string{
	"INVIDIOUS_PORT":           "Invidious always listens on port 3000 here: publish that port as another one instead",
	"INVIDIOUS_SOCKET_BINDING": "Invidious always listens on port 3000 here, and not on a socket",
	"HOST":                     "the companion listens inside the container alone",
	"PORT":                     "the companion listens inside the container alone, on a port of its own",
	"SERVER_BASE_PATH":         "Invidious finds the companion at a path that is fixed here",
	"SERVER_SECRET_KEY":        "the companion gets the key that Invidious has: set " + sharedKey + " for both",
	"SERVER_USE_UNIX_SOCKET":   "Invidious reaches the companion by a port, and not by a socket",
	"SERVER_UNIX_SOCKET_PATH":  "Invidious reaches the companion by a port, and not by a socket",
	"CACHE_DIRECTORY":          "the companion can write to one folder alone, which is set here",
	"CONFIG_FILE":              "the companion takes its settings from variables alone",
}

var (
	// shared holds the variables both programs get, in capitals or not. The
	// last four are the engine's and the base image's. The companion has no
	// use for them, but has them in upstream's image, and is to differ from
	// that one in nothing it need not.
	shared = []string{
		"TZ", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"PATH", "HOME", "HOSTNAME", "SSL_CERT_FILE",
	}
	// certificates holds Deno's own variables for the authorities it trusts.
	// It does not read SSL_CERT_FILE.
	certificates = []string{"DENO_CERT", "DENO_TLS_CA_STORE"}
)

// Settings is what the two programs run with.
type Settings struct {
	// Invidious and Companion are each program's whole environment.
	// Companion is nil when Invidious is to use another companion, and the
	// image's own does not run.
	Invidious, Companion []string
	// RestartInterval is the time between planned restarts of Invidious,
	// and 0 for none.
	RestartInterval time.Duration
	// Notes are lines for the log, on what an operator may not expect.
	Notes []string
}

// Load works out the settings. environ is the container's environment.
// companionNames are the variables the companion reads, which the image's
// build lists. configFile is the file Invidious reads where the environment
// names no other, and random is where a new key comes from.
func Load(environ, companionNames []string, configFile string, random io.Reader) (Settings, error) {
	if len(companionNames) == 0 {
		return Settings{}, errors.New("the image's list of the companion's settings is empty")
	}
	env, err := read(environ)
	if err != nil {
		return Settings{}, err
	}
	s := Settings{RestartInterval: 24 * time.Hour}
	if text := env[interval]; text != "" {
		if s.RestartInterval, err = time.ParseDuration(text); err != nil || s.RestartInterval < 0 {
			return Settings{}, errors.New(interval + " must be a time such as 12h or 90m, or 0 for no planned restarts")
		}
	}
	invidious := map[string]string{"INVIDIOUS_PORT": "3000", "INVIDIOUS_SOCKET_BINDING": "null"}
	companion := map[string]string{
		"HOST": "127.0.0.1", "PORT": "8282", "SERVER_BASE_PATH": "/companion", "CACHE_DIRECTORY": "/tmp",
		"DENO_DIR": "/app/companion/.deno", "DENO_NO_UPDATE_CHECK": "1", "DENO_NO_PROMPT": "1",
	}
	for name, value := range env {
		switch {
		case name == interval:
		case slices.Contains(shared, strings.ToUpper(name)):
			invidious[name], companion[name] = value, value
		case slices.Contains(certificates, name), slices.Contains(companionNames, name) && !strings.HasPrefix(name, "INVIDIOUS_"):
			companion[name] = value
		default:
			invidious[name] = value
		}
	}

	switch strings.Trim(env[hostBinding], `"'`) {
	case "", "0.0.0.0":
		invidious[hostBinding] = "0.0.0.0"
	case "::":
		// Invidious reads its variables as YAML, where :: alone is a mapping
		invidious[hostBinding] = `"::"`
	default:
		return Settings{}, errors.New(hostBinding + " must be 0.0.0.0 or ::, since the health check asks Invidious inside the container")
	}
	own, note, err := inUse(env, configFile)
	if err != nil {
		return Settings{}, err
	}
	if note != "" {
		s.Notes = append(s.Notes, note)
	}
	if own {
		key, err := pairKey(env[sharedKey], random)
		if err != nil {
			return Settings{}, err
		}
		invidious[companions], invidious[sharedKey], companion["SERVER_SECRET_KEY"] = imageList, key, key
	} else {
		companion = nil
	}
	if name := savesUnread(env, configFile); name != "" {
		s.Notes = append(s.Notes, name+" is set, so settings saved on Invidious' own preferences page are lost at the next start")
	}
	s.Invidious, s.Companion = environment(invidious), environment(companion)
	return s, nil
}

// read returns environ by name, with what each _FILE variable names under
// the plain name, and without the variables above that are empty. It
// refuses those the image sets itself.
func read(environ []string) (map[string]string, error) {
	env := make(map[string]string, len(environ))
	for _, variable := range environ {
		name, value, _ := strings.Cut(variable, "=")
		env[name] = value
	}
	for _, plain := range slices.Sorted(maps.Keys(refused)) {
		for _, name := range []string{plain, plain + "_FILE"} {
			if value := env[name]; value != "" {
				hint := ""
				if strings.HasPrefix(value, "tcp://") {
					hint = ". Kubernetes sets it where a Service has the name invidious: give the pod enableServiceLinks: false"
				}
				return nil, fmt.Errorf("%s cannot be set: %s%s", name, refused[plain], hint)
			}
			delete(env, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		plain, found := strings.CutSuffix(name, "_FILE")
		if !found || name == configName || !strings.HasPrefix(plain, "INVIDIOUS_") && plain != "YOUTUBE_SESSION_COOKIES" && plain != "PROXY" {
			continue
		}
		file := env[name]
		delete(env, name)
		if file == "" {
			continue
		}
		if env[plain] != "" {
			return nil, fmt.Errorf("%s and %s are both set: set one of them", plain, name)
		}
		text, err := readNamed(name, file)
		if err != nil {
			return nil, err
		}
		text = strings.TrimRight(text, "\r\n")
		wrong := ""
		switch {
		case text == "":
			wrong = "is empty"
		case len(plain)+len("=")+len(text) >= longest:
			wrong = "is too long for a variable, which can hold 128 KiB"
		case strings.Contains(text, "\x00") || !utf8.ValidString(text):
			wrong = "is not plain text in UTF-8"
		case !strings.HasPrefix(plain, "INVIDIOUS_") && strings.ContainsAny(text, "\r\n"):
			wrong = "has more than one line"
		}
		if wrong != "" {
			return nil, fmt.Errorf("the file that %s names %s", name, wrong)
		}
		env[plain] = text
	}
	for _, name := range []string{configText, configName, companions, sharedKey} {
		if env[name] == "" {
			delete(env, name)
		}
	}
	return env, nil
}

// readNamed returns what is in the file that the variable name names. Its
// error leaves the file's own name out: someone may have put the secret
// itself there.
func readNamed(name, file string) (string, error) {
	text, err := os.ReadFile(file) //nolint:gosec // G304: the file the operator names
	if err != nil {
		if perr, ok := errors.AsType[*fs.PathError](err); ok {
			err = perr.Err
		}
		return "", fmt.Errorf("the file that %s names cannot be read: %w", name, err)
	}
	return string(text), nil
}

// inUse says whether Invidious uses the image's own companion, by the first
// of the places Invidious reads that is set, and gives a line for the log
// where an operator may not expect that.
func inUse(env map[string]string, configFile string) (own bool, note string, err error) {
	where, text := companions, env[companions]
	if text == "" {
		if where, text, err = configOf(env, configFile); err != nil {
			return false, "", err
		}
	}
	switch in := usesOf(text); {
	case in == mixed:
		return false, "", errors.New(where + " names this image's own companion, at port 8282 of the container itself, together with others: name either that one or the others")
	case in == other:
		return false, where + " says which companion Invidious uses, so this image's own is not started, and its settings do nothing", nil
	case in == none && where == companions:
		return false, "", errors.New(where + " has no private_url in it, so it names no companion: unset it to use this image's own")
	case hasPublicURL(text):
		return true, where + " gives this image's own companion a public_url, which is not used: Invidious passes on what is for the companion", nil
	}
	return true, "", nil
}

// configOf returns the text of the configuration Invidious reads, and where
// it is.
func configOf(env map[string]string, configFile string) (where, text string, err error) {
	switch {
	case env[configText] != "":
		return configText, env[configText], nil
	case env[configName] != "":
		text, err = readNamed(configName, inInvidious(env[configName]))
		return "the file that " + configName + " names", text, err
	}
	b, err := os.ReadFile(configFile) //nolint:gosec // G304: the image's own config file
	return configFile, string(b), err
}

// savesUnread returns the variable that has Invidious read its settings
// from another place than configFile, which is where it saves them.
func savesUnread(env map[string]string, configFile string) string {
	if env[configText] != "" {
		return configText
	}
	if env[configName] == "" {
		return ""
	}
	read, err := os.Stat(inInvidious(env[configName]))
	saved, serr := os.Stat(configFile)
	if err == nil && serr == nil && os.SameFile(read, saved) {
		return ""
	}
	return configName
}

// inInvidious returns file as Invidious finds it from its own folder.
func inInvidious(file string) string {
	if filepath.IsAbs(file) {
		return file
	}
	return filepath.Join(invidiousDir, file)
}

// pairKey returns the key both programs get: the operator's, or a new one.
func pairKey(operators string, random io.Reader) (string, error) {
	if operators == "" {
		return randomText(random, keyLength)
	}
	if len(operators) != keyLength || strings.Trim(operators, letters) != "" {
		return "", fmt.Errorf("%s must be %d letters and digits", sharedKey, keyLength)
	}
	return operators, nil
}

// randomText returns n letters and digits, each as likely as any other.
func randomText(random io.Reader, n int) (string, error) {
	text := make([]byte, 0, n)
	for b := make([]byte, 1); len(text) < n; {
		if _, err := io.ReadFull(random, b); err != nil {
			return "", fmt.Errorf("no random bytes for a new key: %w", err)
		}
		// 256 is no multiple of 62, so the last few bytes would make some
		// letters likelier
		if int(b[0]) < 256/len(letters)*len(letters) {
			text = append(text, letters[int(b[0])%len(letters)])
		}
	}
	return string(text), nil
}

// environment returns env as a program is given it, in order, and nil for nil.
func environment(env map[string]string) []string {
	if env == nil {
		return nil
	}
	variables := make([]string, 0, len(env))
	for _, name := range slices.Sorted(maps.Keys(env)) {
		variables = append(variables, name+"="+env[name])
	}
	return variables
}

// WriteStarting writes the config file of a first start to path, for
// Invidious alone to read, unless something is there: that is the
// operator's, and is not touched. Two containers that start for the first
// time at once, on one volume, can both write it, and the later one's stays:
// the image is made for a volume of its own. sourceURL is where the source of this
// image is, which Invidious links to at the foot of its pages.
func WriteStarting(path, sourceURL string, random io.Reader) (written bool, err error) {
	if _, err = os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	key, err := randomText(random, 32)
	if err != nil {
		return false, err
	}
	// Under another name first, so that a start that is cut short leaves no
	// half a file, which the next start would take for the operator's.
	// CreateTemp gives it mode 0600
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*.yml")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(f.Name()) }() // there only where the rename failed
	_, err = fmt.Fprintf(f, "hmac_key: %q\ncheck_tables: true\nmodified_source_code_url: %q\n", key, sourceURL)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	return err == nil, err
}
