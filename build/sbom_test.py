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
        """A module's address gives its package, by each identifier a scan matches."""
        for url, *identifiers in (
            (
                "https://cdn.jsdelivr.net/gh/LuanRT/YouTube.js@v18.3.0-deno/deno/src/Innertube.ts",
                "pkg:github/luanrt/youtube.js@v18.3.0-deno",
                "pkg:npm/youtubei.js@18.3.0",
            ),
            ("https://cdn.jsdelivr.net/npm/jsdom@26.1.0/+esm", "pkg:npm/jsdom@26.1.0"),
            ("https://esm.sh/prom-client@15.1.3?pin=v135", "pkg:npm/prom-client@15.1.3"),
            ("https://esm.sh/v135/@opentelemetry/api@1.9.0/denonext/api.mjs", "pkg:npm/%40opentelemetry/api@1.9.0"),
            (
                "https://jsr.io/@hono/hono/4.13.16/src/index.ts",
                "cpe:2.3:a:hono:hono:4.13.16:*:*:*:*:*:*:*",
                "pkg:npm/hono@4.13.16",
            ),
            (
                "https://deno.land/x/zod@v3.24.4/mod.ts",
                "cpe:2.3:a:zod:zod:3.24.4:*:*:*:*:*:*:*",
                "pkg:npm/zod@3.24.4",
            ),
            ("https://deno.land/std@0.159.0/io/mod.ts", "cpe:2.3:a:std:std:0.159.0:*:*:*:*:*:*:*"),
            ("https://example.org/lib/@a/b@1.2.3/mod.ts?x=c@4", "cpe:2.3:a:b:b:1.2.3:*:*:*:*:*:*:*"),
        ):
            with self.subTest(url):
                self.assertEqual([c.get("cpe") or c["purl"] for c in sbom.module(url)], identifiers)

    def test_shards_by_commit(self) -> None:
        """A library is named by its commit, and one held to a version alone is refused."""
        with tempfile.TemporaryDirectory() as folder:
            lib = Path(folder)
            (lib / "kemal").mkdir()
            info = f"  kemal:\n    git: https://github.com/kemalcr/kemal.git\n    version: 1.6.0+git.commit.{COMMIT}\n"
            (lib / ".shards.info").write_text(f"---\nversion: 1.0\nshards:\n{info}", encoding="utf-8")
            self.assertEqual(
                sbom.shards(lib),
                [
                    {
                        "type": "library",
                        "name": "kemal",
                        "version": "1.6.0",
                        "purl": f"pkg:github/kemalcr/kemal@{COMMIT}",
                    }
                ],
            )
            (lib / "radix").mkdir()
            tag = "  radix:\n    git: https://github.com/luislavena/radix.git\n    version: 0.4.1\n"
            (lib / ".shards.info").write_text(f"---\nversion: 1.0\nshards:\n{info}{tag}", encoding="utf-8")
            with self.assertRaises(sbom.SBOMError):
                sbom.shards(lib)

    def test_modules_left_out(self) -> None:
        """A cached module no graph lists fails, whatever its host, and jsr.io's lists do not."""
        jsr = "https://jsr.io/@hono/hono"
        urls = ["https://esm.sh/ws@8.18.3", f"{jsr}/4.13.16/mod.ts", f"{jsr}/meta.json", f"{jsr}/4.13.16_meta.json"]
        with tempfile.TemporaryDirectory() as folder:
            cache = Path(folder)
            for number, url in enumerate(urls):
                (cache / f"{number}").write_text(f'x\n// denoCacheMetadata={{"headers":{{}},"url":"{url}"}}', "utf-8")
            listed = [{"specifier": url, "local": f"{cache / str(number)}"} for number, url in enumerate(urls[:2])]
            graph = {"npmPackages": {"a": {"name": "a", "version": "1"}}, "redirects": {"https://esm.sh/ws": urls[0]}}
            self.assertEqual(
                [c["name"] for c in sbom.modules([{"modules": listed, **graph}], cache)],
                ["ws", "@hono/hono", "hono", "a"],
            )
            for left in listed:
                with self.subTest(left["specifier"]), self.assertRaisesRegex(sbom.SBOMError, left["specifier"]):
                    sbom.modules([{"modules": [m for m in listed if m != left], **graph}], cache)

    def test_refusals(self) -> None:
        """An address that names no package, and each empty list, fail."""
        package = {"a": {"name": "a", "version": "1"}}
        remote = {"specifier": "https://esm.sh/ws@8.18.3", "local": "/ws"}

        def graph(modules: list[dict[str, str]], packages: dict[str, dict[str, str]]) -> object:
            return sbom.modules([{"modules": modules, "npmPackages": packages}], Path("/none"))

        with tempfile.TemporaryDirectory() as folder:
            empty = Path(folder)
            (empty / ".shards.info").write_text("---\nversion: 1.0\nshards:\n", encoding="utf-8")
            for name, call in (
                ("place", lambda: sbom.module("https://example.org/a/mod.ts")),
                ("a folder at esm.sh", lambda: sbom.module("https://esm.sh/stable/react@18.2.0/es2022/react.mjs")),
                ("a mark at esm.sh", lambda: sbom.module("https://esm.sh/*react@18.2.0")),
                ("a folder at jsDelivr", lambda: sbom.module("https://cdn.jsdelivr.net/wp/plugins/a@1.2.3/a.js")),
                ("version", lambda: sbom.component("deno", "", "pkg:cargo/deno@")),
                ("shards", lambda: sbom.shards(empty)),
                ("players", lambda: sbom.players(empty)),
                ("npm packages", lambda: graph([remote], {})),
                ("remote modules", lambda: graph([], package)),
                ("carrier", lambda: sbom.carried({"components": [{"name": "usvg"}]})),
            ):
                with self.subTest(name), self.assertRaises(sbom.SBOMError):
                    call()


if __name__ == "__main__":
    unittest.main()
