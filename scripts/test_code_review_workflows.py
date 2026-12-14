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
        (self.root / "state").mkdir()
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

    def select(self, workflow, target=""):
        source = (WORKFLOWS / f"{workflow}.md").read_text(encoding="utf-8")
        script = re.search(r"python3 - <<'PY'[^\n]*\n(.*?)^      PY$", source, re.M | re.S)[1]
        script = textwrap.dedent(script).replace("/tmp/gh-aw", str(self.root))
        return json.loads(subprocess.check_output(
            ["python3", "-c", script], cwd=self.repo, text=True,
            env=dict(os.environ, MANUAL_TARGET=target, MANUAL_MODE="", CODE_CONTRACTS_EXTRA_EXTS=""),
        ))

    def test_contract_cooldown_does_not_assume_unobserved_edits(self):
        (self.repo / "module.go").write_text("package module\n")
        self.commit(8)
        state = self.root / "state" / "code-contracts-state.json"
        visit = {"completed_runs": 1, "visited": {"module": self.now - 10 * 86400}}
        state.write_text(json.dumps(visit))
        self.assertEqual(self.select("code-contracts")["family"], "module")

        visit["visited"]["module"] = self.now - 7 * 86400 - 1
        state.write_text(json.dumps(visit))
        self.assertTrue(self.select("code-contracts")["skip"])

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
        self.assertEqual([entry["field"] for entry in result["potentially_reparsed_fields"]], ["Valid"])


if __name__ == "__main__":
    unittest.main()
