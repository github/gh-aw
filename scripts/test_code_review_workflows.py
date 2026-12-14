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


if __name__ == "__main__":
    unittest.main()
