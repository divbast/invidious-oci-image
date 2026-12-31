<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<!-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee> -->

# invidious-oci-image

[Invidious](https://invidious.io), a web front end for YouTube, and
[its companion](https://github.com/iv-org/invidious-companion), which fetches
the videos, in one image that runs at zero Linux capabilities, with no new
privileges, on a read-only root filesystem as a non-root user, with no shell
in it.

**The image is not finished, and is not published.**

## Container Features

| Property | Value |
|---|---|
| User | uid/gid 65532 (`nonroot`) |
| Port | 3000 |
| Volume | `/config`, which holds `config.yml` |
| Shell in image | none |
| Package manager | none |

## How it runs

The image's command, `divbast-invidious`, starts Invidious and the companion,
and keeps both running:

- When one of them ends, it is started again, after a second at first and up
  to a minute when it keeps ending. The other goes on meanwhile. So Invidious
  may start before its database: it is tried again until the database answers.
- Every 24 hours it restarts Invidious, waits until it answers, then restarts
  the companion. `RESTART_INTERVAL` sets another time, such as `12h`, and `0`
  turns this off.
- The health check asks both programs, and prints one line for each that is
  down. It does not ask the database: when that goes away while Invidious
  runs, the container stays healthy. Podman does not read it from the image: pass
  `--health-cmd '["/usr/local/bin/divbast-invidious","health"]'`.
- When Invidious' settings name another companion, the one in the image does
  not run.

A volume must be mounted at `/config`, and uid 65532 must be able to write to
it. On the first start the image writes a `config.yml` there, with a random
`hmac_key`; one that is there already is never changed.

The companion prints its settings when it starts, the key it shares with
Invidious and any YouTube cookies included, as it does in upstream's image. So
keep the container's log private.

`divbast-invidious` has three more commands:

- `migrate` runs Invidious' database migrations, `invidious --migrate`, once.
  Stop the running container first. Then start one with the same network,
  volume and settings, `--entrypoint /usr/local/bin/divbast-invidious`, and
  `migrate` after the image's name.
- `version` prints the image's version, and `version --pair` adds the
  companion's commit: `docker exec <container> divbast-invidious version`.
- `health` runs the health check, in the same way.

The companion may read its own folder and its cache, and no other file, since
it runs code that comes from YouTube. Upstream's image lets it read every file.

## Upstream's known faults

- **One very large answer stops the companion.** It keeps what YouTube says of
  a video for an hour, and ends when that is over 64 KiB after compression:
  Invidious then says "Video unavailable" for that video, and may say it for
  others until the companion is back. The image starts the companion again by
  itself, after a second at first, but it ends again each time that video is
  asked for. Seen at the companion's commit `2476628`, in upstream's image too.

## Base

The image is Docker Hardened Images' (DHI's) `static` image with glibc, on
Debian 13, with DHI's own packages of the libraries Invidious loads. Every
stage of the build is made from a DHI image but one, which holds
[resvg](https://github.com/linebender/resvg) and is divbast's own. CI builds
nothing until it has checked Docker's signature on each DHI image, and
GitHub's attestation of the other. `apt.lock.json` names every package at its
exact build, with its sha256. `/var/lib/dpkg/status.d` lists each one, so a
scanner sees it.

Invidious is built from a commit of its master branch, as upstream's own
images are, with upstream's build command and the official release of
[Crystal](https://crystal-lang.org), whose archive is held to its sha256.
Three things in the build differ from upstream's. Upstream links every
library into the program, and this image loads DHI's packages instead, which
DHI patches and a scanner sees. The Crystal libraries are the versions
upstream's `shard.lock` names, but this repository's `shard.lock` holds each
to a commit, where upstream's names a tag that its owner can move. And two
link flags are added, `-Wl,-z,relro,-z,now`, which make the table of the
libraries' functions read-only once Invidious has started.
The version is Invidious' own: the date and the short id of the commit.

One patch goes on Invidious, `build/captcha.patch`. Upstream draws the
picture of a clock that a new account's captcha shows by starting a program
through a shell, which this image does not have. The patch has resvg draw it
instead, in the same font, Open Sans. resvg comes from
[divbast/native-tools](https://github.com/divbast/native-tools), which builds
it from source.

The companion is upstream's source at a commit of its master branch, with no
change. Upstream's image compiles it into one program. This image keeps the
source, and runs it with [Deno](https://deno.com), upstream's own release at
the version the companion's Dockerfile names, because YouTube refused the
companion on another build of Deno. Deno's archive is held to the sha256
published beside it, and each module of the companion to its hash in upstream's
`deno.lock`. The lock leaves out about 30 files of types from esm.sh, which
nothing runs.

Two SBOMs in `/usr/local/share/divbast/`, in CycloneDX's format, name what a
scanner does not find by itself, or finds only in part. CI scans both with the
image:

- `sbom.cdx.json`: Invidious, by commit, the libraries linked into it, the
  video players, Crystal, Deno, and resvg with what it is built from. A new
  serious fault in one of these stops an update.
- `companion.cdx.json`: the companion, by commit, and the packages it loads.
  A new fault in one of these is listed, and does not stop an update, because
  only upstream can move those packages.

No SBOM here names the parts of Deno itself, which are V8 and the Rust
libraries in it: Deno's release has no list of them. Nor three of Invidious'
scripts, which upstream keeps without a version: `sse.js`,
`silvermine-videojs-quality-selector` and `videojs-youtube-annotations`.

## The pipeline

Three workflows, each a short caller of divbast/ci's reusable workflow of
the same purpose, at one pinned release of it:

- `build.yml` runs on every pull request, merge queue run, daily slot and
  button run: lint, the image built for amd64 and arm64, the acceptance
  suite against each under Docker and rootless Podman, and the scan. Its
  `required` job is the one check `main`'s ruleset requires. From the daily
  slot and the button it then calls the publish job, which fails until the
  image is ready to publish.
- `renovate.yml` runs Renovate every 6 hours, after every merge, and when
  CI finishes on one of its branches.
- `stall.yml` fails, and GitHub emails you, when a Renovate pull request is
  stuck, or Renovate has stopped running.

### Dependency updates

Renovate opens a pull request for each pin that moves. The DHI images, the
packages in `apt.toml` and the date of DHI's package index move together,
and `apt.lock.json` is worked out again in that pull request. So do Invidious'
commit and `shard.lock`. The others are Crystal, resvg, divbast/ci,
`go.mod`'s `go` line and the tools in `mise.toml`. The companion's commit is
not among them yet. Deno has no version of its own here: it moves with that
commit.

Each green update joins the merge queue of `main`, which tests it on top of
`main` and merges it, while the repository variable `INVIDIOUS_AUTOMERGE` is
`enabled`. Any other value stops queueing from the next run:

    gh variable set INVIDIOUS_AUTOMERGE --body disabled

A new major of divbast/ci and a raise of `go.mod`'s `go` line wait for
approval on the Dependency Dashboard first.

## Development

- `just setup` fetches divbast/ci into `.ci/` at the commit the workflows
  pin, then installs the pinned toolchain from `mise.toml`.
- `just build` builds the image, `localhost/invidious:dev`, without
  verifying the images it builds from; `just ci-tools &&
  .ci/bin/divbast-verify-images` does, with `DHI_USERNAME` and `DHI_TOKEN`
  set.
- `just test` builds, then runs the acceptance suite against the image,
  under `ENGINE`, docker unless it says podman.
- `just lint` runs every lint gate, and needs a running Docker daemon
  logged in to dhi.io, for `docker build --check`.
- `just archive`, then `just scan`, scans the image. The scan reads the
  published image with [skopeo](https://github.com/containers/skopeo),
  which must be on `PATH`.
- `just ci` runs every gate, the scan included. Run it before committing.

The recipes that call GitHub, pinact's and zizmor's, read a fine-grained
personal access token from `GITHUB_TOKEN`: divbast/ci's README says which,
and how to pass it.

## AI/LLM Disclosure

This project was developed with significant LLM involvement. Each git commit contains an `Assisted-by:` tag detailing the particular model/tool used.

## Licence

Copyright 2026 Aryan Ameri.

[AGPL-3.0-only](LICENSES/AGPL-3.0-only.txt)

This project is [REUSE](https://reuse.software/) compliant.
