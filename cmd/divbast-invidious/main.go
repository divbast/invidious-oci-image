// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Command divbast-invidious is the image's PID 1, and its health check.
//
// Usage:
//
//	divbast-invidious serve           run Invidious and its companion, as the ENTRYPOINT does
//	divbast-invidious health          check both, as the HEALTHCHECK does
//	divbast-invidious migrate         run Invidious' own database migrations, once
//	divbast-invidious version         print the image's version
//	divbast-invidious version --pair  print it with the companion's commit
//
// serve wants a volume at /config, and writes a starting config.yml there
// when it holds none. It works out the settings of each program, starts
// both, and starts either one again when it ends, after a wait that grows
// from a second to a minute. When RESTART_INTERVAL is set, and not to 0, it
// restarts Invidious that often, and never the companion. Each program's
// state is in a file under /tmp, for health. A SIGTERM or SIGINT stops both.
// When Invidious is set to use another companion, the image's own does not
// run.
//
// health prints nothing when each program answers, or is in a planned
// restart that began less than 2 minutes ago, and one line for each that
// does not.
//
// The version is Invidious' own, such as 2026.12.14-1ee5530, which the
// build wrote to /app/VERSION. Invidious prints it too, but only once it
// has reached its database.
//
// Exit codes:
//
//	0  stopped as asked, healthy, or the version printed
//	1  serve or migrate could not start, a program had to be killed as it
//	   stopped, health did not hold, or the version could not be read
//	2  the command line is wrong
//
// migrate otherwise exits as Invidious does, or with 128 plus the signal
// that ended it.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/divbast/ci/supervise"
	"github.com/divbast/invidious-oci-image/internal/run"
	"github.com/divbast/invidious-oci-image/internal/settings"
)

const (
	name       = "divbast-invidious"
	configDir  = "/config"
	configFile = configDir + "/config.yml"
	stateFile  = "/tmp/" + name + "/state.json"
	// source is where the source of the image is, which Invidious links to.
	source = "https://github.com/divbast/invidious-oci-image"
	// grace is how long a program has to stop, under the 10 s an engine
	// gives the container.
	grace = 8 * time.Second
)

// What the image's build wrote for this program.
const (
	versionFile       = "/app/VERSION"            // Invidious' version
	companionVersion  = "/app/companion/VERSION"  // the date and the short id of its commit
	companionHosts    = "/app/companion/HOSTS"    // where its modules come from
	companionSettings = "/app/companion/SETTINGS" // the variables it reads
)

// configMount matches the line of /proc/self/mountinfo for a mount at
// configDir: the fifth field is where it is mounted.
var configMount = regexp.MustCompile(`(?m)^(\S+ ){4}` + configDir + ` `)

func main() {
	os.Exit(command(strings.Join(os.Args[1:], " ")))
}

// command runs the command words, and returns the exit code.
func command(words string) int {
	switch words {
	case "serve":
		return serve()
	case "health":
		return health()
	case "migrate":
		return migrate()
	case "version":
		return version(false)
	case "version --pair":
		return version(true)
	}
	fmt.Fprintln(os.Stderr, "usage: "+name+" serve|health|migrate|version [--pair]")
	return 2
}

// serve runs the programs until SIGTERM or SIGINT.
func serve() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	children, interval, err := prepare()
	if err != nil {
		return fail(err)
	}
	states := make(map[string]supervise.State, len(children))
	for i := range children {
		states[children[i].Name] = supervise.State{}
	}
	if err := supervise.WriteState(stateFile, states); err != nil {
		return fail(err)
	}
	supervise.BecomeSubreaper()
	s := supervise.New(children, supervise.Options{
		Name: name, Min: time.Second, Max: time.Minute, ResetAfter: 10 * time.Minute, Grace: grace,
	}, nil)
	s.OnChange(func(child string, state supervise.State) {
		states[child] = state
		if err := supervise.WriteState(stateFile, states); err != nil {
			say(err)
		}
	})
	// Not the companion: it holds the token YouTube gave it in memory alone,
	// and a new one can take many minutes
	go s.RestartEvery(ctx, interval, run.Invidious)
	return s.Run(ctx)
}

// prepare returns the programs to run, and the time between their planned
// restarts, once the volume and the settings are in order.
func prepare() (children []supervise.Child, interval time.Duration, err error) {
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, 0, err
	}
	if !configMount.Match(mounts) {
		return nil, 0, errors.New("no volume is mounted at " + configDir + ", where Invidious keeps its settings: mount one there")
	}
	const readWriteEnter = 0o7
	if err = syscall.Access(configDir, readWriteEnter); err != nil {
		return nil, 0, fmt.Errorf("the volume at %s cannot be written by uid %d, which must own it: %w", configDir, os.Getuid(), err)
	}
	written, err := settings.WriteStarting(configFile, source, rand.Reader)
	if err != nil {
		return nil, 0, err
	}
	if written {
		say("wrote a starting " + configFile)
	}
	built := make(map[string][]string)
	for _, file := range []string{companionSettings, companionVersion, companionHosts} {
		if built[file], err = words(file); err != nil {
			return nil, 0, err
		}
	}
	s, err := settings.Load(os.Environ(), built[companionSettings], configFile, rand.Reader)
	if err != nil {
		return nil, 0, err
	}
	for _, note := range s.Notes {
		say(note)
	}
	return run.Children(&s, built[companionVersion], built[companionHosts][0]), s.RestartInterval, nil
}

// health checks the programs.
func health() int {
	states, err := supervise.ReadState(stateFile)
	if err != nil {
		return fail(err)
	}
	failures := run.Health(context.Background(), http.DefaultClient, states, time.Now())
	for _, failure := range failures {
		fmt.Fprintln(os.Stderr, failure)
	}
	return min(len(failures), 1)
}

// migrate runs Invidious' migrations with the settings serve would give it.
func migrate() int {
	children, _, err := prepare()
	if err != nil {
		return fail(err)
	}
	invidious := children[0]
	if err = os.Chdir(invidious.Dir); err != nil {
		return fail(err)
	}
	code, err := supervise.Run(context.Background(), &supervise.Program{
		Name: invidious.Name, Argv: append(invidious.Argv, "--migrate"), Env: invidious.Env,
		StopSignal: syscall.SIGTERM, StopBound: grace,
	})
	if err != nil {
		say(err)
	}
	return code
}

// version prints the image's version, and with pair the companion's commit
// after it, as in the tag that names both.
func version(pair bool) int {
	invidious, err := words(versionFile)
	if err != nil {
		return fail(err)
	}
	if !pair {
		fmt.Println(invidious[0])
		return 0
	}
	companion, err := words(companionVersion)
	if err != nil {
		return fail(err)
	}
	fmt.Println(invidious[0] + "-companion." + companion[1])
	return 0
}

// words returns the words in a file of the image's own.
func words(file string) ([]string, error) {
	text, err := os.ReadFile(file) //nolint:gosec // G304: one of the image's own files
	return strings.Fields(string(text)), err
}

// fail says err, and returns the exit code for it.
func fail(err error) int {
	say(err)
	return 1
}

// say writes one line of this program's own.
func say(line any) {
	fmt.Fprintf(os.Stderr, name+": %v\n", line)
}
