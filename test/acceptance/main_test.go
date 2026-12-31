// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package acceptance runs the acceptance suite against the image IMAGE
// names, under the engine ENGINE names, docker unless it says podman. With
// IMAGE unset there is nothing to test, and every test skips.
package acceptance

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/divbast/ci/harness"
)

// sweepWithin bounds the sweep of what an earlier run left behind.
const sweepWithin = 2 * time.Minute

// runWithin bounds the whole run. ci ends its job after 45 minutes, with no
// word of what hung.
const runWithin = 30 * time.Minute

// TestMain removes every container, network and volume a run that died
// left behind, before any test starts its own, and the probe volumes this
// run made once the tests are done. Without an image there is nothing to
// sweep for, and no engine is asked.
//
// Run as the engine, by the name [guardEngine] gives it, it is [guard].
func TestMain(m *testing.M) {
	if engine := os.Getenv(guarded); engine != "" {
		fail(guard(engine, os.Args[1:]))
	}
	if os.Getenv("IMAGE") == "" {
		os.Exit(m.Run())
	}
	if err := sweep(); err != nil {
		fail(err)
	}
	dir, err := os.MkdirTemp("", "guard")
	if err != nil {
		fail(err)
	}
	e, err := harness.EngineFromEnv()
	if err != nil {
		fail(err)
	}
	if err = guardEngine(e.Name(), dir); err != nil {
		fail(err)
	}
	flag.Parse()
	if err = flag.Set("test.timeout", runWithin.String()); err != nil {
		fail(err)
	}
	time.AfterFunc(runWithin-time.Minute, func() { logAll(e.Name()) })
	code := m.Run()
	_ = os.RemoveAll(dir)
	if err := removeProbeVolumes(); err != nil {
		fmt.Fprintln(os.Stderr, "acceptance:", err)
		code = max(code, 1)
	}
	os.Exit(code)
}

// fail says why the suite cannot run, and ends it.
func fail(err error) {
	fmt.Fprintln(os.Stderr, "acceptance:", err)
	os.Exit(1)
}

// logAll prints the log of every container of the image that still is
// there, since a test that is ended by the run's limit prints none.
func logAll(engine string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ids, err := exec.CommandContext(ctx, engine, "ps", "-aq", "--filter", "ancestor="+os.Getenv("IMAGE")).Output() //nolint:gosec // G204: the engine ENGINE names, and the image IMAGE names
	fmt.Fprintln(os.Stderr, "acceptance: the run takes too long; the logs of what still runs:", err)
	for id := range strings.FieldsSeq(string(ids)) {
		log, err := exec.CommandContext(ctx, engine, "logs", id).CombinedOutput() //nolint:gosec // G204: the same engine, and what it listed
		fmt.Fprintf(os.Stderr, "container %s: %v\n%s\n", id, err, log)
	}
}

// removeProbeVolumes is [harness.Engine.RemoveProbeVolumes] under the
// engine $ENGINE names.
func removeProbeVolumes() error {
	e, err := harness.EngineFromEnv()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), sweepWithin)
	defer cancel()
	return e.RemoveProbeVolumes(ctx)
}

// sweep is [harness.Engine.Sweep] under the engine $ENGINE names.
func sweep() error {
	e, err := harness.EngineFromEnv()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), sweepWithin)
	defer cancel()
	if err := e.Sweep(ctx); err != nil {
		return fmt.Errorf("removing what an earlier run left behind: %w", err)
	}
	return nil
}

// underTest returns the engine $ENGINE names, and skips t when IMAGE is
// unset.
func underTest(t *testing.T) harness.Engine {
	t.Helper()
	if os.Getenv("IMAGE") == "" {
		t.Skip("IMAGE is unset, so there is no image to test: just acceptance sets it, and ENGINE, to the image just build wrote")
	}
	e, err := harness.EngineFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	return e
}
