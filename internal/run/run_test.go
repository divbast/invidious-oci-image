// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package run

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/divbast/ci/supervise"
	"github.com/divbast/invidious-oci-image/internal/settings"
)

// both are settings with which both programs run.
var both = &settings.Settings{Invidious: []string{"INVIDIOUS_A=1"}, Companion: []string{"SERVER_B=2"}}

// children are the children of s, for a companion of a made-up version.
func children(s *settings.Settings) []supervise.Child {
	return Children(s, []string{"2026.01.02", "abcdef0"}, "one.example:443,two.example:443")
}

// TestCompanionCommand holds the companion's command line to the one here,
// and its files to those it needs: it runs code that YouTube sends, as the
// user Invidious runs as. The Containerfile loads every module with a copy
// of these options, and nothing compares the two.
func TestCompanionCommand(t *testing.T) {
	t.Parallel()
	got := children(both)[1].Argv
	want := []string{
		"/usr/local/bin/deno", "run", "--cached-only", "--frozen",
		"--allow-import=one.example:443,two.example:443",
		"--allow-net", "--allow-env", "--allow-sys=hostname",
		"--allow-read=/app/companion,/tmp/youtubei.js", "--allow-write=/tmp/youtubei.js",
		"src/main.ts", "--_version_date=2026.01.02", "--_version_commit=abcdef0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the command line is\n%q, want\n%q", got, want)
	}
	files := 0
	for _, arg := range got {
		flag, list, _ := strings.Cut(arg, "=")
		if flag != "--allow-read" && flag != "--allow-write" {
			continue
		}
		for file := range strings.SplitSeq(list, ",") {
			files++
			for _, kept := range []string{"/config/", "/proc/", "/app/invidious/"} {
				allowed := strings.TrimSuffix(file, "/") + "/"
				if strings.HasPrefix(kept, allowed) || strings.HasPrefix(allowed, kept) {
					t.Errorf("%s gives the companion %s", arg, kept)
				}
			}
		}
	}
	if files == 0 {
		t.Error("no list of files, which gives the companion every file")
	}
}

// TestChildren gives each program its own environment and folder, in the
// order they are restarted in, and leaves the image's companion out when
// Invidious uses another.
func TestChildren(t *testing.T) {
	t.Parallel()
	summary := func(s *settings.Settings) string {
		var lines strings.Builder
		for _, c := range children(s) {
			fmt.Fprintln(&lines, c.Name, c.Argv[0], c.Dir, c.Env)
		}
		return lines.String()
	}
	const invidious = "invidious /app/invidious/invidious /app/invidious [INVIDIOUS_A=1]\n"
	if got, want := summary(both), invidious+"companion /usr/local/bin/deno /app/companion [SERVER_B=2]\n"; got != want {
		t.Errorf("the children are\n%s, want\n%s", got, want)
	}
	if got := summary(&settings.Settings{Invidious: both.Invidious}); got != invidious {
		t.Errorf("with another companion, the children are\n%s, want\n%s", got, invidious)
	}
}

// answers is a transport that answers each address with its status, and
// refuses the connection to any other.
type answers map[string]int

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	status, ok := a[r.URL.String()]
	if !ok {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{Status: http.StatusText(status), StatusCode: status, Body: http.NoBody}, nil
}

func TestHealth(t *testing.T) {
	t.Parallel()
	const stats, healthz = "http://127.0.0.1:3000/api/v1/stats", "http://127.0.0.1:8282/healthz"
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	up, down := supervise.State{Up: true, Since: now}, supervise.State{Since: now}
	planned := func(ago time.Duration) supervise.State {
		return supervise.State{Planned: true, Since: now.Add(-ago)}
	}
	serving := answers{stats: http.StatusOK, healthz: http.StatusOK}
	for _, c := range []struct {
		name    string
		states  map[string]supervise.State
		answers answers
		want    []string // what each line begins with
	}{
		{"both answer", map[string]supervise.State{Invidious: up, Companion: up}, serving, nil},
		{"another companion", map[string]supervise.State{Invidious: up}, answers{stats: http.StatusOK}, nil},
		{"the companion is down", map[string]supervise.State{Invidious: up, Companion: down}, serving, []string{"companion: "}},
		{"neither answers", map[string]supervise.State{Invidious: up, Companion: up}, nil, []string{"invidious: ", "companion: "}},
		{"an error page", map[string]supervise.State{Invidious: up, Companion: up}, answers{stats: http.StatusInternalServerError, healthz: http.StatusOK}, []string{"invidious: "}},
		{"a planned restart", map[string]supervise.State{Invidious: planned(2*time.Minute - 1), Companion: up}, answers{healthz: http.StatusOK}, nil},
		{"a long planned restart", map[string]supervise.State{Invidious: planned(2 * time.Minute), Companion: up}, serving, []string{"invidious: "}},
		{"no state", nil, serving, []string{"invidious: "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := Health(context.Background(), &http.Client{Transport: c.answers}, c.states, now)
			if !slices.EqualFunc(got, c.want, func(err error, prefix string) bool { return strings.HasPrefix(err.Error(), prefix) }) {
				t.Errorf("health says %q, want lines that begin with %q", got, c.want)
			}
		})
	}
}
