# Copyright 2026 Blink Labs Software
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
# http://www.apache.org/licenses/LICENSE-2.0
"""Exercise fixture maintenance without network or an installed Haskell oracle."""

import hashlib
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def tree_bytes(root):
    return {str(p.relative_to(root)): p.read_bytes() for p in root.rglob("*") if p.is_file()}


def tree_digests(root):
    # Digests keep a failed comparison readable; a byte diff of the corpus is not.
    return {name: hashlib.sha256(data).hexdigest() for name, data in tree_bytes(root).items()}


class E34ToolsTests(unittest.TestCase):
    def test_upstream_refresh_preserves_corpus(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "scripts").mkdir()
            script = root / "scripts/update-upstream-fixtures.sh"
            shutil.copyfile(ROOT / "scripts/update-upstream-fixtures.sh", script)
            shutil.copytree(ROOT / "fixtures/upstream", root / "fixtures/upstream")
            before = tree_bytes(root / "fixtures/upstream/e34")
            env = dict(os.environ)
            for name, variable in (
                ("ouroboros-consensus", "OUROBOROS_CONSENSUS_SRC"),
                ("cardano-ledger", "CARDANO_LEDGER_SRC"),
                ("cardano-api", "CARDANO_API_SRC"),
                ("cardano-node", "CARDANO_NODE_SRC"),
            ):
                source = root / "sources" / variable
                shutil.copytree(ROOT / "fixtures/upstream" / name, source)
                env[variable] = str(source)
            subprocess.run(["bash", str(script)], env=env, check=True, capture_output=True)
            self.assertEqual(before, tree_bytes(root / "fixtures/upstream/e34"))
            manifest = (root / "fixtures/upstream/manifest.txt").read_text().splitlines()
            for name in before:
                self.assertIn("./e34/" + name, manifest)
    def run_refresh_with_failed_stage(self, root, env):
        # A stage that fails must stop the refresh before it clears the corpus.
        before = tree_digests(root / "fixtures/upstream")
        result = subprocess.run(
            ["bash", str(root / "scripts/update-upstream-fixtures.sh")],
            env=env, capture_output=True, text=True,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(before, tree_digests(root / "fixtures/upstream"))

    def refresh_fixture(self, root, skip=()):
        (root / "scripts").mkdir()
        shutil.copyfile(
            ROOT / "scripts/update-upstream-fixtures.sh",
            root / "scripts/update-upstream-fixtures.sh",
        )
        shutil.copytree(ROOT / "fixtures/upstream", root / "fixtures/upstream")
        env = dict(os.environ)
        for name, variable in (
            ("ouroboros-consensus", "OUROBOROS_CONSENSUS_SRC"),
            ("cardano-ledger", "CARDANO_LEDGER_SRC"),
            ("cardano-ledger", "CARDANO_LEDGER_DIJKSTRA_GOLDEN_SRC"),
            ("cardano-api", "CARDANO_API_SRC"),
            ("cardano-node", "CARDANO_NODE_SRC"),
        ):
            env.pop(variable, None)
            if variable in skip:
                continue
            source = root / "sources" / variable
            shutil.copytree(ROOT / "fixtures/upstream" / name, source)
            env[variable] = str(source)
        return env

    def stub_command(self, root, env, name, body):
        stub = root / "bin" / name
        stub.parent.mkdir(exist_ok=True)
        stub.write_text("#!/usr/bin/env bash\n" + body)
        stub.chmod(0o755)
        env["PATH"] = f"{stub.parent}{os.pathsep}{env['PATH']}"

    def test_stage_allocation_failure_preserves_fixtures(self):
        real_mktemp = shutil.which("mktemp")
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            env = self.refresh_fixture(root)
            self.stub_command(
                root, env, "mktemp",
                '[[ "${!#}" == */ouroboros-consensus.XXXXXX ]] && exit 1\n'
                f'exec "{real_mktemp}" "$@"\n',
            )
            self.run_refresh_with_failed_stage(root, env)

    def test_stage_download_failure_preserves_fixtures(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            env = self.refresh_fixture(root, skip=("CARDANO_NODE_SRC",))
            self.stub_command(root, env, "curl", "exit 22\n")
            self.run_refresh_with_failed_stage(root, env)

    def test_stage_copy_failure_preserves_fixtures(self):
        if os.geteuid() == 0:
            self.skipTest("root reads files regardless of mode")
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            env = self.refresh_fixture(root)
            unreadable = Path(env["CARDANO_API_SRC"]) / (
                "cardano-api/test/cardano-api-golden/files/ShelleyGenesis.json"
            )
            unreadable.chmod(0)
            try:
                self.run_refresh_with_failed_stage(root, env)
            finally:
                unreadable.chmod(0o644)

    def test_manifest_order_ignores_locale(self):
        locales = subprocess.run(["locale", "-a"], capture_output=True, text=True).stdout.split()
        locale_name = next((n for n in locales if n.lower() in ("en_us.utf8", "en_us.utf-8")), None)
        if locale_name is None:
            self.skipTest("en_US.UTF-8 locale unavailable")
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "scripts").mkdir()
            script = root / "scripts/update-upstream-fixtures.sh"
            shutil.copyfile(ROOT / "scripts/update-upstream-fixtures.sh", script)
            shutil.copytree(ROOT / "fixtures/upstream", root / "fixtures/upstream")
            env = dict(os.environ, LC_ALL=locale_name)
            for name, variable in (
                ("ouroboros-consensus", "OUROBOROS_CONSENSUS_SRC"),
                ("cardano-ledger", "CARDANO_LEDGER_SRC"),
                ("cardano-ledger", "CARDANO_LEDGER_DIJKSTRA_GOLDEN_SRC"),
                ("cardano-api", "CARDANO_API_SRC"),
                ("cardano-node", "CARDANO_NODE_SRC"),
            ):
                source = root / "sources" / variable
                shutil.copytree(ROOT / "fixtures/upstream" / name, source)
                env[variable] = str(source)
            subprocess.run(["bash", str(script)], env=env, check=True, capture_output=True)
            self.assertEqual(
                (ROOT / "fixtures/upstream/manifest.txt").read_text(),
                (root / "fixtures/upstream/manifest.txt").read_text(),
            )

    def test_verifier_rejects_changed_freeze_before_refresh(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            reference = root / "src/test/reference/leaderlog"
            shutil.copytree(ROOT / "fixtures/upstream/e34/reference", reference)
            command = [sys.executable, str(ROOT / "scripts/verify-e34-reference.py"),
                       "--jormanager-root", str(root)]
            # A valid reference reaches the original verifier, whose help needs no oracle.
            control = subprocess.run(command + ["--help"], capture_output=True, text=True)
            self.assertEqual(control.returncode, 0, control.stderr)
            freeze = reference / "cabal.project.freeze"
            freeze.write_bytes(freeze.read_bytes() + b"\n-- changed dependency freeze\n")
            result = subprocess.run(command + ["--refresh", "--ledger-source", str(root),
                                               "--oracle", "not-an-oracle"],
                                    capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("cabal.project.freeze: reference source differs", result.stderr)
            self.assertNotIn("Traceback", result.stderr)


if __name__ == "__main__":
    unittest.main()
