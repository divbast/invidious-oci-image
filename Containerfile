# SPDX-License-Identifier: AGPL-3.0-only
# SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

# The commit of Invidious' master branch the image is built from. The
# image's version is Invidious' own, which the build reads from the source.
ARG INVIDIOUS_COMMIT=1ee5530ccedf75aa52080643df472249d0807105
# Crystal, the compiler: the version of its release, and the SHA-256 of its
# archive for each architecture. The build fails unless both name one
# version.
ARG CRYSTAL_X86_64=1.22.3@a4dafcc638cb4581c77d711180f1116a9f41b420c071b7fc61cdc35381546ab5
ARG CRYSTAL_AARCH64=1.22.3@02910ae35115126646d69f8cdfc74032593435979d686bd3cdc906db8fe90766

# The runtime: DHI's static image with glibc, on Debian 13, with no shell
# and no package manager, its nonroot user 65532, and nothing else but
# glibc, libgcc, CA certificates and time zones, each listed in
# /var/lib/dpkg/status.d. Every stage is made from a DHI image but resvg's,
# which is divbast's own. Before anything is built, CI verifies Docker's
# signature on each DHI image, and GitHub's attestation of resvg's.
FROM dhi.io/static:20250419-glibc-debian13@sha256:d0c4f2aa83bcc606bbad05545c3733ae4f78ce3fada63222df6ccecf08c4fb55 AS runtime

# The tools the build stages below use, from DHI's own repository alone:
# Debian's sources are deleted first, so apt takes nothing DHI does not
# build. They are apt.toml's toolchain stage, installed by ci's apt-locked
# at exactly the builds and sha256s apt.lock.json locks for the
# architecture.
FROM dhi.io/python:3.15.3-debian13-dev@sha256:ce53f8fe77aff375d3ca8559a83d6adbba4ff29b5f9d9e7835a2cb52ab49816d AS toolchain
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
ARG TARGETARCH
# divbast-ci is the named build context ci's builds pass, which hadolint cannot know
# hadolint ignore=DL3022
COPY --from=divbast-ci share/apt-lock/apt-locked /usr/local/bin/
COPY apt.lock.json /tmp/
RUN rm /etc/apt/sources.list.d/debian.sources; \
    apt-locked install toolchain; \
    rm -rf /var/lib/apt/lists/*

# Crystal's own archive, held to its SHA-256. The architecture's ARG is
# found by the name the kernel gives the machine, x86_64 or aarch64, which
# the archive's name has too.
FROM toolchain AS crystal
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
ARG CRYSTAL_X86_64
ARG CRYSTAL_AARCH64
RUN if [[ "${CRYSTAL_X86_64%@*}" != "${CRYSTAL_AARCH64%@*}" ]]; then \
        echo "ERROR: CRYSTAL_X86_64 names Crystal ${CRYSTAL_X86_64%@*}, and CRYSTAL_AARCH64 ${CRYSTAL_AARCH64%@*}: they must be one version" >&2; \
        exit 1; \
    fi; \
    machine=$(uname -m); \
    pin="CRYSTAL_${machine^^}"; \
    pin=${!pin}; \
    version=${pin%@*}; \
    curl -fsSL --retry 3 -o /tmp/crystal.tar.gz \
        "https://github.com/crystal-lang/crystal/releases/download/${version}/crystal-${version}-1-linux-${machine}.tar.gz"; \
    echo "${pin#*@}  /tmp/crystal.tar.gz" | sha256sum --check --strict; \
    install -d /opt/crystal; \
    tar -xzf /tmp/crystal.tar.gz -C /opt/crystal --strip-components=1 --no-same-owner; \
    rm /tmp/crystal.tar.gz; \
    /opt/crystal/bin/crystal --version

# Invidious' source, at the pinned commit, and the Crystal libraries its
# shard.lock names. git and not an archive, since the build reads its
# version and its branch from the repository: the commit is checked out as
# master, the branch it comes from, which Invidious shows in its footer.
# The libraries come from their own repositories by the version tags
# shard.lock names, which holds no checksums.
FROM crystal AS source
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
ARG INVIDIOUS_COMMIT
ENV PATH=/opt/crystal/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
WORKDIR /invidious
RUN git init -q .; \
    git fetch -q --depth 1 https://github.com/iv-org/invidious.git "${INVIDIOUS_COMMIT}"; \
    git checkout -q -B master FETCH_HEAD; \
    head=$(git rev-parse HEAD); \
    if [[ "${head}" != "${INVIDIOUS_COMMIT}" ]]; then \
        echo "ERROR: the source is at ${head}, not at ${INVIDIOUS_COMMIT}" >&2; \
        exit 1; \
    fi; \
    shards install --production

# Invidious, built with upstream's own command, less --static: it links the
# libraries the closure stage takes from DHI. The compiler runs upstream's
# two scripts, which fetch the video players from the npm registry and
# check each against a checksum in the source. Crystal's archive links its
# garbage collector, libgc, in. Invidious saves its settings to
# config/config.yml in its own folder, so that is a link into the volume.
# The packages' files keep no owner and no mode of their own. /app/VERSION
# is the version upstream's code puts together from the same two git
# commands, and must be in the program word for word. One patch goes on
# first: the captcha is drawn by resvg, started directly, where upstream
# starts another program through a shell. git apply takes the patch whole,
# or fails the build when upstream has changed the lines.
#
# One thing is added to upstream's link flags: relro and now have the loader
# find every function when Invidious starts, and then make the table of
# their addresses read-only, so a memory fault cannot be used to put another
# address there. gcc turns on only part of that by itself.
#
# The Crystal libraries are linked in, so the licence texts of each ship too,
# from its own source, under any of the names such a text goes by, in a
# folder or not. The build fails on a library that has none; a NOTICE ships
# too, but is not one.
FROM source AS build
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
COPY build/captcha.patch /tmp/
RUN git apply --verbose /tmp/captcha.patch; \
    crystal build ./src/invidious.cr --release --warnings all --link-flags "-lxml2 -llzma -Wl,-z,relro,-z,now"
RUN --network=none day=$(git log -1 --format=%cs); \
    commit=$(git rev-list HEAD --max-count=1 --abbrev-commit); \
    version="${day//-/.}-${commit}"; \
    if ! strings invidious | grep -cxF "${version}"; then \
        echo "ERROR: the program does not hold the version ${version}: see how src/invidious.cr makes it now" >&2; \
        exit 1; \
    fi; \
    install -d /out/app/invidious/config; \
    cp -a invidious locales assets LICENSE /out/app/invidious/; \
    cp -a config/sql /out/app/invidious/config/; \
    ln -s /config/config.yml /out/app/invidious/config/config.yml; \
    echo "${version}" >/out/app/VERSION; \
    chown -R -h 0:0 /out/app; \
    chmod -R u=rwX,go=rX /out/app; \
    shopt -s nullglob nocaseglob; \
    for lib in lib/*/; do \
        doc="/out/usr/local/share/doc/invidious/$(basename "${lib}")"; \
        install -d "${doc}"; \
        for text in "${lib}"*licen[cs]e* "${lib}"*copying* "${lib}"*copyright* "${lib}"notice*; do \
            cp -RL --no-preserve=mode "${text}" "${doc}/"; \
        done; \
        if [[ -z "$(find "${doc}" -type f -size +0 ! -iname 'notice*')" ]]; then \
            echo "ERROR: ${lib} holds no licence text to ship" >&2; \
            exit 1; \
        fi; \
    done

# The libraries Invidious loads, and Open Sans: apt.toml's closure stage,
# downloaded by apt-locked at exactly the builds and sha256s apt.lock.json
# locks for the architecture. divbast-apt-lock resolved them against this
# runtime, and checked every package's relations then. Each .deb is unpacked
# into /out with its control file in /var/lib/dpkg/status.d and its md5sums
# beside it, so scanners list the package and know its files, which /lists
# names for the prune stage. No maintainer script runs, and none is needed:
# the libraries are found in the loader's default directories.
FROM toolchain AS closure
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
ARG TARGETARCH
RUN apt-locked download closure /tmp/debs; \
    install -d /out/var/lib/dpkg/status.d /lists; \
    for deb in /tmp/debs/*.deb; do \
        name=$(dpkg-deb -f "${deb}" Package); \
        dpkg-deb -x "${deb}" /out; \
        dpkg-deb -f "${deb}" >"/out/var/lib/dpkg/status.d/${name}"; \
        rm -rf /tmp/ctl; \
        dpkg-deb -e "${deb}" /tmp/ctl; \
        if [[ -f /tmp/ctl/md5sums ]]; then cp /tmp/ctl/md5sums "/out/var/lib/dpkg/status.d/${name}.md5sums"; fi; \
        dpkg-deb --fsys-tarfile "${deb}" | tar -t \
            | sed -n -e '/\/$/d' -e '/^\.\/usr\/share\/\(man\|lintian\|bug\)\//d' -e 's/^\.//p' >"/lists/${name}"; \
    done; \
    rm -rf /out/usr/share/man /out/usr/share/lintian /out/usr/share/bug /tmp/ctl /tmp/debs /var/lib/apt/lists/*

# resvg, which draws the captcha: divbast/native-tools' carrier image, which
# holds the program and the licences of what it is built from. It loads
# nothing but the runtime's glibc and libgcc.
FROM ghcr.io/divbast/resvg:latest AS resvg

# Only the packages the image uses ship. Invidious and resvg each stand
# beside them as a package of one file, so prune.sh keeps them and every
# package that ships a library they load, traced by the runtime's own
# loader in a chroot of the image's tree, and deletes the rest, with their
# status.d entries: no list here names a library. Open Sans is a font, which
# nothing loads, so it is named. A library loaded only at run time, with
# dlopen, would not be seen; neither program loads one. What is kept and
# dropped goes to the build log. A file the runtime has too fails the
# build, so no package replaces one of the runtime's. Every setuid and
# setgid bit goes: the image runs with no new privileges, and none is of
# use.
FROM closure AS prune
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
COPY --from=runtime / /check/
COPY --from=build /out/ /out/
COPY --from=resvg /resvg /out/usr/local/bin/resvg
COPY --from=resvg /doc/resvg /out/usr/local/share/doc/resvg
COPY build/prune.sh /usr/local/bin/prune
RUN --network=none find /out ! -type d -printf '%P\n' >/tmp/added; \
    while read -r f; do \
        if [[ -e "/check/${f}" || -L "/check/${f}" ]]; then \
            echo "ERROR: the packages would replace the runtime's own /${f}" >&2; \
            exit 1; \
        fi; \
    done </tmp/added; \
    echo /app/invidious/invidious >/lists/invidious; \
    echo /usr/local/bin/resvg >/lists/resvg; \
    cp -a /out/. /check/; \
    cp /usr/bin/env /check/tmp/env; \
    prune /check /out /lists invidious resvg fonts-open-sans; \
    find /out ! -type l -perm /6000 -exec chmod ug-s {} +; \
    rm -rf /check /tmp/added

# Every ELF file the image adds to the runtime, traced by the runtime's own
# loader in a chroot of the image's tree, finds every library it needs, so
# a missing one fails the build and not a user's start, as does a trace
# that found no file to check; and no file in the tree is setuid or setgid.
# The image takes /out from here, so nothing ships unchecked. The folder
# for the volume is empty, and belongs to the image's user, from which a
# new named volume takes its owner.
#
# Then the captcha's numbers are drawn in that tree, as the image's user,
# with resvg and its arguments as the patched source gives them, and the
# source's own <text> elements. resvg draws a clock without numbers when it
# has no font for them, and still exits 0: it only says so on stderr. So
# anything it writes there fails the build, and so does a picture that is
# the same as one drawn from the SVG without its <text> elements, should
# resvg stop saying it.
FROM prune AS libcheck
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
COPY --from=runtime / /check/
RUN --network=none cp -a /out/. /check/; \
    cp /usr/bin/env /check/tmp/env; \
    interp=$(readelf -lW /check/app/invidious/invidious | sed -n 's/.*Requesting program interpreter: \(.*\)\]$/\1/p'); \
    printf '\177ELF' >/tmp/elf; \
    files=0; \
    : >/tmp/missing; \
    find /out -type f -printf '%P\0' >/tmp/added; \
    while IFS= read -r -d '' f; do \
        cmp -s -n 4 "/check/${f}" /tmp/elf || continue; \
        dynamic=$(readelf -d "/check/${f}" 2>/dev/null || true); \
        [[ "${dynamic}" == *"(NEEDED)"* ]] || continue; \
        files=$((files + 1)); \
        if ! chroot /check /tmp/env LD_TRACE_LOADED_OBJECTS=1 "${interp}" "/${f}" >/tmp/list 2>&1; then \
            echo "/${f}: the loader failed on it" >>/tmp/missing; \
            sed "s|^|/${f}: |" /tmp/list >>/tmp/missing; \
        fi; \
        grep 'not found' /tmp/list | sed "s|^|/${f}: |" >>/tmp/missing || true; \
    done </tmp/added; \
    if [[ -s /tmp/missing ]]; then \
        sort -u /tmp/missing >&2; \
        echo "ERROR: these files need libraries the image does not ship" >&2; \
        exit 1; \
    fi; \
    if ((files == 0)); then \
        echo "ERROR: no ELF file that names a library was found, so nothing was checked" >&2; \
        exit 1; \
    fi; \
    echo "${files} ELF files find every library they need"; \
    find /check -xdev ! -type l -perm /6000 -printf '/%P\n' >/tmp/setid; \
    if [[ -s /tmp/setid ]]; then \
        sed 's/^/ERROR: setuid or setgid: /' /tmp/setid >&2; \
        exit 1; \
    fi; \
    rm /check/tmp/env /tmp/added /tmp/elf /tmp/list /tmp/missing /tmp/setid; \
    install -d -m 0700 /volumes/config
COPY --from=build /invidious/src/invidious/user/captcha.cr /tmp/
RUN --network=none python3 -I - <<'EOF'
import json, re, subprocess, sys

source = open("/tmp/captcha.cr").read()
call = re.search(r'Process\.run\("(/[^"]+)", (\[[^\]]*\])', source)
numbers = re.findall(r"<text .*</text>", source)
if not call or not numbers:
    sys.exit("ERROR: captcha.cr holds no call of a program with a list of arguments, or no <text>")


def draw(elements):
    svg = '<svg viewBox="0 0 100 100" width="200px" height="200px">' + "".join(elements) + "</svg>"
    drawn = subprocess.run(
        ["chroot", "--userspec=65532:65532", "/check", call[1], *json.loads(call[2])],
        input=svg.encode(), capture_output=True,
    )
    if drawn.returncode or drawn.stderr or not drawn.stdout.startswith(b"\x89PNG"):
        sys.exit(f"ERROR: {call[1]} did not draw the captcha: exit {drawn.returncode}, {drawn.stderr.decode()}")
    return drawn.stdout


if draw(numbers) == draw([]):
    sys.exit(f"ERROR: {call[1]} drew the captcha without its numbers, and said nothing")
print(f"{call[1]} draws the captcha's {len(numbers)} numbers")
EOF

# divbast-invidious, the image's own command, from this repository's Go
# code, static, on the standard library alone. The acceptance suite is the
# test module's, which the build never reads.
FROM dhi.io/golang:1.27.5-debian13-dev@sha256:6d6c36cd73b3d39f751174fc4bb75884085d6c69ab8d2f07be4ec571baa4c3eb AS launcher
SHELL ["/bin/bash", "-euo", "pipefail", "-c"]
WORKDIR /src
COPY go.mod ./
COPY cmd/divbast-invidious/ cmd/divbast-invidious/
RUN --network=none CGO_ENABLED=0 GOFLAGS=-mod=readonly GOTOOLCHAIN=local \
    go build -trimpath -ldflags="-s -w" -o /out/divbast-invidious ./cmd/divbast-invidious

FROM runtime

# Root-owned, and never written. The packages come from the stage that
# checked them, with their entries in /var/lib/dpkg/status.d.
COPY --from=libcheck /out /
COPY --from=launcher /out/divbast-invidious /usr/local/bin/divbast-invidious
COPY --from=libcheck --chown=65532:65532 /volumes/ /

# The licences of what the image ships beyond its base, by SPDX id. This
# repository's and Invidious' own is AGPL-3.0-only. The rest are those of
# the Go standard library (BSD-3-Clause); of what is linked into Invidious,
# which is the Crystal libraries of its shard.lock, as each one's LICENSE
# gives it, Crystal's standard library (Apache-2.0) and its garbage
# collector (Boehm-GC); of the scripts, styles and fonts under assets/, as
# their headers and Invidious' own licences page give them; of resvg and
# the crates linked into it, as the carrier's SBOM gives them; and of each
# added package, as its copyright file gives them for the library or font it
# ships.
# Terms of a package's packaging, tests and build scripts are not among
# them. libsqlite3-0, whose file says public domain, has no id here. Which
# file of a package carries which licence is in
# /usr/share/doc/<package>/copyright. The licence texts of the crates are in
# /usr/local/share/doc/resvg, and those of the Crystal libraries in
# /usr/local/share/doc/invidious.
LABEL org.opencontainers.image.source="https://github.com/divbast/invidious-oci-image" \
    org.opencontainers.image.url="https://github.com/divbast/invidious-oci-image" \
    org.opencontainers.image.title="invidious" \
    org.opencontainers.image.description="Invidious, a web front end for YouTube, with no shell" \
    org.opencontainers.image.licenses="AGPL-3.0-only AND 0BSD AND Apache-2.0 AND Boehm-GC AND BSD-2-Clause AND BSD-3-Clause AND GPL-3.0-only AND ISC AND MIT AND Unicode-3.0 AND Zlib AND (0BSD OR Apache-2.0 OR MIT) AND (Apache-2.0 OR MIT) AND (Apache-2.0 OR MIT OR Zlib) AND (BSD-3-Clause OR GPL-2.0-only) AND (BSD-3-Clause WITH PCRE2-exception) AND (MIT OR Unlicense)"

EXPOSE 3000
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/divbast-invidious", "serve"]
