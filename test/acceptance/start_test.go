// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/divbast/ci/harness"
)

const (
	// configDir is where the image wants its volume.
	configDir = "/config"
	// tmpfsSize is /tmp's size, which the companion's cache needs: the
	// Containerfile says why, beside its HEALTHCHECK.
	tmpfsSize = "256m"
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
func onVolume(t *testing.T, e harness.Engine, more map[string]string) *harness.RunSpec {
	t.Helper()
	env := maps.Clone(noDatabase)
	maps.Copy(env, more)
	return &harness.RunSpec{
		Image:   os.Getenv("IMAGE"),
		Network: "none",
		Confine: harness.Contract(tmpfsSize),
		Env:     env,
		Mounts:  []harness.Mount{{Source: volume(t, e), Target: configDir, Volume: true}},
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

// until waits until try returns nil, for as long as c runs. When it gives
// up, it says why try last failed, not that the end of the wait cut it short.
func until(ctx context.Context, c *harness.Container, try func(context.Context) error) error {
	var last error
	return harness.Poll(ctx, within, every, func(ctx context.Context) error {
		now, err := c.Inspect(ctx)
		if err == nil {
			if !now.State.Running {
				return fmt.Errorf("the container stopped, with exit status %d", now.State.ExitCode)
			}
			err = try(ctx)
		}
		if err == nil || last == nil || ctx.Err() == nil {
			last = err
		}
		return harness.NotYet(last)
	})
}

// waitFor is until, and ends t when that fails.
func waitFor(t *testing.T, c *harness.Container, try func(context.Context) error) {
	t.Helper()
	if err := until(t.Context(), c, try); err != nil {
		t.Fatal(harness.WithLog(t.Context(), c, err))
	}
}

// unhealthy returns nil once c's health check fails with one line, for
// program, and so with none for the other one.
func unhealthy(ctx context.Context, c *harness.Container, program string) error {
	res, err := c.Exec(ctx, nil, healthCmd...)
	if err != nil {
		return err
	}
	said := string(res.Stderr)
	if res.Code != 1 || !strings.HasPrefix(said, program+": ") || strings.Count(said, "\n") != 1 {
		return fmt.Errorf("health exited %d and said %q, want 1 and one line for %s", res.Code, said, program)
	}
	return nil
}

// waitUnhealthy waits until only Invidious is down in c.
func waitUnhealthy(t *testing.T, c *harness.Container) {
	t.Helper()
	waitFor(t, c, func(ctx context.Context) error { return unhealthy(ctx, c, "invidious") })
}

// health runs c's health check, which must pass.
func health(ctx context.Context, c *harness.Container) error {
	res, err := c.Exec(ctx, nil, healthCmd...)
	if err == nil && res.Code != 0 {
		err = fmt.Errorf("health exited %d and said %q", res.Code, res.Stderr)
	}
	return err
}

// healthy waits until c's health check passes.
func healthy(ctx context.Context, c *harness.Container) error {
	return until(ctx, c, func(ctx context.Context) error { return health(ctx, c) })
}

// stop stops c, and checks that PID 1 exits 0, as it does when it had to
// kill neither program.
func stop(t *testing.T, e harness.Engine, c *harness.Container) {
	t.Helper()
	// More time than PID 1 takes before it kills a program, so that the
	// engine never does it first
	if out, err := exec.CommandContext(t.Context(), e.Name(), "stop", "-t", "60", c.ID).CombinedOutput(); err != nil { //nolint:gosec // G204: the engine and the container are the harness's own
		t.Fatalf("stop: %v: %s", err, out)
	}
	code, err := c.WaitExit(t.Context(), within)
	harness.NewChecks(t).True("a stop exits 0", err == nil && code == 0, fmt.Sprintf("status %d: %v", code, err))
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
// while the companion serves, and tries to get its token. PID 1's lines hold no secret, and a stop ends
// both programs before any has to be killed, or PID 1 would exit 1.
func TestNoDatabase(t *testing.T) {
	t.Parallel()
	e := underTest(t)
	spec := onVolume(t, e, nil)
	spec.Probe = &harness.ProbeSpec{}
	c := start(t, e, spec)
	probe, err := harness.AttachProbe(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	checks := harness.NewChecks(t)
	companion, err := probe.WaitHTTP(t.Context(), "http://127.0.0.1:8282/healthz", within)
	checks.True("the companion answers", err == nil && companion.Status == http.StatusOK, fmt.Sprintf("status %d: %v", companion.Status, err))
	waitUnhealthy(t, c)

	// Without a token, YouTube gives no video. What makes it runs in a
	// worker of the companion's, which gets as far as its first request
	// here. Upstream lets it read every file, and this image does not, so
	// Deno may refuse it something that works for upstream
	var log string
	waitFor(t, c, func(ctx context.Context) (err error) {
		log, err = c.Logs(ctx)
		if err == nil && !strings.Contains(log, "www.youtube.com") && !strings.Contains(log, "NotCapable") {
			err = errors.New("the companion has not asked www.youtube.com for anything, nor has Deno refused it")
		}
		return err
	})
	harness.Lacks(t, "Deno refuses the companion nothing", "NotCapable", log)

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

	stop(t, e, c)
}

// TestAnotherCompanion has Invidious use a companion elsewhere: PID 1 says
// that the image's own does not run, and health does not ask for it. That
// it is not started is run.Children's part, and has its test there.
func TestAnotherCompanion(t *testing.T) {
	t.Parallel()
	e := underTest(t)
	c := start(t, e, onVolume(t, e, map[string]string{
		"INVIDIOUS_INVIDIOUS_COMPANION": `[{private_url: "http://companion.example:8282/companion"}]`,
	}))
	waitUnhealthy(t, c)
	harness.LogContains(t, c, "PID 1 says that the image's own companion does not run", "divbast-invidious: INVIDIOUS_INVIDIOUS_COMPANION says")
}

// TestRefusals starts the image in ways it does not run in.
func TestRefusals(t *testing.T) {
	t.Parallel()
	e := underTest(t)
	noVolume := onVolume(t, e, nil)
	noVolume.Mounts = nil
	harness.Refuses(t, e, noVolume, 1, "no volume", "divbast-invidious: no volume is mounted at /config")
	readOnly := onVolume(t, e, nil)
	readOnly.Mounts[0].ReadOnly = true
	harness.Refuses(t, e, readOnly, 1, "a read-only volume", "divbast-invidious: the volume at /config cannot be written by uid 65532")
	harness.Refuses(t, e, onVolume(t, e, map[string]string{"PORT": secret}), 1, "a setting the image sets", "divbast-invidious: PORT cannot be set: ")
}
