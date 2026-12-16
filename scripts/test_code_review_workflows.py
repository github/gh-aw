"""Offline regression checks for the code review workflow pre-steps."""

import json
import os
import re
import subprocess
import tempfile
import textwrap
import time
import unittest
from pathlib import Path


WORKFLOWS = Path(__file__).resolve().parents[1] / ".github" / "workflows"


class CodeReviewWorkflowTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.cache = self.root / "cache-memory"
        self.cache.mkdir()
        (self.root / "agent").mkdir()
        self.now = int(time.time())
        self.git("init", "--quiet")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.com")

    def git(self, *args, days_ago=0):
        date = f"@{self.now - days_ago * 86400} +0000"
        return subprocess.check_output(
            ["git", *args], cwd=self.repo, text=True,
            env=dict(os.environ, GIT_AUTHOR_DATE=date, GIT_COMMITTER_DATE=date),
        ).strip()

    def commit(self, days_ago):
        self.git("add", ".")
        self.git("commit", "--quiet", "--allow-empty", "-m", "Test @@@ subject", days_ago=days_ago)

    def select(self, workflow, target="", run=1, mode=""):
        source = (WORKFLOWS / f"{workflow}.md").read_text(encoding="utf-8")
        script = re.search(r"python3 - <<'PY'[^\n]*\n(.*?)^      PY$", source, re.M | re.S)[1]
        script = textwrap.dedent(script).replace("/tmp/gh-aw", str(self.root))
        return json.loads(subprocess.check_output(
            ["python3", "-c", script], cwd=self.repo, text=True,
            env=dict(os.environ, MANUAL_TARGET=target, MANUAL_MODE=mode, GITHUB_RUN_NUMBER=str(run),
                     CODE_CONTRACTS_EXTRA_EXTS=""),
        ))

    def test_contract_cooldown_does_not_assume_unobserved_edits(self):
        (self.repo / "module.go").write_text("package module\n")
        self.commit(8)
        state = self.cache / "code-contracts-state.json"
        visit = {"completed_runs": 1, "visited": {"module": self.now - 10 * 86400}}
        state.write_text(json.dumps(visit))
        self.assertEqual(self.select("code-contracts")["family"], "module")

        visit["visited"]["module"] = self.now - 7 * 86400 - 1
        state.write_text(json.dumps(visit))
        self.assertTrue(self.select("code-contracts")["skip"])

    def test_contract_rotation_with_missing_and_restored_visits(self):
        (self.repo / "quiet.go").write_text("package example\n")
        self.commit(20)
        (self.repo / "active.go").write_text("package example\n")
        self.commit(2)
        self.assertEqual(self.select("code-contracts", run=1)["family"], "active")
        state = self.cache / "code-contracts-state.json"
        saved = state.read_text()
        state.unlink()
        self.assertEqual(self.select("code-contracts", run=2)["family"], "quiet")
        state.write_text(saved)
        self.assertEqual(self.select("code-contracts", run=3)["family"], "quiet")

    def test_contract_forced_sweep_rotates_within_lru_after_unsaved_run(self):
        for name in ("quiet1", "quiet2", "active"):
            (self.repo / f"{name}.go").write_text("package example\n")
        self.commit(20)
        (self.repo / "active.go").write_text("package example\n\nvar Changed int\n")
        self.commit(2)
        state = self.cache / "code-contracts-state.json"
        saved = json.dumps({"completed_runs": 2, "last_run": 2, "visited": {"active": self.now - 20 * 86400}})
        for run, expected in ((3, "quiet1"), (4, "quiet2")):
            state.write_text(saved)
            self.assertEqual(self.select("code-contracts", run=run)["family"], expected)

    def test_invalid_visit_state_does_not_abort_selection(self):
        folder = self.repo / "module"
        folder.mkdir()
        for i in range(10):
            (folder / f"module{i}.go").write_text("package example\n")
        self.commit(2)
        for workflow, mode in (("code-architecture", "boundary"), ("code-contracts", "")):
            state = self.cache / f"{workflow}-state.json"
            baseline = self.select(workflow, run=3, mode=mode)
            key = "target_key" if mode else "family"
            for invalid in ({"last_run": "2"}, {"completed_runs": None}, {"visited": []},
                            {"visited": {baseline[key]: "not a timestamp"}}, {"last_run": 99}):
                with self.subTest(workflow=workflow, invalid=invalid):
                    state.write_text(json.dumps(invalid))
                    self.assertEqual(self.select(workflow, run=3, mode=mode)[key], baseline[key])
                    self.assertEqual(json.loads(state.read_text())["completed_runs"], 1)

    def test_architecture_rotation_and_issue_cooldowns(self):
        for directory, name in (("push_routing", "Config"), ("other", "Options")):
            folder = self.repo / directory
            folder.mkdir()
            (folder / "types.go").write_text(f"type {name} struct {{\nA int\nB int\nC int\nD int\nE int\nF int\n}}\n")
            for i in range(9):
                (folder / f"caller{i}.go").write_text(f"var value {name}\n")
        self.commit(2)
        state = self.cache / "code-architecture-state.json"
        for mode in ("type", "boundary"):
            first = self.select("code-architecture", run=1, mode=mode)
            state.unlink()
            second = self.select("code-architecture", run=2, mode=mode)
            self.assertNotEqual(first["target_key"], second["target_key"])
            state.unlink()

        visited = {"dir:push_routing": self.now, "dir:other": self.now}
        state.write_text(json.dumps({"completed_runs": 2, "last_run": 2, "visited": visited}))
        self.assertTrue(self.select("code-architecture", run=3, mode="boundary")["skip"])
        self.assertEqual(self.select("code-architecture", run=4)["mode"], "type")
        state.unlink()

        for workflow, filename, label, field, key in (
            ("code-architecture", "open_arch.json", "Code-architecture target", "target_key", "Config@push_routing/types.go"),
            ("code-contracts", "open_issues.json", "Code-contracts family", "family", "push_routing/types"),
        ):
            for footer in (key, key.replace("_", r"\_"), f"`{key}`", f"``{key}``"):
                with self.subTest(workflow=workflow, footer=footer):
                    (self.root / "agent" / filename).write_text(json.dumps([{"body": f"{label}: {footer}"}]))
                    result = self.select(workflow)
                    self.assertEqual(result["recent_items"][0][field.removesuffix("_key")], key)
                    self.assertNotEqual(result[field], key)
                    (self.cache / f"{workflow}-state.json").unlink()

    def test_both_workflows_apply_the_time_window_within_the_commit_cap(self):
        (self.repo / "module.go").write_text("package module\n")
        self.commit(250)
        tree = self.git("write-tree")
        parent = self.git("rev-parse", "HEAD")
        for days_ago in [200, 150, *([2] * 298)]:
            parent = self.git("commit-tree", tree, "-p", parent, "-m", "Test", days_ago=days_ago)
        self.git("update-ref", "HEAD", parent)

        for workflow, expected in (("code-contracts", 298), ("code-architecture", 299)):
            with self.subTest(workflow=workflow):
                sample = self.select(workflow)["history_sample"]
                self.assertEqual(sample["sampled_commits"], 300)
                self.assertEqual(sample["commits_in_window"], expected)

    def test_architecture_detects_nearby_multiline_reparsing_only(self):
        self.commit(3)
        (self.repo / "config.go").write_text(
            "package config\n\ntype Config struct {\n"
            "Valid string\nDistant string\nA string\nB string\nC string\nD string\n}\n"
        )
        (self.repo / "caller.go").write_text(
            "package config\n\nfunc check(cfg Config) {\n"
            'Parse(\n cfg.Valid,\n)\nParse("' + "x" * 1100 + '" + cfg.Distant)\n}\n'
        )
        self.commit(2)
        result = self.select("code-architecture", target="Config")
        sample = result["recent_definition_commits"]["samples"][0]
        self.assertEqual(sample["source_files"], ["caller.go", "config.go"])
        self.assertEqual([entry["field"] for entry in result["potentially_reparsed_fields"]], ["Valid"])

    def test_both_workflows_skip_dot_dirs_and_dts_and_contracts_sweep_prefers_activity(self):
        (self.repo / ".devcontainer").mkdir()
        (self.repo / ".devcontainer" / "setup.sh").write_text("#!/bin/sh\necho 0\n")
        (self.repo / ".claude").mkdir()
        (self.repo / ".claude" / "hidden.ts").write_text(
            "export interface HiddenConfig {\n a: string;\n b: string;\n c: string;\n d: string;\n e: string;\n f: string;\n}\n"
        )
        (self.repo / "types").mkdir()
        (self.repo / "types" / "ambient.d.ts").write_text(
            "export interface AmbientRecord {\n a: string;\n b: string;\n c: string;\n d: string;\n e: string;\n f: string;\n}\n"
        )
        (self.repo / "pkg").mkdir()
        (self.repo / "pkg" / "alpha.go").write_text("package pkg\n")
        (self.repo / "pkg" / "zeta.go").write_text("package pkg\n")
        self.commit(25)
        # Give .devcontainer/setup.sh more historical commits than pkg/zeta so removing dot-dir exclusion fails.
        for i, day in enumerate((22, 20, 18, 16), start=1):
            (self.repo / ".devcontainer" / "setup.sh").write_text(f"#!/bin/sh\necho {i}\n")
            self.commit(day)
        # Give zeta.go more historical commits than alpha.go outside the 7d recent-drift window.
        (self.repo / "pkg" / "zeta.go").write_text("package pkg\nvar v = 1\n")
        self.commit(14)
        (self.repo / "pkg" / "zeta.go").write_text("package pkg\nvar v = 2\n")
        self.commit(10)

        # Unvisited lru-sweep skips dot-dirs and .d.ts, and picks higher-activity zeta over alpha.
        contracts = self.select("code-contracts")
        self.assertEqual(contracts["family"], "pkg/zeta")
        self.assertEqual(contracts["selection_mode"], "lru-sweep")

        # Architecture skips both dot-dir types and ambient .d.ts declarations even with many callers.
        for i in range(6):
            (self.repo / "pkg" / f"user{i}.ts").write_text(
                "export const u: AmbientRecord = {} as AmbientRecord;\n"
                "export const h: HiddenConfig = {} as HiddenConfig;\n"
            )
        self.commit(10)
        arch = self.select("code-architecture", mode="type")
        self.assertTrue(arch["skip"])

    def test_boundary_factsheet_js_exports_relative_imports_and_churn_leads(self):
        proxy = self.repo / "containers" / "api-proxy"
        proxy.mkdir(parents=True)
        caller_dir = self.repo / "actions" / "caller"
        caller_dir.mkdir(parents=True)

        (proxy / "alpha_one.js").write_text(
            "function a() {}\nfunction c() {}\n"
            'module.exports = { a: { nested: 1, url: "https://example.com" }, '
            "b: function() { return { inner: 2 }; }, c, };\n"
        )
        (proxy / "beta_one.js").write_text("exports.run = () => {};\n")
        (proxy / "gamma_one.js").write_text("export function go() {}\n")
        (proxy / "delta_one.js").write_text("module.exports = function solo() {};\n")
        (caller_dir / "index.js").write_text("const { a } = require('../../containers/api-proxy/alpha_one');\n")
        self.commit(10)

        # Two focused commits touching 4 files in api-proxy plus external caller (alphabetically before containers/).
        for day in (6, 3):
            for name in ("alpha_one.js", "beta_one.js", "gamma_one.js", "delta_one.js"):
                with open(proxy / name, "a", encoding="utf-8") as fh:
                    fh.write(f"// edit {day}\n")
            with open(caller_dir / "index.js", "a", encoding="utf-8") as fh:
                fh.write(f"// edit {day}\n")
            self.commit(day)

        result = self.select("code-architecture", mode="boundary", target="containers/api-proxy")
        self.assertEqual(result["exported_top_level_declarations"], 6)
        self.assertEqual(result["external_importer_dirs"], [{"dir": "actions/caller", "files": 1}])
        self.assertEqual(result["most_changed_files"][0]["commits"], 2)
        self.assertEqual(len(result["multi_file_commits_sample"]), 2)
        pairs = {tuple(entry["files"]) for entry in result["top_cochanged_pairs"]}
        self.assertIn(("actions/caller/index.js", "containers/api-proxy/alpha_one.js"), pairs)
        self.assertIn(("containers/api-proxy/alpha_one.js", "containers/api-proxy/beta_one.js"), pairs)


if __name__ == "__main__":
    unittest.main()
