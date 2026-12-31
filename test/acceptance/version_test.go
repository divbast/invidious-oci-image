// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/divbast/ci/harness"
)

// binary is the image's own command.
const binary = "/usr/local/bin/divbast-invidious"

// versionLines are what version prints, and with --pair: the day of
// Invidious' commit and the commit's short id, then the companion's commit,
// alone on a line. The build has already checked the version against the one
// Invidious was compiled with.
var versionLines = map[string]*regexp.Regexp{
	"version":        regexp.MustCompile(`\A\d{4}\.\d\d\.\d\d-[0-9a-f]{7,40}\n\z`),
	"version --pair": regexp.MustCompile(`\A\d{4}\.\d\d\.\d\d-[0-9a-f]{7,40}-companion\.[0-9a-f]{7}\n\z`),
}

// TestVersion runs both exactly as divbast/ci's app-publish runs the
// commands that tag the image: no network, a read-only root with
// no tmpfs, no capability, no new privileges, and uid 65532. The command
// line is ci's own, so it runs as written rather than through the harness,
// which would add the contract's tmpfs; --rm removes it.
func TestVersion(t *testing.T) {
	t.Parallel()
	e := underTest(t)
	for command, line := range versionLines {
		args := slices.Concat([]string{
			"run", "--rm", "--pull", "never", "--network", "none",
			"--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", "65532:65532",
			"--entrypoint", binary, os.Getenv("IMAGE"),
		}, strings.Fields(command))
		cmd := exec.CommandContext(t.Context(), e.Name(), args...) //nolint:gosec // G204: the engine ENGINE names, and the image IMAGE names
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s: %v; stderr %q", command, err, stderr.String())
		}
		harness.NewChecks(t).True(command+" prints one line of its form",
			line.MatchString(stdout.String()), fmt.Sprintf("it printed %q", stdout.String()))
	}
}
