"""Offline checks of the Repo Factory prompt; no API calls or dispatch."""

from pathlib import Path
import re
import unittest


ROOT = Path(__file__).resolve().parents[4]
GUIDE = ROOT / ".github/aw/repo-factory.md"
PUBLIC_GUIDE = ROOT / "docs/src/content/docs/guides/repo-factory.md"


class RepoFactoryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.guide = GUIDE.read_text(encoding="utf-8")
        cls.public_guide = PUBLIC_GUIDE.read_text(encoding="utf-8")

    def guidance_pages(self):
        return (self.guide, self.public_guide)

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
            "Do not generate factory-wide admission",
            "Unrelated PR checks and concurrent CI must not block agent execution",
            "`inlined-imports: true`",
            "`memory/<workflow>`",
        ):
            with self.subTest(required=required):
                self.assertIn(required, contract)
        for anchor in (
            "trigger-and-integrity-checks",
            "dreamer-evidence-and-improvement-policy",
            "post-merge-smoke-tests",
            "regression-scenarios",
        ):
            self.assertIn(f"](#{anchor})", prefix)
            headings = re.findall(r"^## (.+)$", self.guide, re.M)
            self.assertIn(anchor, [heading.lower().replace(" ", "-") for heading in headings])

    def test_factory_defaults_exclude_shared_admission(self):
        for page in self.guidance_pages():
            body = " ".join(page.split())
            for required in ("capacity reservations", "active-workflow scans",
                             "prefilter or publication gates", "independent agents and humans",
                             "not an atomic repository-wide capacity guarantee"):
                with self.subTest(required=required):
                    self.assertIn(required, body.lower())
            for obsolete in ("three active coding work items", "shared coding capacity",
                             "pause admission", "Required CI must be healthy",
                             "needs.publication_gate", "ready=false", "#factory-gates",
                             "count `in_progress`, not `queued`"):
                with self.subTest(obsolete=obsolete):
                    self.assertNotIn(obsolete, body)

    def test_token_events_and_merge_checks_agree(self):
        for page in self.guidance_pages():
            body = " ".join(page.split())
            for required in ("`GITHUB_TOKEN`", "`opened`, `synchronize`,",
                             "`reopened` events", "**approval-required**",
                             "**Approve workflows to run**", "`ready_for_review`",
                             "suppressed", "final pr head sha",
                             "failed ci is not passing", "branch protection"):
                with self.subTest(required=required):
                    self.assertIn(required.lower(), body.lower())

    def test_offline_regression_scenarios_distinguish_execution_and_delivery(self):
        scenarios = self.guide.split("## Regression scenarios\n", 1)[1]
        cases = dict(
            (case, outcome)
            for case, outcome in re.findall(r"^\| ([^|]+) \| ([^|]+) \|$", scenarios, re.M)
        )
        for case, outcome in (
            ("An unrelated PR check is missing, pending, or failed (test each separately)",
             "can process an otherwise eligible issue"),
            ("Unrelated CI is running", "without waiting for that CI"),
            ("No eligible issue", "`noop`; no assignment or draft PR"),
            ("The selected target is stale", "reject the write and hand off"),
            ("A required target read fails", "`report_incomplete`, not `noop`"),
            ("A job is green but the agent was skipped or safe-output delivery is unconfirmed",
             "do not claim the agent ran without execution evidence or claim publication without delivery evidence"),
        ):
            with self.subTest(case=case):
                self.assertIn(outcome.lower(), cases.get(case, "").lower())
        self.assertIn("must not suppress useful work", " ".join(self.public_guide.split()))
        self.assertIn("#regression-scenarios", self.public_guide)
        for page in self.guidance_pages():
            self.assertIn("A green job does not prove the agent ran or published", " ".join(page.split()))

    def test_dreamer_distinguishes_empty_from_missing_evidence(self):
        body = " ".join(self.guide.split())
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
