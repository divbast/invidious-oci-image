# SPDX-License-Identifier: AGPL-3.0-only
# SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

"""Write the image's two CycloneDX SBOMs, for the scan to read.

The Containerfile's sbom stage runs this. sbom.cdx.json names Invidious, by
commit; the Crystal libraries linked into it, by the commits shards fetched;
the video players' files; Crystal, and the garbage collector its archive
links in; Deno; and what resvg's own SBOM lists, as it is there.
companion.cdx.json names the companion, by commit, and every package whose
modules it loads. It is a file of its own because the scan only lists the
faults in it: this repository does not change what the companion loads.

deno.lock is not read here: it goes on naming packages that upstream has
stopped using, and an SBOM of those would report faults in code that the
image does not hold. ``deno info`` gives the modules the companion loads, at
the versions deno.lock holds them to.

Each component has a package URL, and a CPE where advisories are published
under one. It fails, with one line, when a list it reads is empty, when the
companion's cache holds a module that is not listed, and when a module's
address does not say which package it is of.
"""

import argparse
import json
import re
import subprocess
import sys
from pathlib import Path
from typing import Any
from urllib.parse import quote

# A component, a carrier's SBOM, and what deno info prints: JSON objects
type Component = dict[str, Any]

SHARD = re.compile(r"^  (\S+):\n    git: https://github\.com/(\S+)\.git\n    version: (\S+)$", re.MULTILINE)
PLAYER = re.compile(r"""^version: ["']?([^\s"']+)["']?$""", re.MULTILINE)

# Where the companion's modules come from, by the start of their address
JSR = re.compile(r"https://jsr\.io/(?P<name>@[^/]+/[^/]+)/(?P<version>[^/_]+)/")
GITHUB = re.compile(r"https://cdn\.jsdelivr\.net/gh/(?P<name>[^/]+/[^/@]+)@(?P<version>[^/]+)/")
NPM = re.compile(
    r"https://(?:cdn\.jsdelivr\.net/npm|esm\.sh(?:/v\d+)?)/(?P<name>(?:@[\w.~-]+/)?[\w.~-]+)@(?P<version>[^/?&]+)",
)
# deno.land, and any host upstream may add: <name>@<version>, in any folder.
# Not the two hosts above: what they serve is on npm or GitHub, so an address
# of theirs in a form not known here must be read by a person, or a fault
# published under the package's name there would be missed
OTHER = re.compile(
    r"(?P<origin>https://(?!esm\.sh/|cdn\.jsdelivr\.net/)[^/]+/(?:[^?]*?/)??(?P<name>(?:@[^/]+/)?[^/@?]+)@v?(?P<version>[^/?&]+))",
)

# The packages that are on npm too, by their names there: some advisories
# are published under that name alone, and others under the CPE alone
ON_NPM = {
    "@hono/hono": "hono",
    "@luanrt/googlevideo": "googlevideo",
    "LuanRT/YouTube.js": "youtubei.js",
    "zod": "zod",
}

# What Deno writes at the end of each file of its cache, and the address
# there of jsr.io's lists of a package's versions and of a version's files
CACHED = re.compile(r'// denoCacheMetadata=.*"url":"([^"]+)"')
JSR_LIST = re.compile(r"https://jsr\.io/@[^/]+/[^/]+/(?:[^/]+_)?meta\.json")


class SBOMError(Exception):
    """A reason the SBOM cannot be written."""


def component(name: str, version: str, purl: str, cpe: str = "") -> Component:
    """Return a component, with the CPE of the vendor and product cpe names."""
    if not name or not version:
        msg = f"a component has no name or no version: {name!r} {version!r}"
        raise SBOMError(msg)
    named: Component = {"type": "library", "name": name, "version": version, "purl": purl}
    if cpe:
        named["cpe"] = f"cpe:2.3:a:{cpe}:{version}:*:*:*:*:*:*:*"
    return named


def npm(name: str, version: str) -> Component:
    """Return a package of the npm registry."""
    return component(name, version, f"pkg:npm/{quote(name, safe='/')}@{version}")


def module(url: str) -> list[Component]:
    """Return the package a module of the companion is part of, by its address.

    jsr.io and deno.land have no package URL type of their own, so their
    packages are matched by CPE: @hono/hono is hono:hono there, and zod is
    zod:zod. A package that is on npm too is named a second time, as there.
    """
    named = address(url)
    if on_npm := ON_NPM.get(named["name"]):
        return [named, npm(on_npm, named["version"].removeprefix("v").removesuffix("-deno"))]
    return [named]


def address(url: str) -> Component:
    """Return the one component a module's address names."""
    if m := JSR.match(url):
        scope, name = m["name"].removeprefix("@").split("/")
        source = quote(f"https://jsr.io/{m['name']}/{m['version']}", safe="")
        purl = f"pkg:generic/{scope}/{name}@{m['version']}?download_url={source}"
        return component(m["name"], m["version"], purl, f"{scope}:{name}")
    if m := GITHUB.match(url):
        return component(m["name"], m["version"], f"pkg:github/{m['name'].lower()}@{m['version']}")
    if m := NPM.match(url):
        return npm(m["name"], m["version"])
    if m := OTHER.match(url):
        purl = f"pkg:generic/{quote(m['name'], safe='/')}@{m['version']}?download_url={quote(m['origin'], safe='')}"
        product = m["name"].rpartition("/")[2]
        return component(m["name"], m["version"], purl, f"{product}:{product}")
    msg = f"the companion loads {url}, which does not say for sure which package it is: teach address() to name it"
    raise SBOMError(msg)


def modules(graphs: list[dict[str, Any]], cache: Path) -> list[Component]:
    """Return the packages in what deno info --json printed of each root.

    Every file in cache must be in one of the graphs, but for jsr.io's lists,
    which are JSON that Deno reads to find a package's files.
    """
    remote, packages = {}, []
    for graph in graphs:
        remote |= {m["specifier"]: m["local"] for m in graph["modules"] if m["specifier"].startswith("http")}
        packages += [npm(p["name"], p["version"]) for p in graph["npmPackages"].values()]
    for path in sorted({p for p in cache.rglob("*") if p.is_file()} - {Path(local) for local in remote.values()}):
        urls = CACHED.findall(path.read_text(encoding="utf-8", errors="replace"))
        if not urls or not JSR_LIST.fullmatch(urls[-1]):
            msg = f"the companion's cache holds {urls[-1] if urls else path}, which deno info does not list"
            raise SBOMError(msg)
    if not remote or not packages:
        msg = f"deno info lists {len(remote)} remote modules and {len(packages)} npm packages, and there must be some"
        raise SBOMError(msg)
    return [named for url in remote for named in module(url)] + packages


def shards(lib: Path, cache: Path) -> list[Component]:
    """Return the Crystal libraries in lib, each by the commit shards fetched.

    A version that names a commit is that commit. Any other is a tag, looked
    up in shards' own copy of the repository, which this build made.
    """
    found = SHARD.findall((lib / ".shards.info").read_text(encoding="utf-8"))
    folders = sorted(p.name for p in lib.iterdir() if p.is_dir())
    if not found or sorted(name for name, _, _ in found) != folders:
        msg = f".shards.info names {[name for name, _, _ in found]}, and lib holds {folders}: they must be the same"
        raise SBOMError(msg)
    components = []
    for name, repository, locked in found:
        version, _, commit = locked.partition("+git.commit.")
        if not commit:
            repo = f"--git-dir={cache}/github.com/{repository}.git"
            command = ["git", repo, "rev-parse", "--verify", f"v{version}^{{commit}}"]
            # The version comes from upstream's shard.lock, and no shell reads it
            commit = subprocess.run(command, check=True, capture_output=True, text=True).stdout.strip()  # noqa: S603
        components.append(component(name, version, f"pkg:github/{repository.lower()}@{commit}"))
    return components


def players(assets: Path) -> list[Component]:
    """Return the npm packages upstream's scripts put into assets.

    Each has a folder of its own, with its version in versions.yml.
    """
    components = []
    for path in sorted(assets.rglob("versions.yml")):
        version = PLAYER.search(path.read_text(encoding="utf-8"))
        components.append(npm(path.parent.name, version[1] if version else ""))
    if not components:
        msg = f"{assets} holds no versions.yml, so no player's files"
        raise SBOMError(msg)
    return components


def carried(sbom: dict[str, Any]) -> list[Component]:
    """Return the components of the carrier's SBOM, which must name resvg."""
    components = sbom["components"]
    if "resvg" not in {c["name"] for c in components}:
        msg = "the carrier's SBOM does not name resvg"
        raise SBOMError(msg)
    return components


def write(path: Path, components: list[Component]) -> None:
    """Write components to path as an SBOM, each once.

    Many modules are of one package, and some packages come in two ways.
    """
    unique = list({c.get("purl") or c["cpe"]: c for c in components}.values())
    sbom = {"bomFormat": "CycloneDX", "specVersion": "1.6", "version": 1, "components": unique}
    path.write_text(json.dumps(sbom, indent=2) + "\n", encoding="utf-8")
    sys.stderr.write(f"{path.name} names {len(unique)} components\n")


def main() -> int:
    """Write the SBOMs, or say in one line why not."""
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for name in ("invidious", "companion"):
        parser.add_argument(f"--{name}", nargs=2, metavar=("VERSION", "COMMIT"), required=True)
    for name in ("crystal", "libgc", "deno"):
        parser.add_argument(f"--{name}", metavar="VERSION", required=True)
    for name in ("lib", "shards-cache", "assets", "modules", "resvg", "out"):
        parser.add_argument(f"--{name}", type=Path, required=True)
    parser.add_argument("--graph", type=Path, nargs="+", required=True)
    args = parser.parse_args()
    try:
        blocking = [
            component("invidious", args.invidious[0], f"pkg:github/iv-org/invidious@{args.invidious[1]}"),
            component("crystal", args.crystal, f"pkg:github/crystal-lang/crystal@{args.crystal}"),
            component(
                "libgc",
                args.libgc,
                f"pkg:github/bdwgc/bdwgc@v{args.libgc}",
                "boehm-demers-weiser:garbage_collector",
            ),
            component("deno", args.deno, f"pkg:cargo/deno@{args.deno}", "deno:deno"),
            *shards(args.lib, args.shards_cache),
            *players(args.assets),
            *carried(json.loads(args.resvg.read_text(encoding="utf-8"))),
        ]
        version, commit = args.companion
        graphs = [json.loads(path.read_text(encoding="utf-8")) for path in args.graph]
        advisory = [
            component("invidious-companion", version, f"pkg:github/iv-org/invidious-companion@{commit}"),
            *modules(graphs, args.modules),
        ]
        write(args.out / "sbom.cdx.json", blocking)
        write(args.out / "companion.cdx.json", advisory)
    except (OSError, ValueError, KeyError, subprocess.CalledProcessError, SBOMError) as e:
        sys.stderr.write(f"ERROR: sbom.py: {type(e).__name__}: {e}\n")
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
