// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package acceptance runs the acceptance suite against the image IMAGE
// names, under the engine ENGINE names, docker unless it says podman. With
// IMAGE unset there is nothing to test, and every test skips.
package acceptance

import (
	"context"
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

// TestMain removes every container, network and volume a run that died
// left behind, before any test starts its own, and the probe volumes this
// run made once the tests are done. Without an image there is nothing to
// sweep for, and no engine is asked.
func TestMain(m *testing.M) {
	if os.Getenv("IMAGE") == "" {
		os.Exit(m.Run())
	}
	if err := sweep(); err != nil {
		fmt.Fprintln(os.Stderr, "acceptance:", err)
		os.Exit(1)
	}
	code := m.Run()
	if err := removeProbeVolumes(); err != nil {
		fmt.Fprintln(os.Stderr, "acceptance:", err)
		code = max(code, 1)
	}
	os.Exit(code)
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
// unset. The image itself comes from [closed] alone.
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

// closed returns spec with the image under test in it, once it has seen
// that spec's network has no way out. The companion asks YouTube as soon as
// it starts with one, so nothing else here names the image: a spec that did
// not pass through closed has none, and does not start.
func closed(t *testing.T, e harness.Engine, spec *harness.RunSpec) *harness.RunSpec {
	t.Helper()
	if spec.Network != "none" {
		out, err := exec.CommandContext(t.Context(), e.Name(), "network", "inspect", "--format", "{{.Internal}}", spec.Network).Output() //nolint:gosec // G204: the engine ENGINE names, and a network of the suite's own
		if err != nil || strings.TrimSpace(string(out)) != "true" {
			t.Fatalf("the network %q may have a way out, to YouTube: internal is %q: %v", spec.Network, out, err)
		}
	}
	spec.Image = os.Getenv("IMAGE")
	return spec
}
