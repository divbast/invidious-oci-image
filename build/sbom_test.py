# SPDX-License-Identifier: AGPL-3.0-only
# SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

"""Tests of sbom.py, which the Containerfile's sbom stage runs before it."""

import tempfile
import unittest
from pathlib import Path

import sbom

COMMIT = "3a85857be0ad7375385d95033f4a02a7851d22ae"


class SBOM(unittest.TestCase):
    """What sbom.py names, and what it refuses."""

    def test_module(self) -> None:
        """A module's address gives its package, by the identifier a scan matches."""
        for url, name, version, identifier in (
            (
                "https://cdn.jsdelivr.net/gh/LuanRT/YouTube.js@v18.3.0-deno/deno/src/Innertube.ts",
                "LuanRT/YouTube.js",
                "v18.3.0-deno",
                "pkg:github/luanrt/youtube.js@v18.3.0-deno",
            ),
            ("https://cdn.jsdelivr.net/npm/jsdom@26.1.0/+esm", "jsdom", "26.1.0", "pkg:npm/jsdom@26.1.0"),
            ("https://esm.sh/prom-client@15.1.3?pin=v135", "prom-client", "15.1.3", "pkg:npm/prom-client@15.1.3"),
            (
                "https://esm.sh/v135/@opentelemetry/api@1.9.0/denonext/api.mjs",
                "@opentelemetry/api",
                "1.9.0",
                "pkg:npm/%40opentelemetry/api@1.9.0",
            ),
            (
                "https://jsr.io/@hono/hono/4.13.16/src/index.ts",
                "@hono/hono",
                "4.13.16",
                "cpe:2.3:a:hono:hono:4.13.16:*:*:*:*:*:*:*",
            ),
            ("https://deno.land/x/zod@v3.24.4/mod.ts", "zod", "3.24.4", "cpe:2.3:a:zod:zod:3.24.4:*:*:*:*:*:*:*"),
            ("https://deno.land/std@0.159.0/io/mod.ts", "std", "0.159.0", "cpe:2.3:a:std:std:0.159.0:*:*:*:*:*:*:*"),
        ):
            with self.subTest(url):
                got = sbom.module(url)
                self.assertEqual((got["name"], got["version"]), (name, version))
                self.assertIn(identifier, (got["purl"], got.get("cpe")))

    def test_shards_by_commit(self) -> None:
        """A library locked to a commit is named by it, with no tag looked up."""
        with tempfile.TemporaryDirectory() as folder:
            lib = Path(folder)
            (lib / "kemal").mkdir()
            info = f"  kemal:\n    git: https://github.com/kemalcr/kemal.git\n    version: 1.6.0+git.commit.{COMMIT}\n"
            (lib / ".shards.info").write_text(f"---\nversion: 1.0\nshards:\n{info}", encoding="utf-8")
            self.assertEqual(
                sbom.shards(lib, lib),
                [
                    {
                        "type": "library",
                        "name": "kemal",
                        "version": "1.6.0",
                        "purl": f"pkg:github/kemalcr/kemal@{COMMIT}",
                    }
                ],
            )
            (lib / "unlisted").mkdir()
            with self.assertRaises(sbom.SBOMError):
                sbom.shards(lib, lib)

    def test_refusals(self) -> None:
        """An unknown place, each empty list, and a module left out fail."""
        package = {"a": {"name": "a", "version": "1"}}
        remote = {"specifier": "https://esm.sh/ws@8.18.3", "local": "/ws"}

        def graph(modules: list[dict[str, str]], packages: dict[str, dict[str, str]], cache: Path) -> object:
            return sbom.modules([{"modules": modules, "npmPackages": packages, "redirects": {}}], cache)

        with tempfile.TemporaryDirectory() as folder:
            empty = Path(folder)
            (empty / ".shards.info").write_text("---\nversion: 1.0\nshards:\n", encoding="utf-8")
            for name, call in (
                ("place", lambda: sbom.module("https://example.org/a@1/mod.ts")),
                ("version", lambda: sbom.component("deno", "", "pkg:cargo/deno@")),
                ("shards", lambda: sbom.shards(empty, empty)),
                ("players", lambda: sbom.players(empty)),
                ("npm packages", lambda: graph([remote], {}, empty / "none")),
                ("remote modules", lambda: graph([], package, empty / "none")),
                ("module left out", lambda: graph([remote], package, empty)),
                ("carrier", lambda: sbom.carried({"components": [{"name": "usvg"}]})),
            ):
                with self.subTest(name), self.assertRaises(sbom.SBOMError):
                    call()


if __name__ == "__main__":
    unittest.main()
