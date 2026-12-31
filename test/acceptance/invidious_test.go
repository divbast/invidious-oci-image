// SPDX-License-Identifier: AGPL-3.0-only
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package acceptance

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image"
	"image/png"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/divbast/ci/harness"
)

const (
	// site is where Invidious serves, inside its container, and companion
	// where the image's own companion does.
	site      = "http://127.0.0.1:3000"
	companion = "http://127.0.0.1:8282"
	// deno is the companion's program, which runs the suite's scripts too:
	// the image has nothing else that can.
	deno = "/usr/local/bin/deno"
	// video is the id of a video, which nothing here finds.
	video = "aqz-KE-bpKQ"
)

// beside is a run of the image under the contract, on s's network, with env
// and with volume, or a folder of the host's, at /config.
func (s *server) beside(volume string, env map[string]string) *harness.RunSpec {
	return &harness.RunSpec{
		Image:   os.Getenv("IMAGE"),
		Network: s.network,
		Confine: harness.Contract(tmpfsSize),
		Env:     env,
		Mounts:  []harness.Mount{{Source: volume, Target: configDir, Volume: !filepath.IsAbs(volume)}},
	}
}

// startHealthy starts spec, and returns once both programs answer.
func startHealthy(t *testing.T, e harness.Engine, spec *harness.RunSpec) *harness.Container {
	t.Helper()
	c := start(t, e, spec)
	if err := healthy(t.Context(), c); err != nil {
		t.Fatal(harness.WithLog(t.Context(), c, err))
	}
	return c
}

// script runs a script in c, by Deno with flags, and returns what it prints.
// It ends one that hangs, as a request does when a server never answers it.
func script(ctx context.Context, c *harness.Container, flags []string, text string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	res, err := c.Exec(ctx, strings.NewReader(text), slices.Concat([]string{deno, "run"}, flags, []string{"-"}, args)...)
	if err == nil && res.Code != 0 {
		err = fmt.Errorf("a script exited %d: %s", res.Code, res.Stderr)
	}
	return string(res.Stdout), err
}

// unlimited lets a script do all that the container's user may.
var unlimited = []string{"--allow-all"}

// answer is what a server answers.
type answer struct {
	Status int
	Cookie string // the first it sets, as a request carries it
	Body   string
}

// ask sends a request from inside c. A form goes by POST.
func ask(ctx context.Context, c *harness.Container, address, cookie string, form url.Values) (answer, error) {
	out, err := script(ctx, c, unlimited, `
		const [url, cookie, body] = Deno.args;
		const headers = { cookie, "content-type": "application/x-www-form-urlencoded" };
		const r = await fetch(url, { headers, redirect: "manual", ...(body && { method: "POST", body }) });
		const [set = ""] = r.headers.getSetCookie();
		console.log(JSON.stringify({ Status: r.status, Cookie: set.split(";")[0], Body: await r.text() }));
	`, address, cookie, form.Encode())
	if err != nil {
		return answer{}, fmt.Errorf("asking %s: %w", address, err)
	}
	var a answer
	err = json.Unmarshal([]byte(out), &a)
	return a, err
}

// mustAsk is ask, which must be answered with status.
func mustAsk(t *testing.T, c *harness.Container, status int, address, cookie string, form url.Values) answer {
	t.Helper()
	a, err := ask(t.Context(), c, address, cookie, form)
	if err != nil {
		t.Fatal(err)
	}
	harness.Equal(harness.NewChecks(t), "the status of "+strings.TrimPrefix(address, site), status, a.Status)
	return a
}

// read returns the text of a file in c.
func read(t *testing.T, c *harness.Container, file string) string {
	t.Helper()
	text, err := script(t.Context(), c, unlimited, `console.log(Deno.readTextFileSync(Deno.args[0]))`, file)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// TestInvidious runs the image beside PostgreSQL, each test in a container
// and a database of its own.
//
//nolint:paralleltest // each of its tests calls Parallel itself, where the linter does not look
func TestInvidious(t *testing.T) {
	t.Parallel()
	s := startServer(t, underTest(t))
	t.Run("installation", s.testInstallation)
	t.Run("companion", s.testCompanion)
	t.Run("existing", s.testExisting)
	t.Run("planned", s.testPlanned)
	t.Run("migrate", s.testMigrate)
}

// testInstallation takes an installation from an empty database, the one
// the init file made, through its first account and a change that an admin
// saves, to a new container on the same volume, once the database has moved.
func (s *server) testInstallation(t *testing.T) {
	t.Parallel()
	checks := harness.NewChecks(t)
	config := volume(t, s.engine)
	env := map[string]string{
		"INVIDIOUS_DATABASE_URL": databaseURL("invidious"), "INVIDIOUS_ADMINS": "[admin]",
		// Invidious makes a new account's view of its feed in the request,
		// and its job that refreshes feeds, which this turns off, makes the
		// same one when it looks at that moment: the request is answered 500
		"INVIDIOUS_FEED_THREADS": "0",
	}
	c := startHealthy(t, s.engine, s.beside(config, env))
	harness.Equal(checks, "Invidious made its tables", "8", s.tables(t, "invidious"))
	for path, holds := range map[string]string{
		"/feed/popular": "<title>", "/videojs/video.js/video.js": "videojs", "/js/sabr/shaka-player/shaka-player.ui.js": "shaka",
	} {
		harness.Contains(t, path, holds, mustAsk(t, c, http.StatusOK, site+path, "", nil).Body)
	}

	certificates, err := script(t.Context(), c, unlimited, `console.log(Deno.readTextFileSync(Deno.env.get("SSL_CERT_FILE")))`)
	checks.True("Invidious has the certificates it trusts", err == nil && strings.Contains(certificates, "BEGIN CERTIFICATE"), fmt.Sprint(err))

	account := url.Values{"email": {"admin"}, "password": {secret}}
	register(t, c, account)
	session := mustAsk(t, c, http.StatusFound, site+"/login", "", account).Cookie
	harness.Equal(checks, "the account has its feed's view", "1", s.query(t, "invidious", "SELECT count(*) FROM pg_matviews"))

	const saved = `"usage"` // which the statistics have once an admin turns them on
	harness.Lacks(t, "before the save", saved, mustAsk(t, c, http.StatusOK, site+"/api/v1/stats", "", nil).Body)
	mustAsk(t, c, http.StatusFound, site+"/preferences", session, url.Values{"statistics_enabled": {"on"}, "login_enabled": {"on"}})
	harness.Contains(t, "the save wrote the database's address", databaseURL("invidious"), read(t, c, configDir+"/config.yml"))
	stop(t, s.engine, c)

	s.query(t, "postgres", "ALTER DATABASE invidious RENAME TO moved")
	env["INVIDIOUS_DATABASE_URL"] = databaseURL("moved")
	c = startHealthy(t, s.engine, s.beside(config, env))
	harness.Contains(t, "after the save and a restart", saved, mustAsk(t, c, http.StatusOK, site+"/api/v1/stats", "", nil).Body)
	harness.Contains(t, "the admin is still signed in", `name="statistics_enabled"`, mustAsk(t, c, http.StatusOK, site+"/preferences", session, nil).Body)

	// The file now names the image's own companion, which must still run,
	// and holds a key, which this start's new one must replace on both
	// sides: Invidious asks the companion for a video with it, and the
	// companion logs what it answers. Neither has any way to YouTube
	if _, err := ask(t.Context(), c, site+"/api/v1/videos/"+video, "", nil); err != nil {
		t.Fatal(err)
	}
	var answered []string
	waitFor(t, c, func(ctx context.Context) error {
		log, err := c.Logs(ctx)
		if answered = playerAnswer.FindStringSubmatch(log); err == nil && answered == nil {
			err = fmt.Errorf("the companion was not asked for the video: no line of the log matches %s", playerAnswer)
		}
		return err
	})
	harness.Equal(checks, "the companion takes Invidious' key", "200", answered[1])
}

// playerAnswer is the companion's line for its answer to Invidious, with
// the status in colour.
var playerAnswer = regexp.MustCompile(`--> POST /companion/youtubei/v1/player .*?(\d{3})`)

// captcha matches the picture in the page of a new account, and its token.
var captcha = regexp.MustCompile(`(?s)<img src='data:image/png;base64,([^']+)'.*name="token\[0\]" value="([^"]+)"`)

// register makes account, by the captcha.
func register(t *testing.T, c *harness.Container, account url.Values) {
	t.Helper()
	found := captcha.FindStringSubmatch(mustAsk(t, c, http.StatusOK, site+"/login", "", account).Body)
	if found == nil {
		t.Fatal("the page of a new account has no captcha")
	}
	picture, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(found[1])))
	if err != nil {
		t.Fatal(err)
	}
	harness.Equal(harness.NewChecks(t), "the captcha's size", image.Pt(400, 400), picture.Bounds().Size())

	key := regexp.MustCompile(`hmac_key: "?(\w+)`).FindStringSubmatch(read(t, c, configDir+"/config.yml"))
	if key == nil {
		t.Fatal("the starting config.yml has no hmac_key")
	}
	token := html.UnescapeString(found[2])
	answered := url.Values{"token[0]": {token}, "answer": {solve(t, token, key[1])}}
	maps.Copy(answered, account)
	mustAsk(t, c, http.StatusFound, site+"/login", "", answered)
}

// solve returns the time on the captcha's clock, which the token holds as
// a hash with Invidious' key. Each hand is at one of twelve places.
func solve(t *testing.T, token, key string) string {
	t.Helper()
	var hashed struct {
		Session string `json:"session"`
	}
	if err := json.Unmarshal([]byte(token), &hashed); err != nil {
		t.Fatal(err)
	}
	for i := range 12 * 12 * 12 {
		clock := fmt.Sprintf("%d:%02d:%02d", i/144+1, i/12%12*5, i%12*5)
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write([]byte(clock))
		if hex.EncodeToString(mac.Sum(nil)) == hashed.Session {
			return clock
		}
	}
	t.Fatal("no time fits the captcha's token")
	return ""
}

// testCompanion reaches the companion through Invidious alone, with a key
// of the operator's and its checks of each request on. Then it ends each
// program in turn.
func (s *server) testCompanion(t *testing.T) {
	t.Parallel()
	checks := harness.NewChecks(t)
	c := startHealthy(t, s.engine, s.beside(volume(t, s.engine), map[string]string{
		"INVIDIOUS_DATABASE_URL": s.database(t, "companion"), "INVIDIOUS_INVIDIOUS_COMPANION_KEY": secret, "SERVER_VERIFY_REQUESTS": "true",
	}))
	form := url.Values{"id": {video}}
	for query, want := range map[string]string{
		"": "No check ID.",
		"?check=" + sign(t, "NotTheRightKey16", video): "ID incorrect.",
		"?check=" + sign(t, secret, video):             "Invalid download_widget json", // past the check
	} {
		harness.Equal(checks, "the companion's answer to a download", want,
			mustAsk(t, c, http.StatusBadRequest, site+"/companion/download"+query, "", form).Body)
	}

	at, err := c.Inspect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	outside, err := harness.AttachProbe(t.Context(), s.Container)
	if err != nil {
		t.Fatal(err)
	}
	served, err := outside.HTTP(t.Context(), http.MethodGet, "http://"+at.IP+":3000/api/v1/stats", nil, "")
	checks.True("another container reaches Invidious", err == nil && served.Status == http.StatusOK, fmt.Sprint(served.Status, err))
	served, err = outside.HTTP(t.Context(), http.MethodGet, "http://"+at.IP+":8282/healthz", nil, "")
	checks.True("and not the companion", err != nil, fmt.Sprint(served.Status, err))

	testLimits(t, c)
	testKilled(t, c, "companion", deno, site+"/api/v1/stats")
	testKilled(t, c, "invidious", "/app/invidious/invidious", companion+"/healthz")
}

// sign is the check Invidious puts in a request for a video: the time and
// the video's id, encrypted by AES with key, each block by itself.
func sign(t *testing.T, key, id string) string {
	t.Helper()
	text := fmt.Appendf(nil, "%d|%s", time.Now().Unix(), id)
	pad := aes.BlockSize - len(text)%aes.BlockSize
	text = append(text, bytes.Repeat([]byte{byte(pad)}, pad)...)
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	for part := range slices.Chunk(text, aes.BlockSize) {
		block.Encrypt(part, part)
	}
	return base64.URLEncoding.EncodeToString(text)
}

// find is a script's function that returns the process PID 1 runs program as.
const find = `
	const find = (program) => {
		for (const { name } of Deno.readDirSync("/proc")) {
			try {
				const argv = Deno.readTextFileSync("/proc/" + name + "/cmdline").split("\0");
				if (argv[0] === program && /^PPid:\t1$/m.test(Deno.readTextFileSync("/proc/" + name + "/status"))) {
					return { pid: Number(name), argv };
				}
			} catch { /* not a process, or one that has ended */ }
		}
		throw new Error(program + " does not run");
	};
`

// testLimits runs a script with the running companion's own options, which
// must keep it from Invidious' settings and from PID 1's.
func testLimits(t *testing.T, c *harness.Container) {
	t.Helper()
	out, err := script(t.Context(), c, unlimited, find+`console.log(JSON.stringify(find(Deno.args[0]).argv))`, deno)
	if err != nil {
		t.Fatal(err)
	}
	var argv []string
	if err = json.Unmarshal([]byte(out), &argv); err != nil {
		t.Fatal(err)
	}
	main := slices.Index(argv, "src/main.ts")
	if main < 0 {
		t.Fatalf("the companion runs as %q", argv)
	}
	got, err := script(t.Context(), c, argv[2:main], `
		for (const file of Deno.args) {
			try {
				Deno.readTextFileSync(file);
				console.log(file, "read");
			} catch (e) {
				console.log(file, e.name);
			}
		}
	`, "/app/companion/VERSION", configDir+"/config.yml", "/proc/1/environ")
	if err != nil {
		t.Fatal(err)
	}
	harness.Equal(harness.NewChecks(t), "what the companion may read",
		"/app/companion/VERSION read\n"+configDir+"/config.yml NotCapable\n/proc/1/environ NotCapable\n", got)
}

// testKilled kills program, which runs as path: health names it, and then
// passes again. The other program answers at other all the while.
func testKilled(t *testing.T, c *harness.Container, program, path, other string) {
	t.Helper()
	answers := func(ctx context.Context) {
		if a, err := ask(ctx, c, other, "", nil); ctx.Err() == nil && (err != nil || a.Status != http.StatusOK) {
			t.Fatalf("%s does not answer with %s down: status %d: %v", other, program, a.Status, err)
		}
	}
	// PID 1 waits longer before each start, so this meets it down in the
	// end, however slow the machine
	waitFor(t, c, func(ctx context.Context) error {
		_, killed := script(ctx, c, unlimited, find+`Deno.kill(find(Deno.args[0]).pid, "SIGKILL")`, path)
		err := unhealthy(ctx, c, program)
		answers(ctx)
		if err != nil {
			err = errors.Join(err, killed)
		}
		return err
	})
	waitFor(t, c, func(ctx context.Context) error {
		err := health(ctx, c)
		answers(ctx)
		return err
	})
	harness.LogContains(t, c, "PID 1 says so", "divbast-invidious: "+program+" was ended by signal 9 (killed); starting it again in ")
}

// testExisting starts on a config.yml that is there already, with its own
// address of the database, and with a port and a socket that would have
// Invidious serve where health does not ask.
func (s *server) testExisting(t *testing.T) {
	t.Parallel()
	s.database(t, "existing")
	const text = `db: { user: invidious, password: ` + secret + `, host: db, port: 5432, dbname: existing }
check_tables: true
hmac_key: ` + secret + `
port: 3001
socket_binding: { path: /tmp/invidious.sock, permissions: "777" }
`
	dir := folder(t, "config.yml", text)
	startHealthy(t, s.engine, s.beside(dir, nil))
	after, err := os.ReadFile(filepath.Join(dir, "config.yml")) //nolint:gosec // G304: the test's own file
	if err != nil {
		t.Fatal(err)
	}
	harness.Equal(harness.NewChecks(t), "config.yml after the start", text, string(after))
}

// testPlanned has PID 1 restart both programs again and again. Each says in
// the log when it serves, and PID 1 says nothing, as it would if one had
// ended by itself.
func (s *server) testPlanned(t *testing.T) {
	t.Parallel()
	c := startHealthy(t, s.engine, s.beside(volume(t, s.engine), map[string]string{
		"INVIDIOUS_DATABASE_URL": s.database(t, "planned"), "RESTART_INTERVAL": "5s",
	}))
	var invidious, companion int
	waitFor(t, c, func(ctx context.Context) error {
		log, err := c.Logs(ctx)
		const first, then = "Invidious is ready to lead at", "Server successfully started at"
		invidious, companion = second(log, first), second(log, then)
		if err == nil && (invidious < 0 || companion < 0) {
			err = fmt.Errorf("one has not started twice: %q or %q is not in the log twice", first, then)
		}
		return err
	})
	harness.NewChecks(t).True("Invidious is replaced before the companion", invidious < companion, fmt.Sprintf("at %d and %d in the log", invidious, companion))
	own, err := ownLines(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	harness.Lacks(t, "neither ended by itself", "starting it again", own)
	if err := healthy(t.Context(), c); err != nil {
		t.Fatal(harness.WithLog(t.Context(), c, err))
	}
}

// second is where text comes for the second time in log, or -1.
func second(log, text string) int {
	parts := strings.SplitN(log, text, 3)
	if len(parts) < 3 {
		return -1
	}
	return len(log) - len(parts[2])
}

// testMigrate runs Invidious' migrations, which make the tables of an empty
// database, and end.
func (s *server) testMigrate(t *testing.T) {
	t.Parallel()
	spec := s.beside(volume(t, s.engine), map[string]string{"INVIDIOUS_DATABASE_URL": s.database(t, "migrated")})
	spec.Entrypoint = []string{binary, "migrate"}
	code, err := start(t, s.engine, spec).WaitExit(t.Context(), within)
	checks := harness.NewChecks(t)
	checks.True("migrate exits 0", err == nil && code == 0, fmt.Sprintf("status %d: %v", code, err))
	harness.Equal(checks, "the tables are there", "8", s.tables(t, "migrated"))
}
