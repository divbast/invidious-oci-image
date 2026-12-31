// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/divbast/ci/harness"
)

const (
	// configDir is where the image wants its volume.
	configDir = "/config"
	// tmpfsSize is /tmp's size.
	tmpfsSize = "64m"
	// within bounds each wait for something that takes a few seconds on an
	// idle machine, such as a start of the companion.
	within = 5 * time.Minute
	// every is how often a wait looks.
	every = 200 * time.Millisecond
	// secret is in every secret the suite sets, and is itself a key for
	// the companion, which must be 16 letters and digits.
	secret = "Zq9secretZq9secr" //nolint:gosec // G101: made up, for the suite alone
)

// noDatabase are settings with a database that never answers.
var noDatabase = map[string]string{
	"INVIDIOUS_DATABASE_URL":            "postgres://invidious:" + secret + "@127.0.0.1:1/invidious",
	"INVIDIOUS_INVIDIOUS_COMPANION_KEY": secret,
}

// onVolume is a run of the image under the contract, with no network, a new
// volume at /config, and more beside the settings of noDatabase.
func onVolume(t *testing.T, e harness.Engine, image string, more map[string]string) *harness.RunSpec {
	t.Helper()
	volume, err := e.Volume(t.Context(), t, "")
	if err != nil {
		t.Fatal(err)
	}
	env := maps.Clone(noDatabase)
	maps.Copy(env, more)
	return &harness.RunSpec{
		Image:   image,
		Network: "none",
		Confine: harness.Contract(tmpfsSize),
		Env:     env,
		Mounts:  []harness.Mount{{Source: volume, Target: configDir, Volume: true}},
	}
}

// start starts spec, and does not wait for what comes of it.
func start(t *testing.T, e harness.Engine, spec *harness.RunSpec) *harness.Container {
	t.Helper()
	c, err := e.Start(t.Context(), t, spec)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// waitFor waits until try returns nil, for as long as c runs.
func waitFor(t *testing.T, c *harness.Container, try func(context.Context) error) {
	t.Helper()
	err := harness.Poll(t.Context(), within, every, func(ctx context.Context) error {
		now, err := c.Inspect(ctx)
		if err != nil {
			return err
		}
		if !now.State.Running {
			return fmt.Errorf("the container stopped, with exit status %d", now.State.ExitCode)
		}
		return harness.NotYet(try(ctx))
	})
	if err != nil {
		t.Fatal(harness.WithLog(t.Context(), c, err))
	}
}

// waitHealth waits until c's health check fails with one line, for
// Invidious, and so with none for the companion.
func waitHealth(t *testing.T, c *harness.Container) {
	t.Helper()
	waitFor(t, c, func(ctx context.Context) error {
		res, err := c.Exec(ctx, nil, binary, "health")
		if err != nil {
			return err
		}
		said := string(res.Stderr)
		if res.Code != 1 || !strings.HasPrefix(said, "invidious: ") || strings.Count(said, "\n") != 1 {
			return fmt.Errorf("health exited %d and said %q, want 1 and one line for Invidious", res.Code, said)
		}
		return nil
	})
}

// ownLines returns the lines PID 1 itself wrote to c's log.
func ownLines(ctx context.Context, c *harness.Container) (string, error) {
	log, err := c.Logs(ctx)
	var own strings.Builder
	for line := range strings.Lines(log) {
		if strings.HasPrefix(line, "divbast-invidious: ") {
			own.WriteString(line)
		}
	}
	return own.String(), err
}

// TestNoDatabase runs the image with a database that never answers.
// Invidious ends and is started again, more than once, and health names it,
// while the companion serves. PID 1's lines hold no secret, and a stop ends
// both programs before any has to be killed, or PID 1 would exit 1.
func TestNoDatabase(t *testing.T) {
	t.Parallel()
	e, image := underTest(t)
	spec := onVolume(t, e, image, nil)
	spec.Probe = &harness.ProbeSpec{}
	c := start(t, e, spec)
	probe, err := harness.AttachProbe(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	checks := harness.NewChecks(t)
	companion, err := probe.WaitHTTP(t.Context(), "http://127.0.0.1:8282/healthz", within)
	checks.True("the companion answers", err == nil && companion.Status == http.StatusOK, fmt.Sprintf("status %d: %v", companion.Status, err))
	waitHealth(t, c)

	var own string
	waitFor(t, c, func(ctx context.Context) (err error) {
		own, err = ownLines(ctx, c)
		if err == nil && strings.Count(own, "invidious exited with status 1; starting it again in ") < 2 {
			err = errors.New("Invidious has not ended twice")
		}
		return err
	})
	harness.Contains(t, "PID 1 says it wrote the config file", "wrote a starting /config/config.yml", own)
	harness.Lacks(t, "PID 1's own lines hold no secret", secret, own)

	// More time than PID 1 takes before it kills a program, so that the
	// engine never does it first
	if out, serr := exec.CommandContext(t.Context(), e.Name(), "stop", "-t", "60", c.ID).CombinedOutput(); serr != nil { //nolint:gosec // G204: the engine and the container are the harness's own
		t.Fatalf("stop: %v: %s", serr, out)
	}
	code, err := c.WaitExit(t.Context(), within)
	checks.True("a stop exits 0", err == nil && code == 0, fmt.Sprintf("status %d: %v", code, err))
}

// TestAnotherCompanion has Invidious use a companion elsewhere: PID 1 says
// that the image's own does not run, and health does not ask for it. That
// it is not started is run.Children's part, and has its test there.
func TestAnotherCompanion(t *testing.T) {
	t.Parallel()
	e, image := underTest(t)
	c := start(t, e, onVolume(t, e, image, map[string]string{
		"INVIDIOUS_INVIDIOUS_COMPANION": `[{private_url: "http://companion.example:8282/companion"}]`,
	}))
	waitHealth(t, c)
	harness.LogContains(t, c, "PID 1 says that the image's own companion does not run", "divbast-invidious: INVIDIOUS_INVIDIOUS_COMPANION says")
}

// TestRefusals starts the image in ways it does not run in.
func TestRefusals(t *testing.T) {
	t.Parallel()
	e, image := underTest(t)
	noVolume := onVolume(t, e, image, nil)
	noVolume.Mounts = nil
	harness.Refuses(t, e, noVolume, 1, "no volume", "divbast-invidious: no volume is mounted at /config")
	readOnly := onVolume(t, e, image, nil)
	readOnly.Mounts[0].ReadOnly = true
	harness.Refuses(t, e, readOnly, 1, "a read-only volume", "divbast-invidious: the volume at /config cannot be written by uid 65532")
	harness.Refuses(t, e, onVolume(t, e, image, map[string]string{"PORT": secret}), 1, "a setting the image sets", "divbast-invidious: PORT cannot be set: ")
}

// TestMigrate has migrate start Invidious with the settings PID 1 gives it,
// and end as Invidious does. Without a database Invidious stops before it
// looks at its arguments, so this does not show that a migration runs.
func TestMigrate(t *testing.T) {
	t.Parallel()
	e, image := underTest(t)
	spec := onVolume(t, e, image, nil)
	spec.Entrypoint = []string{binary, "migrate"}
	harness.Refuses(t, e, spec, 1, "no database", "Check your 'config.yml' database settings or PostgreSQL settings.")
}
