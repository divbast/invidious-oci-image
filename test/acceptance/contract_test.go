// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"slices"
	"testing"
	"time"

	"github.com/divbast/ci/contract"
	"github.com/divbast/ci/harness"
)

// healthCmd is the image's health check.
var healthCmd = []string{binary, "health"}

// TestContract runs divbast's confinement contract against the image, with
// its database beside it. 8282 is the companion's port. The contract sees
// that it is open, not at which address: TestCompanion asks from outside.
func TestContract(t *testing.T) {
	t.Parallel()
	e := underTest(t)
	database := postgres(t, e)
	contract.Run(t, &contract.Config{
		AppPort:       3000,
		HealthPath:    "/api/v1/stats",
		ExtraTCPPorts: []int{8282},
		TmpfsSize:     tmpfsSize,
		PID1:          []string{binary, "serve"},
		Exec:          []string{binary, "version"},
		HealthCmd:     healthCmd,
		Healthcheck: contract.Healthcheck{
			Test:        slices.Concat([]string{"CMD"}, healthCmd),
			Interval:    30 * time.Second,
			Timeout:     10 * time.Second,
			StartPeriod: 60 * time.Second,
			Retries:     3,
		},
		Env: map[string]string{"INVIDIOUS_DATABASE_URL": databaseURL("invidious")},
		Mounts: func(testing.TB) []harness.Mount {
			return []harness.Mount{{Source: volume(t, e), Target: configDir, Volume: true}}
		},
		Helpers: []contract.Helper{database},
		// Invidious may answer before the companion does
		Ready: healthy,
	})
}
