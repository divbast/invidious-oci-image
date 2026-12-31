// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/divbast/ci/harness"
)

// guarded names the variable that holds the engine's path for [guard]. A
// process that has it is not the suite, but its guard.
const guarded = "ACCEPTANCE_GUARDED_ENGINE"

// TestGuard sees that the harness's commands pass through [guard]. The run
// it refuses would have no way out, should the guard ever be missing.
func TestGuard(t *testing.T) {
	t.Parallel()
	e := underTest(t)
	spec := onVolume(t, e, nil)
	spec.Extra = []string{"--network", "none"}
	_, err := e.Start(t.Context(), t, spec)
	harness.Contains(t, "a second network is refused", "the image under test is given the networks", fmt.Sprint(err))
}

// guardEngine puts this program in the engine's place on PATH, in dir, so
// that every command of the engine passes through [guard], whether a test,
// ci's harness or its contract gives it.
func guardEngine(name, dir string) error {
	engine, err := exec.LookPath(name)
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	return errors.Join(
		os.Symlink(self, filepath.Join(dir, name)),
		os.Setenv(guarded, engine),
		os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH")),
	)
}

// guard becomes engine with args, unless that could give the image under
// test a way out: its companion asks YouTube as soon as it has one. It
// returns only when it refuses, or cannot run the engine.
func guard(engine string, args []string) error {
	if len(args) > 1 && args[0] == "network" && args[1] == "connect" {
		return errors.New("no container here joins a second network")
	}
	image := slices.Index(args, os.Getenv("IMAGE"))
	if image > 0 && !slices.Contains([]string{"image", "pull", "save"}, args[0]) { // which start nothing
		var networks []string
		for i, arg := range args[:image] {
			if name, value, joined := strings.Cut(arg, "="); name == "--network" || name == "--net" {
				if !joined {
					value = args[i+1]
				}
				networks = append(networks, value)
			}
		}
		if len(networks) != 1 {
			return fmt.Errorf("the image under test is given the networks %q, and must have one with no way out to YouTube", networks)
		}
		if networks[0] != "none" {
			out, err := exec.Command(engine, "network", "inspect", "--format", "{{.Internal}}", networks[0]).Output() //nolint:gosec,noctx // G204: the engine itself; and the suite ends this process with its command
			if err != nil {
				return fmt.Errorf("whether the network %q has a way out, to YouTube, is unknown: %w", networks[0], err)
			}
			if strings.TrimSpace(string(out)) != "true" {
				return fmt.Errorf("the network %q is not internal, so it has a way out, to YouTube", networks[0])
			}
		}
	}
	return syscall.Exec(engine, slices.Concat([]string{engine}, args), os.Environ()) //nolint:gosec // G204: the engine, as the suite called it
}
