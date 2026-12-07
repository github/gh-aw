"""Regression checks for schema consistency duplicate-search handling."""

import json
import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parent.parent


class SchemaConsistencyCheckerIntegrityTests(unittest.TestCase):
    def test_incomplete_duplicate_search_fails_closed_per_finding(self):
        source = (ROOT / ".github/workflows/schema-consistency-checker.md").read_text()
        text = re.sub(r"\s+", " ", source)
        self.assertIn("do not treat it as an empty result or create an issue for that finding", text)
        self.assertIn("Do not retry filtered content through other tools, shell commands, or other transports", text)
        self.assertIn("Continue checking independent findings when possible", text)
        self.assertIn("call `report_incomplete` with the affected findings and the blocker", text)
        self.assertIn("do not call `noop` or claim that deduplication completed", text)
        self.assertIn("deduplicate-by-title: true", source)

    def test_max_turns_descriptions_acknowledge_agy_restriction(self):
        schema = json.loads((ROOT / "pkg/parser/schemas/main_workflow_schema.json").read_text())
        top_level = schema["properties"]["max-turns"]["description"]
        engine_level = schema["$defs"]["engine_config"]["oneOf"][1]["properties"]["max-turns"]["description"]
        self.assertIn("Agy does not support this field", top_level)
        self.assertIn("Agy does not support either field", engine_level)


if __name__ == "__main__":
    unittest.main()
