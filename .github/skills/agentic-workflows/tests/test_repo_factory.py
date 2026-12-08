"""Offline tests of the documented LabelOps policy; no API calls or dispatch."""

from pathlib import Path
import re
import unittest


ROOT = Path(__file__).resolve().parents[4]
GUIDE = ROOT / ".github/aw/repo-factory.md"


class RepoFactoryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.guide = GUIDE.read_text()
        policy = re.search(r"```python\n(.*?)\n```", cls.guide, re.S).group(1)
        namespace = {}
        exec(compile(policy, str(GUIDE), "exec"), namespace)
        cls.allows = staticmethod(namespace["factory_allows"])

    def snapshot(self):
        return {
            "complete": True,
            "authorized": True,
            "inference_ready": True,
            "publication_ready": True,
            "ci_ok": True,
            "weekday": True,
            "run_id": "100",
            "run_attempt": 1,
            "issue_key": "owner/repo#1",
            "active_keys": [],
            "claims": [],
            "prs": [],
        }

    def claim(self, **overrides):
        return {
            "issue_key": "owner/repo#1",
            "run_id": "100",
            "run_attempt": 1,
            "state": "claimed",
            **overrides,
        }

    def test_no_assignment_token_needed_but_publication_requires_claim(self):
        snapshot = self.snapshot()
        self.assertTrue(self.allows(snapshot, "admit"))
        self.assertFalse(self.allows(snapshot, "publish"))
        snapshot["claims"] = [self.claim()]
        self.assertFalse(self.allows(snapshot, "admit"))
        self.assertTrue(self.allows(snapshot, "publish"))
        for overrides in (
            {"run_id": "99"}, {"run_attempt": 2}, {"state": "cancelled"},
            {"state": "published"}, {"state": "unknown"},
        ):
            with self.subTest(overrides=overrides):
                snapshot["claims"] = [self.claim(**overrides)]
                self.assertFalse(self.allows(snapshot, "publish"))
        snapshot["claims"] = [self.claim(), self.claim(run_attempt=2)]
        self.assertFalse(self.allows(snapshot, "publish"))

    def test_unknown_evidence_or_credentials_fail_closed(self):
        for phase in ("admit", "publish"):
            for key in (
                "complete", "authorized", "inference_ready", "publication_ready",
                "ci_ok", "run_id", "issue_key", "active_keys", "claims", "prs",
            ):
                snapshot = self.snapshot()
                if phase == "publish":
                    snapshot["claims"] = [self.claim()]
                with self.subTest(phase=phase, missing=key):
                    del snapshot[key]
                    self.assertFalse(self.allows(snapshot, phase))
            for key in ("complete", "authorized", "inference_ready", "publication_ready", "ci_ok"):
                for value in (False, None, "true"):
                    snapshot = self.snapshot()
                    snapshot["claims"] = [self.claim()] if phase == "publish" else []
                    snapshot[key] = value
                    with self.subTest(phase=phase, key=key, value=value):
                        self.assertFalse(self.allows(snapshot, phase))
        snapshot = self.snapshot()
        snapshot["weekday"] = False
        self.assertFalse(self.allows(snapshot, "admit"))
        snapshot["claims"] = [self.claim()]
        self.assertTrue(self.allows(snapshot, "publish"))

    def test_all_reruns_deny_even_with_prior_successful_outputs(self):
        for attempt in (None, 0, 2, 3):
            snapshot = self.snapshot()
            snapshot["run_attempt"] = attempt
            snapshot["allowed"] = True
            snapshot["admission_attempt"] = 1
            for phase in ("admit", "publish"):
                snapshot["claims"] = [self.claim()] if phase == "publish" else []
                with self.subTest(attempt=attempt, phase=phase):
                    self.assertFalse(self.allows(snapshot, phase))

    def test_capacity_counts_duplicate_producers_and_forks(self):
        snapshot = self.snapshot()
        snapshot["active_keys"] = ["owner/repo#2", "owner/repo#2"]
        snapshot["claims"] = [self.claim(issue_key="owner/repo#2")]
        snapshot["prs"] = [{
            "issue_key": "owner/repo#2", "head_repository": "contributor/fork",
        }]
        self.assertTrue(self.allows(snapshot, "admit"))
        snapshot["active_keys"] += ["owner/repo#3", "owner/repo#4"]
        self.assertFalse(self.allows(snapshot, "admit"))
        snapshot["claims"].append(self.claim())
        self.assertFalse(self.allows(snapshot, "publish"))
        snapshot["active_keys"].remove("owner/repo#4")
        self.assertTrue(self.allows(snapshot, "publish"))
        snapshot["prs"][0]["issue_key"] = None
        self.assertFalse(self.allows(snapshot, "publish"))
        snapshot["prs"][0]["issue_key"] = "owner/repo#2"
        del snapshot["prs"][0]["head_repository"]
        self.assertFalse(self.allows(snapshot, "publish"))

    def test_duplicate_pr_blocks_even_before_claim_reconciliation(self):
        snapshot = self.snapshot()
        snapshot["prs"] = [{
            "issue_key": snapshot["issue_key"], "head_repository": "owner/repo",
        }]
        self.assertFalse(self.allows(snapshot, "admit"))
        snapshot["claims"] = [self.claim()]
        self.assertFalse(self.allows(snapshot, "publish"))
        self.assertFalse(self.allows(snapshot, "unknown"))

    def test_existing_unclaimed_work_blocks_duplicate_issue(self):
        snapshot = self.snapshot()
        snapshot["active_keys"] = [snapshot["issue_key"]]
        self.assertFalse(self.allows(snapshot, "admit"))
        snapshot["claims"] = [self.claim()]
        self.assertFalse(self.allows(snapshot, "publish"))

    def test_issue_keys_are_case_insensitive(self):
        snapshot = self.snapshot()
        snapshot["active_keys"] = ["OWNER/REPO#1"]
        self.assertFalse(self.allows(snapshot, "admit"))
        snapshot["active_keys"] = []
        snapshot["claims"] = [self.claim(issue_key="OWNER/REPO#1")]
        self.assertFalse(self.allows(snapshot, "admit"))
        snapshot["claims"] = []
        snapshot["prs"] = [{
            "issue_key": "OWNER/REPO#1", "head_repository": "contributor/fork",
        }]
        self.assertFalse(self.allows(snapshot, "admit"))

    def test_factory_contract_survives_prefix_read(self):
        prefix = self.guide.split("<!-- instruction-prefix-end -->", 1)[0]
        self.assertLessEqual(len(prefix.encode()) + len("<!-- instruction-prefix-end -->"), 7500)
        self.assertNotIn("publication_recheck", self.guide)
        contract = " ".join(prefix.split())
        for required in (
            "`engine: pi`", "provider-neutral", "maintainer-authorized",
            "`model: router`", "not deprecated `auto`",
            "`copilot-requests: write`", "No `assign-to-agent` credential",
            "Inference grants neither assignment nor protected-workflow write authority",
            "Labels applied with `GITHUB_TOKEN` do not trigger label-event workflows",
            "authorized scheduled scan or manual dispatch",
            "not an arbitrary bot label", "`opened`, `synchronize`, and `reopened`",
            "**approval-required**", "**Approve workflows to run**",
            "**final PR head SHA**", "An App/PAT is not the only CI path",
            "Missing CI is unknown",
            "earlier attempts",
            "`report-failure-as-issue` and `report-failed-jobs` (both default `true`)",
            "detection's `report-as-issue`", "Do not dispatch at bootstrap",
            "explicit dry-run authorization",
        ):
            with self.subTest(required=required):
                self.assertIn(required, contract)
        for anchor in (
            "labelops-admission-and-publication-pattern",
            "dreamer-evidence-and-improvement-policy",
        ):
            self.assertIn(f"](#{anchor})", prefix)
            headings = re.findall(r"^## (.+)$", self.guide, re.M)
            self.assertIn(anchor, [heading.lower().replace(" ", "-") for heading in headings])

    def test_pattern_documents_trust_and_recovery_boundaries(self):
        pattern = " ".join(self.guide.split("## LabelOps admission and publication pattern", 1)[1].split())
        for required in (
            "not a generic factory service or a ready-to-dispatch workflow",
            "never PR-head code", "current repository `write`, `maintain` or `admin`",
            "do not lower the agent's configured `min-integrity`",
            "bot-applied label alone is insufficient", "Persist a trusted claim",
            "even with the same run ID", "TTL expiry alone does not release capacity",
            "new run", "one attempt per run", "failed-job and individual-job reruns",
            "claim write/readback failure",
            "absent inference/assignment/publication credentials",
        ):
            with self.subTest(required=required):
                self.assertIn(required, pattern)
        runtime = (ROOT / ".github/aw/safe-outputs-runtime.md").read_text()
        self.assertIn("repo-factory.md#labelops-admission-and-publication-pattern", runtime)

    def test_factory_local_links_resolve(self):
        for link in re.findall(r"\]\(([^)]+)\)", self.guide):
            if "://" in link:
                continue
            path, _, anchor = link.partition("#")
            target = GUIDE.parent / path if path else GUIDE
            with self.subTest(link=link):
                self.assertTrue(target.is_file())
                if anchor:
                    headings = re.findall(r"^#{1,6} (.+)$", target.read_text(), re.M)
                    anchors = [
                        re.sub(r"[^\w -]", "", heading.lower()).replace(" ", "-")
                        for heading in headings
                    ]
                    self.assertIn(anchor, anchors)


if __name__ == "__main__":
    unittest.main()
