"""Offline checks of the Repo Factory prompt; no API calls or dispatch."""

from pathlib import Path
import re
import unittest


ROOT = Path(__file__).resolve().parents[4]
GUIDE = ROOT / ".github/aw/repo-factory.md"


class RepoFactoryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.guide = GUIDE.read_text(encoding="utf-8")

    def test_factory_contract_survives_prefix_read(self):
        prefix = self.guide.split("<!-- instruction-prefix-end -->", 1)[0]
        self.assertLessEqual(len(prefix.encode()) + len("<!-- instruction-prefix-end -->"), 7500)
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
            "`report-failure-as-issue` and `report-failed-jobs` (both default `true`)",
            "detection's `report-as-issue`", "Do not dispatch at bootstrap",
            "explicit dry-run authorization",
            "exact MCP operation",
            "`allowed:` and `cli-proxy: false`",
            "exactly one final disposition",
            "bounded `create-pull-request-review-comment`",
            "final `submit-pull-request-review` disposition",
            "candidates tested but not reproduced",
            "Recheck event eligibility",
            "manual review needed",
            "Never use authenticated Actions/log reads to feed a public issue",
            "`inlined-imports: true`",
            "`memory/<workflow>`",
        ):
            with self.subTest(required=required):
                self.assertIn(required, contract)
        for anchor in (
            "trigger-and-integrity-checks",
            "factory-gates",
            "dreamer-evidence-and-improvement-policy",
            "post-merge-smoke-tests",
        ):
            self.assertIn(f"](#{anchor})", prefix)
            headings = re.findall(r"^## (.+)$", self.guide, re.M)
            self.assertIn(anchor, [heading.lower().replace(" ", "-") for heading in headings])

    def test_runtime_examples_preserve_outcome_distinctions(self):
        body = " ".join(self.guide.split())
        self.assertIn("count `in_progress`, not `queued`", body)
        self.assertIn("gate depend on `agent` and, when enabled, `detection`", body)
        self.assertIn("policy denial exits 0 with `ready=false`", body)
        self.assertIn(
            "needs.publication_gate.result == 'success' && "
            "needs.publication_gate.outputs.ready == 'true' && "
            "needs.publication_gate.outputs.run_attempt == github.run_attempt",
            body,
        )
        self.assertIn("An unavailable sample is `report_incomplete`; an empty sample is `noop`", body)
        self.assertIn("leave Dreamer disabled unless", body)
        self.assertIn("`workflow_id`", body)
        self.assertIn("informational example only", body)
        self.assertIn("Keep Dreamer's agent jobs read-only", body)

    def test_removed_python_and_broad_factory_helpers_stay_out(self):
        self.assertNotIn("```python", self.guide.lower())
        self.assertNotIn("factory_allows", self.guide)

    def test_factory_local_links_resolve(self):
        for link in re.findall(r"\]\(([^)]+)\)", self.guide):
            if "://" in link:
                continue
            path, _, anchor = link.partition("#")
            target = GUIDE.parent / path if path else GUIDE
            with self.subTest(link=link):
                self.assertTrue(target.is_file())
                if anchor:
                    headings = re.findall(r"^#{1,6} (.+)$", target.read_text(encoding="utf-8"), re.M)
                    anchors = [
                        re.sub(r"[^\w -]", "", heading.lower()).replace(" ", "-")
                        for heading in headings
                    ]
                    self.assertIn(anchor, anchors)


if __name__ == "__main__":
    unittest.main()
