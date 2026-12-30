// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/divbast/ci/harness"
)

// binary is the image's own command.
const binary = "/usr/local/bin/divbast-invidious"

// versionLine is the version alone on its line: the day of Invidious'
// commit, and the commit's short id. The build has already checked it
// against the one Invidious was compiled with.
var versionLine = regexp.MustCompile(`\A\d{4}\.\d\d\.\d\d-[0-9a-f]{7,40}\n\z`)

// TestVersion runs version exactly as divbast/ci's app-publish runs the
// version-command, which tags the image: no network, a read-only root with
// no tmpfs, no capability, no new privileges, and uid 65532. The command
// line is ci's own, so it runs as written rather than through the harness,
// which would add the contract's tmpfs; --rm removes it.
func TestVersion(t *testing.T) {
	t.Parallel()
	e, image := underTest(t)
	cmd := exec.CommandContext(t.Context(), e.Name(), //nolint:gosec // G204: the engine ENGINE names, and the image IMAGE names
		"run", "--rm", "--pull", "never", "--network", "none",
		"--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", "65532:65532",
		"--entrypoint", binary, image, "version")
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("version: %v; stderr %q", err, stderr.String())
	}
	harness.NewChecks(t).True("version prints a date and a short commit, alone",
		versionLine.MatchString(stdout.String()), fmt.Sprintf("it printed %q", stdout.String()))
}
