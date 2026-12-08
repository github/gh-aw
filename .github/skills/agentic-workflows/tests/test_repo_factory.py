"""Offline checks of the Repo Factory prompt; no API calls or dispatch."""

from pathlib import Path
import re
import unittest


ROOT = Path(__file__).resolve().parents[4]
GUIDE = ROOT / ".github/aw/repo-factory.md"


class RepoFactoryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.guide = GUIDE.read_text()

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
            "`report-failure-as-issue` and `report-failed-jobs` (both default `true`)",
            "detection's `report-as-issue`", "Do not dispatch at bootstrap",
            "explicit dry-run authorization",
        ):
            with self.subTest(required=required):
                self.assertIn(required, contract)
        for anchor in (
            "dreamer-evidence-and-improvement-policy",
        ):
            self.assertIn(f"](#{anchor})", prefix)
            headings = re.findall(r"^## (.+)$", self.guide, re.M)
            self.assertIn(anchor, [heading.lower().replace(" ", "-") for heading in headings])

    def test_prompt_omits_admission_policy_and_python_code(self):
        self.assertNotIn("admission", self.guide.lower())
        self.assertNotIn("```python", self.guide.lower())
        self.assertNotIn("factory_allows", self.guide)
        self.assertNotIn("publication_recheck", self.guide)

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
