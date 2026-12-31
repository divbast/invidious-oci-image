<!-- SPDX-License-Identifier: AGPL-3.0-only -->
<!-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee> -->

# invidious-oci-image

[Invidious](https://invidious.io), a web front end for YouTube, and
[its companion](https://github.com/iv-org/invidious-companion), which fetches
the videos, in one image that runs at zero Linux capabilities, with no new
privileges, on a read-only root filesystem as a non-root user, with no shell
in it. It needs a PostgreSQL database beside it.

If you run upstream's images now, go to
[Coming from upstream's compose file](#coming-from-upstreams-compose-file).

| Tag | Follows |
|---|---|
| `ghcr.io/divbast/invidious:latest` | the newest image |
| `ghcr.io/divbast/invidious:<date>-<commit>` | the newest image of one version of Invidious, by the date and the commit it is built from |
| `ghcr.io/divbast/invidious:<date>-<commit>-companion.<commit>` | the same, with one commit of the companion |

## Container Features

| Property | Value |
|---|---|
| Capabilities | none (`--cap-drop ALL`) |
| Privileges | no new ones (`--security-opt no-new-privileges`), under the engine's seccomp filter |
| Root filesystem | read-only |
| User | uid/gid 65532 (`nonroot`) |
| Port | 3000. The companion's, 8282, answers inside the container alone |
| tmpfs required | `/tmp`, which nothing can run from (`--tmpfs /tmp:size=256m,noexec,nosuid,nodev`) |
| Volume | `/config`, required, which holds `config.yml` |
| Processes | PID 1, `divbast-invidious`, and under it Invidious and the companion |
| Outbound network | YouTube and Google, `api.invidious.io`, and your database |
| Shell in image | none |
| Package manager | none |
| Healthy | both programs answer |

## Running

### Compose

Start in a new, empty folder. These lines make two passwords, and the database's
address with one of them in it, in files that the images' user can read:

```bash
mkdir init secrets &&
  (umask 077 &&
    openssl rand -hex 24 > secrets/postgres_password &&
    openssl rand -hex 24 > secrets/invidious_password &&
    printf 'postgres://invidious:%s@postgres:5432/invidious\n' \
      "$(cat secrets/invidious_password)" > secrets/invidious_database_url) &&
  sudo chown 65532:65532 secrets/* &&
  sudo chmod 0400 secrets/*
```

They stop at once if the folders are there already, so they never replace the
passwords of a database you have.

Put this in `init/10-invidious.sql`. It makes a role for Invidious, which can
reach its own database and is no superuser:

```sql
DO $$ BEGIN
  EXECUTE format('CREATE ROLE invidious LOGIN PASSWORD %L',
    rtrim(pg_read_file('/run/secrets/invidious_password'), E'\r\n'));
END $$;
CREATE DATABASE invidious OWNER invidious;
```

It runs only when the database is made, so it has to be there before the first
start. If you forgot it, Invidious cannot sign in to the database: add the file,
and **only while the database is new and empty**, delete it with
`docker compose down --volumes`, and start again.

And this in `compose.yaml`:

```yaml
name: invidious-divbast
services:
  invidious:
    image: ghcr.io/divbast/invidious:latest
    restart: unless-stopped
    user: "65532:65532"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    tmpfs:
      - /tmp:size=256m,noexec,nosuid,nodev
    environment:
      INVIDIOUS_DATABASE_URL_FILE: /run/secrets/invidious_database_url
    secrets:
      - invidious_database_url
    volumes:
      - config:/config
    ports:
      - "127.0.0.1:3000:3000"
    depends_on:
      postgres:
        condition: service_healthy
  postgres:
    image: ghcr.io/divbast/postgres:19
    restart: unless-stopped
    user: "65532:65532"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    tmpfs:
      - /tmp:size=16m,noexec,nosuid,nodev
    shm_size: 256m
    stop_grace_period: 2m
    environment:
      POSTGRES_PASSWORD_FILE: /run/secrets/postgres_password
    secrets:
      - postgres_password
      - invidious_password
    volumes:
      - database:/var/lib/postgresql
      - ./init:/docker-entrypoint-initdb.d:ro
secrets:
  postgres_password:
    file: ./secrets/postgres_password
  invidious_password:
    file: ./secrets/invidious_password
  invidious_database_url:
    file: ./secrets/invidious_database_url
volumes:
  config:
  database:
```

Then start it, and open <http://127.0.0.1:3000>:

```bash
docker compose up -d
```

- **If Docker says that port 3000 is taken**, another Invidious is running, such as
  upstream's. Nothing of it has changed. Stop it first, or bring its accounts here:
  [Coming from upstream's compose file](#coming-from-upstreams-compose-file).
- **Only this computer can open that address.** To reach Invidious from others,
  put a [reverse proxy](#behind-a-reverse-proxy) in front of it. With
  `"3000:3000"` instead, everyone on your network can open it, with no
  encryption, and can make an account.
- **The database has no published port**, so only containers in this file reach
  it.
- **Keep the files in `secrets`.** Compose needs them for each new container.
- **The database** is [divbast's PostgreSQL image](https://github.com/divbast/postgres-oci-image).
  Its README says how to back it up, and how to move to a new major version.

### Accounts

**Anyone who can open the page can make an account.** Make yours first, then
close the door, with two more lines under Invidious' `environment`:

```yaml
      INVIDIOUS_REGISTRATION_ENABLED: "false"
      INVIDIOUS_ADMINS: '["your-user-name"]'
```

The second makes you an administrator, who can change a few settings on the
preferences page. Write the name in small letters, as Invidious stores it, and
only once the account is yours: whoever makes an account of that name is the
administrator. `docker compose up -d` applies both.

### Behind a reverse proxy

Tell Invidious its public address, under its `environment`:

```yaml
      INVIDIOUS_DOMAIN: invidious.example.com
      INVIDIOUS_EXTERNAL_PORT: "443"
      INVIDIOUS_HTTPS_ONLY: "true"
```

With [Caddy](https://caddyserver.com) on the same machine, which gets the
certificate by itself, this is the whole `Caddyfile`:

```text
invidious.example.com {
  reverse_proxy 127.0.0.1:3000
}
```

- **You can then sign in at that address alone**, no longer at
  `http://127.0.0.1:3000`.
- **Browsers will use nothing but HTTPS for a year**, for this name and every
  name under it. `INVIDIOUS_HSTS: "false"` keeps Invidious from asking for that.
- For an instance that is open to everyone, read
  [upstream's advice](https://docs.invidious.io/installation/#post-install-configuration)
  too. Leave out what it says of `public_url`: this image passes on what is for
  the companion by itself.

### Podman

Podman keeps the passwords as secrets of its own. These lines work with rootless
Podman, in a folder that has `init/10-invidious.sql` from [above](#compose):

```bash
podman network create invidious &&
  openssl rand -hex 24 | podman secret create postgres_password - &&
  openssl rand -hex 24 | podman secret create invidious_password - &&
  printf 'postgres://invidious:%s@postgres:5432/invidious\n' \
    "$(podman secret inspect --showsecret --format '{{.SecretData}}' invidious_password)" |
  podman secret create invidious_database_url -
podman run -d --name postgres --network invidious \
  --cap-drop ALL --read-only --read-only-tmpfs=false \
  --security-opt no-new-privileges \
  --user 65532:65532 \
  --tmpfs /tmp:size=16m,noexec,nosuid,nodev \
  --shm-size 256m --stop-timeout 120 \
  --secret postgres_password --secret invidious_password \
  -e POSTGRES_PASSWORD_FILE=/run/secrets/postgres_password \
  -v invidious-database:/var/lib/postgresql \
  -v "$PWD/init:/docker-entrypoint-initdb.d:ro,Z" \
  --health-cmd '["/usr/local/bin/divbast-postgres","health"]' \
  --health-start-period 60s \
  ghcr.io/divbast/postgres:19
podman run -d --name invidious --network invidious \
  --cap-drop ALL --read-only --read-only-tmpfs=false \
  --security-opt no-new-privileges \
  --user 65532:65532 \
  --tmpfs /tmp:size=256m,noexec,nosuid,nodev \
  --secret invidious_database_url \
  -e INVIDIOUS_DATABASE_URL_FILE=/run/secrets/invidious_database_url \
  -v invidious-config:/config \
  -p 127.0.0.1:3000:3000 \
  --health-cmd '["/usr/local/bin/divbast-invidious","health"]' \
  --health-start-period 60s \
  ghcr.io/divbast/invidious:latest
```

Podman does not read the health check from the image, so `--health-cmd` gives
it. Without `--read-only-tmpfs=false`, Podman adds writable folders beside the
read-only root.

- **After a reboot nothing starts them again** until you write
  [Quadlet files](https://docs.podman.io/en/latest/markdown/podman-systemd.unit.5.html)
  for them.
- **The sections below give their commands for Compose.** With Podman, a setting is
  one more `-e`. To add one, or to run a newer image after `podman pull`, remove the
  container with `podman rm --force invidious` and run its `podman run` again: the
  volumes keep your data.

## Settings

| Variable | Meaning |
|---|---|
| `INVIDIOUS_DATABASE_URL_FILE` or `INVIDIOUS_DATABASE_URL` | The database's address. Required, unless `config.yml` has it |
| `INVIDIOUS_<NAME>` | Any setting of [Invidious' own](https://github.com/iv-org/invidious/blob/master/config/config.example.yml) that stands at the start of a line there, in capitals |
| `INVIDIOUS_<NAME>_FILE` | A file that holds the setting |
| `RESTART_INTERVAL` | How often to [restart Invidious](#restarts-and-health), such as `24h`. If not set, or `0`, the image does not do so |
| `YOUTUBE_SESSION_COOKIES`, `YOUTUBE_SESSION_COOKIES_FILE` | The cookies of a YouTube account, for the companion. **They appear in the log in plain text** |
| `PROXY`, `PROXY_FILE` | A proxy for what the companion asks YouTube. **It appears in the log in plain text**, with its password. Invidious' own requests need `INVIDIOUS_HTTP_PROXY` |
| the companion's other settings | [By variable](https://github.com/iv-org/invidious-companion/wiki/Environment-variables) alone, not by its TOML file |
| `TZ`, `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY` | Go to both programs |

**The companion prints all its settings when it starts**, as it does in
upstream's image. `YOUTUBE_SESSION_COOKIES`, `PROXY` and the key it shares with
Invidious are among them, also when they are given as `_FILE`, so whoever can
read the container's log can use your YouTube account and your proxy. Keep the
log private, and never post it whole.

- **A variable and its `_FILE` form** cannot both be set.
- **Invidious reads each value as YAML**, one from a file too. Keep to letters and
  digits in a password: a ` #` cuts the value short, and with an `@` at its start
  or a `: ` in it Invidious does not start, and prints the value in the log.
- **A setting with parts** is written as in
  `INVIDIOUS_DEFAULT_USER_PREFERENCES: '{quality: sabr, dark_mode: dark}'`.
- **The image sets some itself**, such as the ports, and refuses to start when you
  do. The log says which one, and why.
- **`SERVER_ENABLE_METRICS` has no use here.** The companion then has a page at
  `/metrics`, but Invidious does not pass it on.

### The config file

On the first start the image writes `config.yml` into the volume, with a random
`hmac_key`. One that is there already is never changed by the image. A variable
wins over the file.

**When an administrator saves the preferences page, Invidious writes all its
settings into that file**, those from variables too. The database's password is
then in it in plain text, and so are the other secrets. Only uid 65532 can read
the file, but treat the volume, and each copy of it, as you treat the passwords.
A variable you take out later goes on from the file: to end an administrator's
rights, take the name out of `admins` there too.

What was saved is lost at the next start in two cases: a variable sets the same
thing, or `INVIDIOUS_CONFIG` or `INVIDIOUS_CONFIG_FILE` gives Invidious another
file to read.

To edit the file of the Compose example, stop Invidious first, or a save on that
page can undo your change:

```bash
docker compose stop invidious
docker run --rm -it --user 65532:65532 --volume invidious-divbast_config:/config \
  docker.io/library/busybox vi /config/config.yml
docker compose start invidious
```

### A companion of your own

To use one that runs elsewhere, name it, and give Invidious its key of 16 letters
and digits:

```yaml
      INVIDIOUS_INVIDIOUS_COMPANION: '[{private_url: "http://my-companion:8282/companion"}]'
      INVIDIOUS_INVIDIOUS_COMPANION_KEY_FILE: /run/secrets/companion_key
```

Add `companion_key` to both lists of `secrets`, as the database's address is there.
Without a key Invidious ends at each start, and the log says why.

The image's own is then not started, and the log says so. There is no way to run
without any companion. `http://localhost:8282/companion` always means the
image's own, so with host networking yours needs another port.

## Operating

### Restarts and health

- **When one of the two programs ends**, it is started again, after a second at
  first and up to a minute when it keeps ending. The other goes on. So Invidious
  may start before its database: it is tried again until the database answers.
- **Upstream says that Invidious must be restarted at least once a day. The image
  does not do this by itself.** `RESTART_INTERVAL=24h` turns it on. A video that
  is playing may stop then. Only Invidious is restarted: the companion would lose
  the token it got from YouTube, and videos may fail until it has a new one.
- **The health check asks both programs**, and prints one line for each that is
  down. **It does not see a database that goes away** while Invidious runs: the
  pages then show an error, and the container stays healthy.

### Memory

Upstream asks for 2 GB of free memory for the two programs. In our tests
Invidious took about 150 MB after two hours of light use, and the companion about
500 MB.

`/tmp` takes memory as it fills. The companion keeps there, for an hour, what
YouTube says of each video. 256 MB is enough for about 4,000 videos an hour. When
it is full, the companion ends at each new video: the log says `database or disk
is full`. Give it more then, in the `tmpfs` line.

### Updating

Write down what you run now, so that you can go back:

```bash
docker compose exec invidious divbast-invidious version --pair
```

The next command updates PostgreSQL too, within its major version, so read
[its release notes](https://www.postgresql.org/docs/release/) first. Then update:

```bash
docker compose pull && docker compose up -d
```

Nothing in the build can tell whether a video plays, since that needs YouTube. If
an update breaks it, put what the first command printed in place of `latest`.

**Only when Invidious' release notes ask for a migration**, back up the database
and run this, which upstream calls beta:

```bash
docker compose stop invidious
docker compose run --rm --entrypoint /usr/local/bin/divbast-invidious invidious migrate
docker compose up -d
```

### Backups

Accounts, subscriptions and playlists are in the database `invidious`. Back it up
as [the PostgreSQL image's README](https://github.com/divbast/postgres-oci-image#backups)
says, with `invidious` in place of `app`. This copies the config file, which may
hold passwords:

```bash
docker compose cp invidious:/config/config.yml config.yml.backup
```

## When a video does not play

YouTube changes often, and a video can fail although its page works: the player
stops, or the log says `403`. Upstream's image has the same fault
([iv-org/invidious-companion#413](https://github.com/iv-org/invidious-companion/issues/413)).

The companion needs a token from YouTube, and some days it gets none, or one that
YouTube then refuses. **Without a good one downloads, the DASH player, which is the
one Invidious starts with, and the companion's captions fail.** While there is none
at all, Invidious shows the SABR player in place of DASH by itself. The log says
`Successfully generated PO token` once there is one, a minute or so after the
start. Try these, in this order:

1. **The SABR player**, which needs neither the companion nor the token. On the
   preferences page, choose `SABR (experimental)` as the preferred video quality,
   or add `&quality=sabr` to the video's address. For visitors and new accounts, set
   `INVIDIOUS_DEFAULT_USER_PREFERENCES: '{quality: sabr}'`. An account you have
   already keeps its own choice.
2. **DASH with another video**, or with this one after an hour: the companion keeps
   YouTube's answer that long, unless you restart the container. Or `medium` as the
   quality, with `Proxy videos` turned on.
3. **A download** last: it needs the token in every case.

If YouTube says `Sign in to confirm you're not a bot`, it refuses your address. A
proxy with another address, in [`PROXY`](#settings), can help, or a new address from
your provider. Neither is sure to:
[upstream says what else to try](https://docs.invidious.io/youtube-errors-explained/).

## Coming from upstream's compose file

This is for [upstream's compose file](https://docs.invidious.io/installation/#docker-compose-method-production),
with its services `invidious`, `companion` and `invidious-db`. Your database stays
where it is, and nothing here changes it but Invidious itself.

**If you change only the image's name**, the container does not start: it wants a
volume at `/config`. With a volume and the rest as it was, Invidious goes on using
your `companion` container, the image's own is not started, and what an
administrator saves is lost at the next start. The log says both. Docker also calls
the container unhealthy, since the file's health check starts `wget`, which this
image does not have.

Work in the folder of your compose file, and keep a copy of that file. To go back,
put the copy in its place and run `docker compose up -d`.

1. Back up the database:

   ```bash
   (umask 077 && docker compose exec -T invidious-db \
     pg_dump --username=kemal --format=custom invidious > invidious.dump.new &&
     mv invidious.dump.new invidious.dump)
   ```

2. Make the folder `invidious-config`, and in it a file `config.yml` with what
   stands under `INVIDIOUS_CONFIG: |` in your compose file, moved to the left so
   that `db:` starts its line. Leave out the two companion settings,
   `invidious_companion:` with its `private_url` line, and
   `invidious_companion_key:`. Keep `hmac_key` as it is. For example:

   ```yaml
   db:
     dbname: invidious
     user: kemal
     password: kemal
     host: invidious-db
     port: 5432
   check_tables: true
   hmac_key: "<yours>"
   modified_source_code_url: "https://github.com/divbast/invidious-oci-image"
   ```

   The last line is new. It has the foot of each page link to the source of this
   image. Then give the file to the image's user:

   ```bash
   sudo chown -R 65532:65532 invidious-config && sudo chmod 0600 invidious-config/config.yml
   ```

3. Remove the companion's container, which holds nothing you need:

   ```bash
   docker compose rm --stop --force companion
   ```

4. In the compose file, delete the service `companion` and the volume
   `companioncache`, and put this in place of the service `invidious`. If you had
   settings for the companion, other than `SERVER_SECRET_KEY`, add them as
   `environment`. Carry over what else you had added to `invidious`, such as
   networks, labels, another port or limits on the log. Leave `invidious-db` as it is.

   ```yaml
     invidious:
       image: ghcr.io/divbast/invidious:latest
       restart: unless-stopped
       user: "65532:65532"
       read_only: true
       cap_drop: [ALL]
       security_opt: ["no-new-privileges:true"]
       tmpfs:
         - /tmp:size=256m,noexec,nosuid,nodev
       volumes:
         - ./invidious-config:/config
       ports:
         - "127.0.0.1:3000:3000"
       depends_on:
         - invidious-db
   ```

5. Start it with `docker compose up -d`, and sign in: your account and your
   subscriptions are there.

## What differs from upstream's images

- **One container** in place of two. Invidious and the companion get a new key for
  each other at every start, unless you set `INVIDIOUS_INVIDIOUS_COMPANION_KEY`.
- **A volume at `/config`** is required, so what an administrator saves is kept.
- **Invidious always listens on port 3000**, whatever `config.yml` says. Neither
  program listens on a Unix socket or takes a TLS certificate.
- **The companion reads less.** Upstream lets it read every file, in a container of
  its own. Here it runs as the same user as Invidious, and it runs code that comes
  from YouTube. So Deno, which runs it, lets it read its own folder and its cache
  alone, and not Invidious' settings. That limit is Deno's, and there is no second
  one behind it. The companion can still reach the database's port, where it needs
  the password.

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
images are, with upstream's build command and two more link flags, which make the
table of the libraries' functions read-only once Invidious has started. The
compiler is the official release of [Crystal](https://crystal-lang.org), whose
archive is held to its sha256. Upstream links every library into the program. This image loads DHI's packages
instead, which DHI patches and a scanner sees.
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
`deno.lock`.

Two SBOMs in `/usr/local/share/divbast/`, in CycloneDX's format, name what a
scanner does not find by itself, or finds only in part. CI scans both with the
image:

- `sbom.cdx.json`: Invidious, by commit, the libraries linked into it, the
  video players, Crystal, Deno, and resvg with what it is built from. A new
  serious fault in one of these stops an update.
- `companion.cdx.json`: the companion, by commit, and the packages it loads.
  A new fault in one of these is listed, and does not stop an update, because
  only upstream can move those packages.

No SBOM lists the parts of Deno itself, since its release has no list of them.

## The pipeline

Three workflows, each a short caller of divbast/ci's reusable workflow of
the same purpose, at one pinned release of it:

- `build.yml` runs on every pull request, merge queue run, daily slot and
  button run: lint, the image built for amd64 and arm64, the acceptance
  suite against each under Docker and rootless Podman, and the scan. Its
  `required` job is the one check `main`'s ruleset requires. A merge never
  publishes: the daily slot publishes `main` when it has moved since the last
  image, and the button, a run by hand from `main`, publishes at once.
- `renovate.yml` runs Renovate every 6 hours, after every merge, and when
  CI finishes on one of its branches.
- `stall.yml` fails, and GitHub emails you, when a Renovate pull request is
  stuck, or Renovate has stopped running.

### Dependency updates

Renovate opens a pull request for each pin that moves. The DHI images, the
packages in `apt.toml` and the date of DHI's package index move together,
and `apt.lock.json` is worked out again in that pull request. So do Invidious'
commit and `shard.lock`. The others are the companion's commit, Crystal, resvg,
the PostgreSQL image the tests run, divbast/ci, `go.mod`'s `go` line and the tools
in `mise.toml`. Deno has no version of its own here: it moves with the
companion's commit.

Each green update joins the merge queue of `main`, which tests it on top of
`main` and merges it, while the repository variable `INVIDIOUS_AUTOMERGE` is
`enabled`. Any other value stops queueing from the next run:

    gh variable set INVIDIOUS_AUTOMERGE --body disabled

A new major of divbast/ci, Crystal or PostgreSQL and a raise of `go.mod`'s `go`
line wait for approval on the Dependency Dashboard first.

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
