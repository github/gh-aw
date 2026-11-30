"""Regression tests for the actual UTF-8 byte budget and prefix boundary."""

import importlib.util
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("check-instruction-prefixes.py")
SPEC = importlib.util.spec_from_file_location("instruction_prefixes", SCRIPT)
CHECKER = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CHECKER)


class InstructionPrefixTests(unittest.TestCase):
    def check_bytes(self, data, workflow=False):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "instructions.md"
            if workflow:
                path = Path(directory) / ".github" / "workflows" / "workflow.md"
                path.parent.mkdir(parents=True)
            path.write_bytes(data)
            return CHECKER.inspect(path)

    def test_contract_boundary_counts_utf8_bytes_not_characters(self):
        for size, accepted in ((7500, True), (7501, False)):
            with self.subTest(size=size):
                result = self.check_bytes("é".encode() * 3750 + b"x" * (size - 7500))
                self.assertEqual(result["total_bytes"], size)
                self.assertEqual(not result["errors"], accepted)

    def test_marker_must_end_within_budget_including_instruction_metadata(self):
        for end, accepted in ((7500, True), (7501, False)):
            with self.subTest(end=end):
                metadata = b"---\ndescription: test\n---\n"
                data = metadata + b"x" * (end - len(metadata) - len(CHECKER.MARKER) - 1)
                data += b"\n" + CHECKER.MARKER + b"\n" + b"optional detail\n" * 1000
                result = self.check_bytes(data)
                self.assertEqual(result["contract_bytes"], end)
                self.assertEqual(result["visible_bytes"], 8000)
                self.assertEqual(result["omitted_bytes"], len(data) - 8000)
                self.assertEqual(not result["errors"], accepted)

    def test_workflow_frontmatter_does_not_consume_prompt_budget(self):
        metadata = b"---\n" + b"description: metadata\n" * 1000 + b"---\n"
        body = b"x" * (7500 - len(CHECKER.MARKER) - 1)
        body += b"\n" + CHECKER.MARKER + b"\n" + b"optional detail\n" * 1000
        result = self.check_bytes(metadata + body, workflow=True)
        self.assertGreater(result["total_bytes"], 8000)
        self.assertEqual(result["contract_bytes"], 7500)
        self.assertEqual(result["visible_bytes"], 8000)
        self.assertEqual(result["omitted_bytes"], len(body) - 8000)
        self.assertFalse(result["errors"])

    def test_workflow_frontmatter_with_utf8_bom_does_not_consume_prompt_budget(self):
        metadata = b"\xef\xbb\xbf---\n" + b"description: metadata\n" * 1000 + b"---\n"
        body = b"short"
        result = self.check_bytes(metadata + body, workflow=True)
        self.assertEqual(result["total_bytes"], len(metadata) + len(body))
        self.assertEqual(result["contract_bytes"], len(body))
        self.assertEqual(result["visible_bytes"], len(body))
        self.assertEqual(result["omitted_bytes"], 0)
        self.assertFalse(result["errors"])

    def test_marker_inside_code_example_does_not_hide_required_tail(self):
        result = self.check_bytes(b"```markdown\n" + CHECKER.MARKER + b"\n```\n" + b"x" * 8000)
        self.assertTrue(any("code fences" in error for error in result["errors"]))

    def test_rejects_duplicate_markers_and_unclosed_frontmatter(self):
        for data in (
            CHECKER.MARKER + b"\n" + CHECKER.MARKER,
            b"---\ndescription: test\n" + CHECKER.MARKER,
        ):
            with self.subTest(data=data):
                self.assertTrue(self.check_bytes(data)["errors"])

    def test_missing_files_and_invalid_utf8_fail_explicitly(self):
        with tempfile.TemporaryDirectory() as directory:
            missing = Path(directory) / "missing.md"
            invalid = Path(directory) / "invalid.md"
            invalid.write_bytes(b"\xff")
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(missing), str(invalid)],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(result.returncode, 1)
            self.assertIn(str(missing), result.stderr)
            self.assertIn(str(invalid), result.stderr)

    def test_developer_cache_commands_preserve_provisioned_caches(self):
        root = SCRIPT.parent.parent
        guidance = (root / ".github/skills/developer/SKILL.md").read_text()
        command = re.search(r"```bash\n  (export GOCACHE=.*?)\n  ```", guidance, re.DOTALL)
        self.assertIsNotNone(command)
        names = ("GOCACHE", "GOMODCACHE", "GOLANGCI_LINT_CACHE", "npm_config_cache")
        for configured in ((), ("GOMODCACHE",), names):
            with self.subTest(configured=configured), tempfile.TemporaryDirectory() as directory:
                env = {key: value for key, value in os.environ.items() if key not in names}
                env["TMPDIR"] = directory + "/space in path"
                env.update({name: directory + "/provisioned " + name for name in configured})
                result = subprocess.run(
                    ["bash", "-c", command.group(1) + '\nprintf "%s\\n" "$GOCACHE" "$GOMODCACHE" "$GOLANGCI_LINT_CACHE" "$npm_config_cache"'],
                    env=env, capture_output=True, text=True, check=True,
                )
                suffixes = ("gh-aw-go-build", "gh-aw-go-mod", "gh-aw-golangci-lint", "gh-aw-npm-cache")
                expected = [env.get(name, env["TMPDIR"] + "/" + suffix) for name, suffix in zip(names, suffixes)]
                self.assertEqual(result.stdout.splitlines(), expected)


if __name__ == "__main__":
    unittest.main()
