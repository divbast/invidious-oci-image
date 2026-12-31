// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/divbast/ci/contract"
	"github.com/divbast/ci/harness"
)

// postgresLine is the line of testdata/images.Dockerfile that names the
// database's image.
var postgresLine = regexp.MustCompile(`(?m)^FROM (\S+) AS postgres$`)

// databaseURL is where Invidious finds the database name.
func databaseURL(name string) string {
	return "postgres://invidious:" + secret + "@db:5432/" + name
}

// postgres is PostgreSQL, with testdata/init as its init files, which make
// Invidious' role and its database.
func postgres(t *testing.T, e harness.Engine) contract.Helper {
	t.Helper()
	images, err := os.ReadFile("testdata/images.Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	image := postgresLine.FindSubmatch(images)
	if image == nil {
		t.Fatal("testdata/images.Dockerfile names no image for postgres")
	}
	return contract.Helper{
		Name:      "db",
		Image:     string(image[1]),
		Env:       map[string]string{"POSTGRES_PASSWORD": secret},
		TmpfsSize: "16m",
		Mounts: func(testing.TB) []harness.Mount {
			init, err := filepath.Abs("testdata/init")
			if err != nil {
				t.Fatal(err)
			}
			return []harness.Mount{
				{Source: volume(t, e), Target: "/var/lib/postgresql", Volume: true},
				{Source: init, Target: "/docker-entrypoint-initdb.d", ReadOnly: true},
				{Source: folder(t, "invidious_password", secret+"\n"), Target: "/run/secrets", ReadOnly: true},
			}
		},
		Ready: func(ctx context.Context, c *harness.Container) error {
			return until(ctx, c, func(ctx context.Context) error {
				res, err := c.Exec(ctx, nil, "/usr/local/bin/divbast-postgres", "health")
				if err == nil && res.Code != 0 {
					err = fmt.Errorf("PostgreSQL's health check says %q", res.Stderr)
				}
				return err
			})
		},
	}
}

// folder makes a folder of the host's with one file in it, which every
// user may write.
func folder(t *testing.T, name, text string) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]os.FileMode{dir: 0o777, file: 0o666} { // past the umask
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// volume makes a volume, which t's end removes.
func volume(t *testing.T, e harness.Engine) string {
	t.Helper()
	name, err := e.Volume(t.Context(), t, "")
	if err != nil {
		t.Fatal(err)
	}
	return name
}

// server is a PostgreSQL server on a network with no way out.
type server struct {
	*harness.Container
	engine  harness.Engine
	network string
}

// startServer starts postgres.
func startServer(t *testing.T, e harness.Engine) *server {
	t.Helper()
	network, err := e.Network(t.Context(), t, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	h := postgres(t, e)
	c, err := e.Start(t.Context(), t, &harness.RunSpec{
		Image: h.Image, Network: network, Confine: harness.Contract(h.TmpfsSize), Env: h.Env, Mounts: h.Mounts(t),
		Extra: []string{"--network-alias", h.Name}, Probe: &harness.ProbeSpec{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Ready(t.Context(), c); err != nil {
		t.Fatal(harness.WithLog(t.Context(), c, err))
	}
	return &server{Container: c, engine: e, network: network}
}

// query runs sql in database, as the superuser, and returns what it answers.
func (s *server) query(t *testing.T, database, sql string) string {
	t.Helper()
	res, err := s.Exec(t.Context(), nil, "psql", "-X", "-At", "-v", "ON_ERROR_STOP=1", "-c", sql,
		"user=postgres password="+secret+" dbname="+database)
	if err != nil {
		t.Fatal(err)
	}
	if res.Code != 0 {
		t.Fatalf("psql exited %d on %q: %s", res.Code, sql, res.Stderr)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// database makes an empty database that Invidious' role owns, and returns
// its address.
func (s *server) database(t *testing.T, name string) string {
	t.Helper()
	s.query(t, "postgres", "CREATE DATABASE "+name+" OWNER invidious")
	return databaseURL(name)
}

// tables counts Invidious' tables in database. One that upstream adds is
// not missed here.
func (s *server) tables(t *testing.T, database string) string {
	t.Helper()
	return s.query(t, database, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename IN
		('channels', 'channel_videos', 'nonces', 'playlists', 'playlist_videos', 'session_ids', 'users', 'videos')`)
}
