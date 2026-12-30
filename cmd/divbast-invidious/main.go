// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Command divbast-invidious is the image's own command.
//
// Usage:
//
//	divbast-invidious version  print the image's version
//
// The version is Invidious' own, such as 2026.12.14-1ee5530, which the
// build wrote to /app/VERSION. Invidious prints it too, but only once it
// has reached its database.
//
// Exit codes:
//
//	0  the version printed
//	1  the version could not be read
//	2  the command line is wrong
package main

import (
	"fmt"
	"os"
)

// versionFile holds the version, on one line.
const versionFile = "/app/VERSION"

func main() {
	if len(os.Args) != 2 || os.Args[1] != "version" {
		fmt.Fprintln(os.Stderr, "usage: divbast-invidious version")
		os.Exit(2)
	}
	version, err := os.ReadFile(versionFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "divbast-invidious: the version could not be read:", err)
		os.Exit(1)
	}
	fmt.Print(string(version))
}
