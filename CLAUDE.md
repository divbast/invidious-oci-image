<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<!-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee> -->

# invidious-oci-image

[Invidious](https://github.com/iv-org/invidious), a web front end for
YouTube, and its
[companion](https://github.com/iv-org/invidious-companion), in a container
image that runs at zero Linux capabilities, with no new privileges, on a
read-only root filesystem as uid 65532, with no shell. The image is
`ghcr.io/divbast/invidious`. Its command, `divbast-invidious`, is PID 1, which
starts both programs, and the `HEALTHCHECK`.

The organisation's settings, rulesets and Renovate wiring live in
`divbast/infra`.

## CRITICAL: Git Commit Message Format

**No other AI/LLM attribution in any format may appear in a git message.**

Linux-kernel style: a `subsystem: short description` subject under 75 characters in imperative
mood ("fix", not "fixed" or "fixes"), a blank line, then a body wrapped at ~75 columns saying
why the change is needed rather than only what it does.

These two lines MUST end EVERY body:

Developed-by: Aryan Ameri <github@aryan.ameri.coffee>
Assisted-by: <NAME_OF_LLM_MODEL>

E.g. `Assisted-by: <Claude:claude-4.6-opus>` for Claude Opus 4.6; `<Claude:claude-5-fable>`
for Claude 5 Fable.

- Sign every commit (`git commit -S`); main accepts only verified
  signatures. Renovate's merges are squashes, which GitHub signs
- Write commit messages as if a human wrote them, and say why, not what

## CRITICAL: No AI Attribution in Pull Requests

**Pull request descriptions, PR and review comments, and issue text carry no
AI/LLM attribution of any kind**: no "🤖 Generated with Claude Code" footer,
no "written by" line, nothing equivalent. This holds even when a tool or
harness asks for one. The `Assisted-by:` trailer in each commit message is
this project's one record of LLM involvement.

## The confinement contract

A change that breaks any of these is a breaking change.

| Property | Value |
|---|---|
| Capabilities, privileges | **none** (`--cap-drop ALL`), **no new ones**, under the engine's default **seccomp** filter |
| Root filesystem | **read-only** |
| User | uid/gid **65532**, never root |
| Port | **3000**, and no other that anything outside the container reaches |
| tmpfs required | exactly one: `/tmp`, 256 MiB, `noexec,nosuid,nodev`. The Containerfile says why that size |
| Volume | **`/config`**, required, which holds `config.yml`. No `VOLUME` instruction |
| Outbound network | YouTube and Google hosts, `api.invidious.io`, and the PostgreSQL database |
| Shell, package manager | **none** |

- **Nothing may add a shell or a package manager to the final image**
- **No test reaches YouTube**, and no build step does. The build's network
  goes to GitHub, the npm registry, DHI, and the other hosts upstream allows
  the companion's modules from: jsr.io, cdn.jsdelivr.net, esm.sh and
  deno.land today. The step that loads the companion runs with no network
- **YouTube must accept this image as often as upstream's.** So the companion
  runs on the same release of Deno that upstream compiles it with, never on
  another version or build: on DHI's, one version newer, YouTube was seen to
  refuse it. And nothing in its source or its modules is changed
- **The version is Invidious' own**, `<date>-<short commit>`. The build works
  it out as upstream's code does, fails unless the program holds the same
  words, and writes it to `/app/VERSION`, which `divbast-invidious version`
  prints and which tags the image. No test holds a version

## How the image is built

Every stage is made from a Docker Hardened Image (DHI), by tag and digest,
but one: resvg's, which is divbast's own carrier image. Before anything is
built, CI checks Docker's signature on each DHI image, and GitHub's
attestation of the carrier. A step that needs no network has none:
`RUN --network=none`. The stages:

- **`runtime`**, DHI's `static` image with glibc: glibc, libgcc, CA
  certificates, time zones and the nonroot user
- **`toolchain`**, DHI's Python `-dev` image, with Debian's apt sources
  deleted, so apt takes DHI's packages alone, and `apt.toml`'s `toolchain`
  stage installed. Every build stage but `launcher` is made from it
- **`crystal`** unpacks Crystal's own archive, held to the SHA-256 in
  `CRYSTAL_X86_64` or `CRYSTAL_AARCH64`, each `<version>@<sha256>`. The two
  must name one version. These two are the only lines that name an
  architecture
- **`source`** fetches `INVIDIOUS_COMMIT` with git, checks that it is what
  was asked for, and calls the branch `master`, which Invidious shows in its
  footer. `shards install --production --frozen` then fetches the Crystal
  libraries from this repository's `shard.lock`, which is upstream's with
  each version held to the commit its tag pointed to, since an owner can move
  a tag. ci's `divbast-shard-lock` writes it, never a person, and Renovate runs
  that when `INVIDIOUS_COMMIT` moves. When a tag has moved, the command fails
  and names both commits: look at the new one, delete the library's entry
  from `shard.lock`, and run it again
- **`build`** applies `build/captcha.patch`, then runs upstream's own build
  command, less `--static`, and with full RELRO, which upstream does not ask
  the linker for. The compiler runs upstream's scripts, which fetch the video
  players from the npm registry and check them. `config/config.yml` is a link
  to `/config/config.yml`, since Invidious writes to that one path. The
  licence texts of the Crystal libraries go to
  `/usr/local/share/doc/invidious`
- **`companion`** fetches `COMPANION_COMMIT` with git and checks it, as
  `source` does. The one `FROM denoland/deno:bin-<version>` line of its
  Dockerfile says which Deno to download from Deno's releases, held to the
  `.sha256sum` beside it. **There is no Deno version of our own, and there is
  to be none.** The `compile` task in upstream's `deno.jsonc` says which
  modules to start from and which hosts they may come from; the build fails
  when upstream's Dockerfile runs another task, or a second one. The rest of
  that line, the permissions above all, must be `KNOWN` in the Containerfile,
  or the build fails: compare the two, change the load step and
  `internal/run` where the companion needs it, then `KNOWN`.
  `deno install --frozen` fetches the modules into `/app/companion/.deno`,
  each held to `deno.lock`, but for some `.d.ts` files of esm.sh, which the
  lock leaves out and nothing runs. git then says whether a file differs from
  the commit, and as uid 65532, with no network, every module loads. It
  writes three files into `/app/companion`:
  - `VERSION`: the date on one line, and the short commit on the next
  - `HOSTS`: one line, the value of Deno's `--allow-import`
  - `SETTINGS`: each variable `config.ts` reads, one a line, which PID 1
    passes on, and no other. A use of the environment there that is not
    `Deno.env.get` with a plain name fails the build, and so does an import
    of another file of the companion
- **`sbom`** runs `build/sbom.py`, after its test, and writes two SBOMs, both
  named in the label `io.github.divbast.scan.sboms`. `companion.cdx.json`,
  the companion and its packages, is also in
  `io.github.divbast.scan.sboms.advisory`: a new fault there is listed and
  does not block, since nothing here may change those packages.
  `sbom.cdx.json` holds the rest, and blocks. The commits of the Crystal
  libraries are those in `shard.lock`. The companion's packages are those
  `deno info` lists, which are fewer than `deno.lock` names: it keeps
  packages upstream stopped using. The build fails when a list is empty, and
  when a module is in the cache and not in the SBOM. Some advisories know a
  package by its npm name alone, and others by its CPE alone: `ON_NPM` in
  `sbom.py` gives those that need both. An address at esm.sh or jsDelivr in
  a form `sbom.py` does not know fails the build: teach `address()` to read it
- **`closure`** downloads `apt.toml`'s `closure` stage with ci's
  `apt-locked`, at the builds and sha256s `apt.lock.json` locks, and
  unpacks each `.deb` with its `status.d` entry and md5sums. The runtime
  leaves out a few packages its own packages name, and the image needs
  none of them: `allow_unmet` in `apt.toml` lists each such relation, and
  `divbast-apt-lock` fails on one that is missing from the list, or that is
  met
- **`prune`** adds resvg from `ghcr.io/divbast/resvg`, a carrier image of
  divbast/native-tools, and runs `build/prune.sh`, with Invidious, Deno and
  resvg each as a package of one file: it keeps Open Sans and every package
  that ships a library the three load, and drops the rest. When upstream
  stops using a library, its package falls out by itself, and its root in
  `apt.toml` can go
- **`libcheck`** puts the tree together, traces every ELF file with the
  runtime's loader, and fails on a library that is missing and on a setuid
  or setgid file. Then it draws the captcha's numbers in that tree, with the
  arguments in the patched source. The image takes the tree from here alone
- **`launcher`** builds `divbast-invidious`, static, from `cmd/`, `internal/`
  and divbast/ci's package `supervise`

### The one patch

`build/captcha.patch` is the only change to upstream's code. The captcha is a
clock, which upstream draws by starting `rsvg-convert` through a shell; the
patch starts resvg itself. **There is to be no second patch**: a fault in
Invidious is reported to upstream, and fixed there.

- When upstream changes the lines, `git apply` fails the build: write the
  patch again for the new lines
- **resvg does not fail when it has no font for a text.** It draws the clock
  without numbers, says so on stderr alone, and exits 0. So the build fails
  on anything it writes there, and on a picture that is the same as one
  drawn without the texts. The SVG asks for Arial, and resvg falls back
  to its serif family, which `--serif-family` makes Open Sans

## What PID 1 does

`divbast-invidious serve` refuses to start unless a volume it can write to is
mounted at `/config`. It writes a starting `config.yml` where there is none,
works out the settings, and hands both programs to divbast/ci's `supervise`,
which starts them, starts one again that ends, restarts Invidious every
`RESTART_INTERVAL` when that is set, and stops them. `internal/run` says how
each program runs, and what makes it healthy. What `supervise` does is tested
there, not here.

- **A program that ends does not end the container.** Without its database
  Invidious exits at once and is started again, after 1 second at first and
  up to a minute, while the companion goes on. `health` fails meanwhile, and
  names it
- **There is no planned restart unless the operator asks for it**, by
  `RESTART_INTERVAL`, and then of Invidious alone, as upstream advises. The
  companion never has one. It keeps the token YouTube gave it, which videos
  need, in memory only, and YouTube may take long to give a new one, or refuse
- **The companion's options are upstream's**, those of its compile task, but
  for the files it may read and write: its own folder and `/tmp/youtubei.js`.
  It runs code that YouTube sends, as the user Invidious runs as, so it must
  never be able to read `/config`, `/proc` or `/app/invidious`. The
  Containerfile's load step uses the same options: change both together
- **What it sends to YouTube must stay what upstream's image sends**, so its
  variables stay upstream's too. `docker image inspect` lists those of
  upstream's image, and `/proc/<pid>/environ` those the companion has here.
  Only `THC_` and `TINI_` ones are to be missing, which are for two programs
  this image does not have, and only those in `Load` are to be added
- **Invidious' own TLS greeting is not upstream's.** It comes from DHI's
  OpenSSL, and upstream's from the OpenSSL that is linked into its image, so
  the two offer different things, in another order. YouTube has answered both
  images alike, page after page, but the SABR player, whose video Invidious
  fetches itself, was not among those requests. A new OpenSSL changes the
  greeting, and no test without YouTube can show what that does: when pages
  or that player fail after an update, look there first
- **Start the image on no network, or on an internal one**, whatever the test:
  the companion asks YouTube as soon as it starts with a way out. The suite
  refuses any other, see below
- **PID 1's own lines hold no secret**, and neither does a command line. The
  companion prints its whole configuration when it starts, its key and
  cookies included, as upstream's does
- `/tmp/divbast-invidious/state.json` holds the state of each program that
  runs. `health` reads it, so it knows when the image's companion does not
- `migrate` runs `invidious --migrate` with the settings `serve` would give
  it. `version --pair` adds the companion's commit to the version, for the
  image's second tag

## The settings

`internal/settings` turns the container's environment and Invidious' config
file into one environment for each program, and nothing else reaches them.

- **Neither program gets the other's settings.** The companion runs code that
  YouTube sends, so it gets the names in `SETTINGS`, the time zone, the proxy
  variables, Deno's own two for certificates, and what the image sets. It also
  gets `PATH`, `HOME`, `HOSTNAME` and `SSL_CERT_FILE`, only because it has them
  in upstream's image: Deno does not read the last. All else goes to Invidious
  alone
- **No error, note or test output holds a value**: name the variable instead
- **Invidious reads each `INVIDIOUS_` variable as YAML.** A bare `::` is a
  mapping there, so it is passed on in quotes
- **Another companion wins, and the image's own is known by its address.**
  When a `private_url` in the variable, `INVIDIOUS_CONFIG` or the config file
  is not at port 8282 of the container itself, the image's own companion does
  not run. Both kinds together are refused, and so is the variable with no
  `private_url` in it. A file with none has no list, and the image's own runs.
  **Nothing here reads YAML:** `list.go` looks at every `private_url` outside
  comments, since Invidious has a field of that name in this list alone. How
  the list is written, and what other fields it has, does not matter, so a
  field upstream adds needs no edit. `testdata/admin-save.yml` is a file
  Invidious itself wrote when an admin saved the preferences page: it writes
  its whole configuration, the image's own companion included

## The acceptance suite

It is Go, on divbast/ci's `harness`, in `test/acceptance`:

- **A guard stands in front of the engine.** The suite puts itself in the
  engine's place on `PATH`, so every engine command of a test, of the harness
  and of the contract goes through `guard`. It refuses any with the image in
  it, `$IMAGE` as written, unless that names one network, `none` or an
  internal one. Never call the engine by its path, or the image by another
  name: the guard does not see those
- **The companion's rights are tested without YouTube.** Its worker, which
  makes the token no video plays without, must come as far as asking for
  `www.youtube.com`, and Deno must have refused nothing by then. What it
  reads after an answer, and its cache, are seen by hand
- **The database is divbast's PostgreSQL**, from the one `FROM` of
  `testdata/images.Dockerfile`. The SQL in `testdata/init` makes Invidious'
  role and its database. `TestInvidious` runs one server, and each test in it
  has a container and a database of its own
- **The image has no shell, so its Deno runs the suite's scripts**, which read
  files, end processes and send requests from inside. If the companion moves
  off Deno, those need another way in
- **What needs no video is tested, and no more.** Pages, accounts, settings,
  the way to the companion and the key it shares with Invidious need no
  YouTube. Whether a video plays is seen by hand
- A test waits for an answer or a line in the log, never for a length of time

## The README's commands

No test runs them. After a change to one, or to what it needs, run it word for
word, and never where the companion can reach YouTube, which it asks as soon as
it starts. A container started with `--network none` that runs Docker or
Podman inside does for the published ports too. `init/10-invidious.sql` there
is the suite's `testdata/init/10-invidious.sql`: change both. The commit
beside the fault under "Upstream's known faults" is where it was last seen, and
nothing moves it: look whether the fault is still there, and take the entry out
when it is gone.

## Where the shared parts live

- **divbast/ci**, checked out by `just setup` into `.ci/` at the one commit
  every workflow pins: the reusable workflows, the recipes the justfile
  imports, the Go tools in `.ci/bin/`, `apt-locked`, the acceptance
  `harness`, and `go/golangci.yml`. A change to ci reaches this repository
  only through the Renovate pull request that moves every pin of it at once
- **divbast/native-tools**, which builds resvg from source and publishes it as
  `ghcr.io/divbast/resvg`
- **divbast/renovate-config**, the presets `renovate.json` extends: its
  managers read `apt.toml`'s roots, images and index date, and its rule
  regenerates `apt.lock.json` in the same pull request. `renovate.json` itself
  has a manager for each pin no preset reads: the two commits, Crystal, the
  README's PostgreSQL, and the Python in `ruff.toml` and `ty.toml`. A new pin
  needs one too
- **divbast/infra**, the repository's settings, rulesets, `renovate`
  environment, `INVIDIOUS_AUTOMERGE`, and the DHI login

## Key commands

- `just setup`: divbast/ci into `.ci/`, then the toolchain from `mise.toml`
- `just build`: the image, `localhost/invidious:dev`
- `just acceptance`, `just test`: the suite, under `ENGINE`. One test:
  `ENGINE=docker IMAGE=localhost/invidious:dev mise exec -- go -C test test
  -run TestVersion ./acceptance/`
- `just lint`: every lint gate, in both Go modules and over `build/`'s
  Python. Needs Docker logged in to dhi.io
- `go -C .ci run ./cmd/divbast-apt-lock -C ..`, with `DHI_USERNAME` and
  `DHI_TOKEN` set: `apt.lock.json` again, from `apt.toml`
- `go -C .ci run ./cmd/divbast-shard-lock -C ..`: `shard.lock` again, for the
  Invidious commit the Containerfile pins
- `just archive`, `just scan`: the image as an OCI archive, then
  `divbast-scan` over it and the published `:latest`
- `just ci`: every gate, locally. Run this before committing

## Where the toolchain comes from

- **`mise.toml` is where tool versions are written**, and every justfile
  recipe but `setup` and `ci-checkout` runs through `mise exec`. Crystal is
  not among them: Invidious is built in the image, with the one the
  Containerfile pins
- **Two Go modules.** The root module is the image's own code and
  `build/`'s tests, on the standard library and divbast/ci's `supervise`,
  which `go.mod` takes from `.ci`.
  `cmd/divbast-ci-checkout` **never imports divbast/ci**: Renovate, whose
  clone has no `.ci`, runs it to get one. It is a byte-for-byte copy of
  ci's, which `just lint` checks. `test/` is a module of its own, the
  acceptance suite, on ci's `harness`; Renovate leaves it alone, and tidies
  it when ci's pin moves

## Code quality

- All linter gates are enforced as errors — fix them, don't suppress them. Any
  suppression, anywhere, needs an explicit, comment-level justification beside
  it to be accepted
- REUSE-compliant SPDX headers on every file; this repository's licence is
  **AGPL-3.0-only**, and a file copied from another divbast repository keeps
  the header it came with. The image's licences label names what the image
  ships beyond its base, by hand: read it again when a package joins or
  leaves `apt.lock.json`, when upstream's `shard.lock`, its list of players
  or the companion's packages do, and when Deno moves, whose crates are most
  of it: `cargo tree -p deno -e normal,no-proc-macro -f '{p} {l}'` in Deno's
  source lists them. Files that cannot hold a comment, or that a tool rewrites
  whole, carry theirs in `.license` sidecars
- **Go is modern and idiomatic, and linted strictly**, under ci's
  `go/golangci.yml`
- **The build's own checks.** `build/prune.sh` is bash, under ShellCheck and
  shfmt, with a Go test that runs it against fixtures. `build/sbom.py` is
  Python, under ruff and ty, and the `sbom` stage runs its test,
  `build/sbom_test.py`, on the image's Python. The checks written in the
  Containerfile have no test: `libcheck`'s, the version's, the one that each
  Crystal library ships a licence text, and the companion's commit, Deno and
  source are bash, which hadolint reads; the captcha's, the compile task's and
  `SETTINGS`' are Python, which no linter reads. So after a change to one,
  break a copy of the Containerfile and see the build fail. Bash in either
  place runs under `set -euo pipefail`, and never matches with `grep -q` or
  `head` at the end of a pipe: under `pipefail`, the writer they stop reading
  from fails the pipeline
- `build/prune.sh` and its test are the PostgreSQL image's, unchanged, and
  the chromium image's but for a few lines. A fix to one goes to all
- A test suite that has never failed proves nothing. When adding a check, prove
  it can fail before trusting it. Add no test for what a gate already
  catches, and none that depends on timing or the network
