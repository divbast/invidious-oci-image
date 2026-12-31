// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package run says how PID 1 runs the image's two programs, and whether
// they are healthy.
package run

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/divbast/ci/supervise"
	"github.com/divbast/invidious-oci-image/internal/settings"
)

// The programs' names, in PID 1's log, its state and health's lines.
const (
	Invidious = "invidious"
	Companion = "companion"
)

// Where each program says that it serves. Neither answer needs YouTube or
// the database.
const (
	invidiousURL = "http://127.0.0.1:3000/api/v1/stats"
	companionURL = "http://127.0.0.1:8282/healthz"
)

const (
	// askEvery is how often a program that is starting or stopping is asked.
	askEvery = time.Second
	// askWithin bounds health's request to one program. Both together stay
	// under the HEALTHCHECK's timeout.
	askWithin = 4 * time.Second
	// plannedWithin is how long a planned restart may take, and count as
	// healthy: from the stop until the new process starts. One that has
	// started and does not answer yet is not healthy.
	plannedWithin = 2 * time.Minute
)

// Children are the programs to run with s, in the order a planned restart
// takes them: Invidious, then the image's own companion, unless Invidious
// uses another. version is the date and the commit of the companion, and
// hosts are those its modules come from, both as its build wrote them.
//
// The companion runs with the options upstream compiles it with, but for
// the files. Upstream's may read every file, in a container of its own.
// Here it may read its own folder and its cache, since the code YouTube has
// it run could otherwise read Invidious' settings in /config. And its cache
// is in /tmp, the one place to write to. The build loads every module with
// a copy of these options: change both together.
func Children(s *settings.Settings, version []string, hosts string) []supervise.Child {
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	invidious := supervise.Child{
		Name:   Invidious,
		Argv:   []string{"/app/invidious/invidious"},
		Env:    s.Invidious,
		Dir:    "/app/invidious",
		Serves: supervise.Answers(client, invidiousURL, askEvery),
	}
	if s.Companion == nil {
		return []supervise.Child{invidious}
	}
	return []supervise.Child{invidious, {
		Name: Companion,
		Argv: []string{
			"/usr/local/bin/deno", "run", "--cached-only", "--frozen", "--allow-import=" + hosts,
			"--allow-net", "--allow-env", "--allow-sys=hostname",
			"--allow-read=/app/companion,/tmp/youtubei.js", "--allow-write=/tmp/youtubei.js",
			"src/main.ts", "--_version_date=" + version[0], "--_version_commit=" + version[1],
		},
		Env:    s.Companion,
		Dir:    "/app/companion",
		Serves: supervise.Answers(client, companionURL, askEvery),
	}}
}

// Health returns an error for each program that is not healthy, by the
// states PID 1 keeps of those it runs. One is healthy when it is up and
// answers client, or is in a planned restart that has not taken too long.
func Health(ctx context.Context, client *http.Client, states map[string]supervise.State, now time.Time) []error {
	var failures []error
	for _, program := range []struct{ name, url string }{{Invidious, invidiousURL}, {Companion, companionURL}} {
		state, runs := states[program.name]
		if !runs && program.name == Companion {
			continue // Invidious uses another
		}
		if err := check(ctx, client, program.url, state, now); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", program.name, err))
		}
	}
	return failures
}

// check returns why the program that serves url, and is in state, is not
// healthy.
func check(ctx context.Context, client *http.Client, url string, state supervise.State, now time.Time) error {
	switch took := now.Sub(state.Since); {
	case state.Planned && took < plannedWithin:
		return nil
	case state.Planned:
		return fmt.Errorf("its planned restart has taken %s", took.Round(time.Second))
	case !state.Up:
		return errors.New("it is not running")
	}
	ctx, cancel := context.WithTimeout(ctx, askWithin)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close() // only the status matters
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answers %s", url, resp.Status)
	}
	return nil
}
