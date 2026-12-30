// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

module github.com/divbast/invidious-oci-image

go 1.27.4

// PID 1 is to be built on ci's package supervise, which comes from the
// checkout of divbast/ci that just setup makes at the commit the workflows
// pin
replace github.com/divbast/ci => ./.ci
