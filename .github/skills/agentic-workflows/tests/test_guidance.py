"""Documentation contract regressions, not an LLM or live workflow evaluation."""

import hashlib
import json
from pathlib import Path
import posixpath
import re
import unittest
from urllib.parse import urljoin


SKILL = Path(__file__).resolve().parents[1]
ROOT = SKILL.parents[2]
DEBUG_GUIDE = ROOT / ".github/aw/debug-agentic-workflow.md"
GUIDES = (ROOT / ".github/aw/debug-model-engine-misconfiguration.md",)
BOOTSTRAP = ROOT / ".github/aw/debug-bootstrap.md"
EVIDENCE_GUIDE = ROOT / ".github/aw/debug-workflow-evidence.md"
SCENARIOS = ROOT / ".github/aw/debug-scenarios.md"
COMPILATION = ROOT / ".github/aw/debug-compilation.md"
LIVE_TESTING = ROOT / ".github/aw/debug-live-testing.md"
HEALTH = ROOT / ".github/aw/debug-workflow-health.md"
TRIAGE = ROOT / ".github/aw/debug-evidence-triage.md"
FIXTURES = json.loads((SKILL / "tests/fixtures.json").read_text())
ANCHOR = "#model-and-engine-misconfiguration"


def heading_anchor(heading):
    return re.sub(r"[^\w -]", "", heading.lower()).replace(" ", "-")


def normalized(text):
    return " ".join(text.split())


def has_dreaming_implementation_heading(text):
    headings = re.findall(r"^#{1,6}\s+(.+?)\s*#*\s*$", text, re.MULTILINE)
    return any(heading.strip().lower() == "write the dreaming prompt" for heading in headings)


def checklist(text):
    if "## Model and engine misconfiguration\n" not in text:
        return text
    return text.split("## Model and engine misconfiguration\n", 1)[1].split("\n## ", 1)[0]


class GuidanceTests(unittest.TestCase):
    def test_ci_optimization_is_a_lazy_authoring_topic(self):
        topic = "ci-optimization.md"
        for name, heading in (
            ("create-agentic-workflow.md", "Load only matching topic references:"),
            ("update-agentic-workflow.md", "Load these additional files only when relevant:"),
        ):
            guide = ROOT / ".github/aw" / name
            prefix = guide.read_bytes()[:7500].split(b"<!-- instruction-prefix-end -->")[0]
            with self.subTest(guide=name):
                required, _, optional = prefix.decode().partition(heading)
                self.assertNotIn(topic, required)
                self.assertIn(f"]({topic})", optional.split("\n## ", 1)[0])
        fallback = json.loads((ROOT / "pkg/cli/data/agentic_workflows_fallback_aw_files.json").read_text())
        self.assertIn(topic, fallback)
        router, inventory = (SKILL / "SKILL.md").read_text().split("<!-- instruction-prefix-end -->")
        self.assertNotIn(topic, router)
        self.assertIn(f"`.github/aw/{topic}`", inventory)

    def test_ci_optimization_scenario_guidance_survives_prefix_reads(self):
        guide = (ROOT / ".github/aw/ci-optimization.md").read_bytes()
        prefix, marker, _ = guide.partition(b"<!-- instruction-prefix-end -->")
        self.assertLessEqual(len(prefix) + len(marker), 7500)
        contract = normalized(prefix.decode())
        scenarios = FIXTURES["ci_optimization"]
        for case in scenarios["common"] + scenarios["cases"]:
            with self.subTest(case=case["id"]):
                for rule in case["required"]:
                    self.assertIn(rule, contract)

    def test_agentic_engine_selection_routes_survive_prefix_reads(self):
        for name in (
            "create-agentic-workflow.md", "designer.md",
            "update-agentic-workflow.md", "custom-declarative-agentic-engine.md",
            "syntax-engine.md",
        ):
            guide = ROOT / ".github/aw" / name
            with self.subTest(guide=name):
                self.assertIn("](agentic-engine.md)", guide.read_bytes()[:7500].decode("utf-8"))
        for guide in (
            ROOT / ".github/skills/agentic-workflows/SKILL.md",
            ROOT / "pkg/cli/data/agentic_workflows_skill.md",
        ):
            with self.subTest(guide=guide):
                self.assertIn(".github/aw/agentic-engine.md", guide.read_bytes()[:7500].decode("utf-8"))
        skill = ROOT / ".github/skills/agentic-engine/SKILL.md"
        self.assertIn("](../../aw/agentic-engine.md)", skill.read_text())

    def test_agentic_engine_selection_contract(self):
        guide = ROOT / ".github/aw/agentic-engine.md"
        prefix, marker, _ = guide.read_bytes().partition(b"<!-- instruction-prefix-end -->")
        self.assertTrue(marker)
        self.assertLessEqual(len(prefix) + len(marker), 7500)
        contract = normalized(prefix.decode("utf-8"))
        for required in (
            "Honor an engine explicitly requested by the user or recorded in repository-root",
            "`preferences.md`", "Do not infer or recommend an engine from repository signals",
            "If neither the user nor repository `preferences.md` specifies an engine, do not",
            "Omit `engine` and let the compiler apply its default",
            "do not silently substitute another engine",
            "Preserve engine and inference on unrelated updates",
            "Do not execute scripts, install tools",
            "Never weaken required security controls", "store no credentials",
            "Propose preference changes only when asked",
        ):
            with self.subTest(required=required):
                self.assertIn(required, contract)
        self.assertNotIn("default to `engine:", contract)
        self.assertNotIn("recommend a preference entry", contract)

    def test_inference_selection_contract_survives_prefix_reads(self):
        guide = ROOT / ".github/aw/agentic-engine.md"
        contract = normalized(guide.read_text().split("<!-- instruction-prefix-end -->")[0])
        for required in (
            "With no clearer inference choice, default to GitHub Copilot inference",
            "`permissions.copilot-requests: write`",
            "organization-owned repo has centralized Copilot billing and Actions token access",
            "Personal repos are ineligible",
            "Otherwise omit the permission",
            "if already authorized, list Actions secret names",
            "Match documented provider names",
            "never read or log values",
            "mark availability unknown",
        ):
            with self.subTest(required=required):
                self.assertIn(required, contract)

    def test_creator_omits_unspecified_engine_and_uses_compiler_default(self):
        creator = ROOT / ".github/aw/create-agentic-workflow.md"
        prefix = normalized(creator.read_bytes()[:7500].decode("utf-8"))
        self.assertIn("Do not infer or recommend an engine", prefix)
        self.assertIn("when none is specified, omit `engine` and use the compiler default", prefix)
        self.assertNotIn("default to `engine:", prefix)

        designer = (ROOT / ".github/aw/designer.md").read_text()
        template = designer.split("## Generation Template\n", 1)[1]
        engine_phase = designer.split("### Phase 7: Agentic engine and inference\n", 1)[1].split(
            "\n### Phase 7b:", 1
        )[0]
        self.assertIn("otherwise do not recommend one", engine_phase)
        self.assertIn("use the compiler default", engine_phase)
        self.assertIn("otherwise omit it and use the compiler default", designer)
        self.assertNotIn("engine:", template)
        self.assertNotIn("# model:", template)

        design = (ROOT / ".github/aw/create-agentic-workflow-design.md").read_text()
        self.assertIn("Include `engine` only when explicitly selected", design)

    def test_browser_decision_routes_survive_prefix_reads(self):
        route = "playwright.md#browser-decision-and-readiness"
        for name in (
            "github-agentic-workflows.md", "create-agentic-workflow.md",
            "designer.md", "update-agentic-workflow.md",
            "create-agentic-workflow-validation.md", "debug-agentic-workflow.md",
            "designer-mappings.md", "syntax-tools-imports.md", "visual-regression.md",
        ):
            guide = ROOT / ".github/aw" / name
            data = guide.read_bytes()
            contract = data.split(b"<!-- instruction-prefix-end -->", 1)[0]
            with self.subTest(guide=name):
                self.assertLessEqual(len(contract), 7500)
                self.assertIn(route, data[:7500].decode("utf-8"))
                for link in re.findall(r"\]\(([^)]+)\)", contract.decode("utf-8")):
                    if link.startswith("https://"):
                        continue
                    path, _, anchor = link.partition("#")
                    target = guide.parent / path if path else guide
                    self.assertTrue(target.is_file(), link)
                    if anchor:
                        headings = re.findall(r"^#{1,6} (.+)$", target.read_text(), re.MULTILINE)
                        self.assertIn(anchor, [heading_anchor(heading) for heading in headings], link)

    def test_browser_decision_covers_rendered_and_static_only_work(self):
        guide = ROOT / ".github/aw/playwright.md"
        contract = normalized(guide.read_text().split("<!-- instruction-prefix-end -->", 1)[0])
        for required in (
            "Rendered pages", "JavaScript interactions", "UI/navigation flows",
            "screenshots", "browser-based accessibility/E2E checks",
            "Source-only edits/reviews", "API checks", "plain-text documentation retrieval",
            "Do not add a browser", 'not just the word "browser"',
            "compiler provisions CLI, skills, and Chromium",
            "never install during agent execution", "Same-sandbox loopback needs no `local`",
            "startup, directory creation, bounded `curl` readiness, and PID cleanup",
            "trailing", "normalized away", "exact full-command",
            "Never use unrestricted Bash", "asynchronous shell mode",
            "artifact publication", "required browser checks failed",
            "mounted upload staging directory", "staging-relative `allowed-paths`",
            "No-dispatch requests prohibit hosted execution, not explicitly authorized local work",
            "grants no execution or live-test authorization",
        ):
            with self.subTest(required=required):
                self.assertIn(required, contract)

    def test_browser_network_mappings_do_not_require_local_ecosystem(self):
        mappings = (ROOT / ".github/aw/designer-mappings.md").read_text()
        syntax = (ROOT / ".github/aw/syntax-tools-imports.md").read_text()
        visual = (ROOT / ".github/aw/visual-regression.md").read_text()
        self.assertIn("loopback is available by default; do not add `local`", mappings)
        self.assertIn("retrieve plain-text web pages/docs", mappings)
        self.assertIn("inspect rendered pages, test UI flows, or capture screenshots", mappings)
        self.assertNotIn("restrict network to `local` + `playwright`", syntax)
        self.assertNotIn("    - local\n", visual)
        self.assertIn("does not supply that application lifecycle", normalized(visual))

    def test_split_creator_routes_resolve_without_hidden_tail_reads(self):
        creator = ROOT / ".github/aw/create-agentic-workflow.md"
        topics = (
            "create-agentic-workflow-design.md",
            "create-agentic-workflow-validation.md",
            "create-agentic-workflow-evaluation.md",
        )
        prefix = creator.read_bytes()[:8000].decode("utf-8")
        for topic in topics:
            with self.subTest(topic=topic):
                self.assertIn(f"]({topic})", prefix)
                self.assertLessEqual(len((creator.parent / topic).read_bytes()), 7500)
        for source in (creator, *(creator.parent / topic for topic in topics)):
            for link in re.findall(r"\]\(([^)]+)\)", source.read_text()):
                if link.startswith("https://"):
                    continue
                path, _, anchor = link.partition("#")
                target = source.parent / path if path else source
                with self.subTest(source=source.name, link=link):
                    self.assertTrue(target.is_file())
                    if anchor:
                        headings = re.findall(r"^#{1,6} (.+)$", target.read_text(), re.MULTILINE)
                        self.assertIn(anchor, [heading_anchor(heading) for heading in headings])

    def test_creator_requires_references_and_distinguishes_incomplete_from_noop(self):
        creator = (ROOT / ".github/aw/create-agentic-workflow.md").read_text()
        required_reads = creator.split("## Load These References First\n", 1)[1].split(
            "\n## Modes\n", 1
        )[0]
        paths = (
            "intent.md", "github-agentic-workflows.md", "workflow-editing.md",
            "workflow-constraints.md", "workflow-patterns.md", "safe-outputs.md",
            "syntax.md", "mcp-clis.md",
        )
        for earlier, later in zip(paths, paths[1:]):
            with self.subTest(earlier=earlier, later=later):
                self.assertLess(required_reads.index(earlier), required_reads.index(later))
        self.assertIn("stop and report its path", required_reads)
        self.assertIn("`report_incomplete`", required_reads)
        self.assertIn("reserve `noop`", required_reads)

    def test_persona_evaluator_excludes_ambient_guidance_or_marks_contamination(self):
        workflow = (ROOT / ".github/workflows/agent-persona-explorer.md").read_text()
        probe = workflow.split("### Paired prefix probe\n", 1)[1].split(
            "\n## Phase 4:", 1
        )[0]
        evaluator = workflow.split("## agent: `persona-evaluator`\n", 1)[1]
        frontmatter = workflow.split("---\n", 2)[1]
        self.assertIn("id: pi", frontmatter)
        self.assertIn("model-provider: github", frontmatter)
        self.assertNotIn("id: claude", frontmatter)
        self.assertIn("bare: true", frontmatter)
        self.assertIn('"method": "pi-subagent-tool"', workflow)
        self.assertIn("`subagent` tool", workflow)
        self.assertNotIn("Claude Code sub-agent", workflow)
        for label, source in (("probe", probe), ("evaluator", evaluator)):
            with self.subTest(source=label):
                self.assertIn("ambient", source)
                self.assertIn("AGENTS.md", source)
                self.assertIn("skill inventories", source)
                self.assertIn("contaminated", source)

    def test_execution_routes_and_completion_survive_prefix_only_reads(self):
        contracts = {
            "AGENTS.md": ("make agent-report-progress", "make recompile", "pkg/logger", "prompt-token-efficiency"),
            ".github/aw/github-agentic-workflows.md": ("syntax.md", "safe-outputs.md", "gh aw compile", "squad.md"),
            ".github/aw/create-agentic-workflow.md": (
                "read-only", "create-agentic-workflow-design.md", "create-agentic-workflow-validation.md",
                "gh aw compile <workflow-id>", "noop", "Default:",
            ),
            ".github/aw/debug-agentic-workflow.md": (
                "Non-dry-run dispatch remains prohibited",
                "before dispatching a modified workflow from a published feature branch",
                "debug-security-review.md", "Report mode", "#collect-existing-evidence",
            ),
            ".github/skills/agentic-workflows/SKILL.md": (
                "Create a new connector:", ".github/aw/squad.md",
                "tools.work-queue", "Token acquisition/refresh",
            ),
        }
        for name, required in contracts.items():
            data = (ROOT / name).read_bytes()
            prefix = data[:7500].decode("utf-8", errors="ignore")
            for rule in required:
                with self.subTest(path=name, rule=rule):
                    self.assertIn(rule, prefix)

    def test_upgrade_playbook_is_routed_from_both_dispatchers_and_legacy_entries(self):
        for path in (
            ".github/skills/agentic-workflows/SKILL.md",
            "pkg/cli/data/agentic_workflows_skill.md",
        ):
            prefix = (ROOT / path).read_bytes()[:7500].decode("utf-8", errors="ignore")
            route = next(line for line in prefix.splitlines() if "fix deprecations:" in line)
            with self.subTest(dispatcher=path):
                self.assertIn("`upgrade-playbook.md`", route)
        for name in ("upgrade-agentic-workflows.md", "update-agentic-workflow.md"):
            with self.subTest(entry=name):
                entry = (ROOT / ".github/aw" / name).read_bytes()[:7500].decode("utf-8")
                self.assertIn("](upgrade-playbook.md)", entry)
        fallback = json.loads((ROOT / "pkg/cli/data/agentic_workflows_fallback_aw_files.json").read_text())
        self.assertIn("upgrade-playbook.md", fallback)

    def test_upgrade_playbook_preserves_migration_and_verification_gates(self):
        data = (ROOT / ".github/aw/upgrade-playbook.md").read_bytes()
        self.assertLessEqual(len(data), 7500)
        contract = normalized(data.decode("utf-8"))
        for required in (
            "`gh aw upgrade`", "`gh aw update [workflow-or-package]`", "`gh aw fix --write`",
            "`--skip-extension-upgrade`", "`--no-merge`", "`--no-compile`",
            "upstream-managed", "Do not invent Jira sites", "digest-protected connector plan",
            "`model-routing: false`", "Do not describe partial compilation",
            "explicitly requests a dry run", "exact non-secret errors",
        ):
            with self.subTest(rule=required):
                self.assertIn(required, contract)

    def test_connector_creation_routes_to_spec_and_skill(self):
        skill = ROOT / ".github/skills/create-connector/SKILL.md"
        spec = ROOT / "docs/src/content/docs/specs/connector-specification.md"
        guide = ROOT / ".github/aw/connectors.md"
        self.assertTrue(spec.is_file())
        text = skill.read_text()
        self.assertIn("name: create-connector", text)
        for boundary in (
            "Importing alone must select nothing",
            "secret NAMES",
            "An agent-phase test DOES contact the provider",
            "explicit effect scope",
        ):
            with self.subTest(boundary=boundary):
                self.assertIn(boundary.lower(), text.lower())
        self.assertIn("../skills/create-connector/SKILL.md", guide.read_text())
        for router in (SKILL / "SKILL.md", ROOT / "pkg/cli/data/agentic_workflows_skill.md"):
            with self.subTest(router=router):
                self.assertIn("Create a new connector:", router.read_text())
                self.assertIn(".github/skills/create-connector/SKILL.md", router.read_text())
        for link in re.findall(r"\]\(([^)]+)\)", text):
            with self.subTest(link=link):
                path, _, anchor = link.partition("#")
                target = skill.parent / path
                self.assertTrue(target.is_file())
                if anchor:
                    headings = re.findall(r"^#{1,6} (.+)$", target.read_text(), re.MULTILINE)
                    self.assertIn(anchor, [heading_anchor(heading) for heading in headings])
        spec_text = spec.read_text()
        for contract in (
            "There is no public connector `context`",
            "github.com/gh-aw/connectors/v1",
            "Importing a declaration selects nothing",
            "experimental",
            "responseResourceInputs",
            "operational: false",
            "synthetic contract",
        ):
            with self.subTest(contract=contract):
                self.assertIn(contract, spec_text)

    def test_ad_hoc_recommendations_name_defaults_and_bound_targets(self):
        creator = normalized((ROOT / ".github/aw/create-agentic-workflow.md").read_text())
        self.assertIn("For other material undefined terms, label a reasonable `Default:`", creator)
        for contract in (
            "Verify config files named in the request",
            "if missing, do not guess; use `report_incomplete` if their absence prevents meaningful work",
            "what “adds” covers",
            "lockfile scope",
            "zero-item behavior",
            "in the proposed prompt, not only notes",
        ):
            with self.subTest(contract=contract):
                self.assertIn(contract, creator)

        safe_outputs = normalized((ROOT / ".github/aw/safe-outputs-content.md").read_text())
        self.assertIn('Avoid `target: "*"` when a workflow needs to act on the triggering issue/PR and one known tracker', safe_outputs)
        self.assertIn('`target: "triggering"`', safe_outputs)
        self.assertIn("tracker's explicit issue/PR number", safe_outputs)

        triggers = normalized((ROOT / ".github/aw/create-agentic-workflow-trigger-details.md").read_text())
        self.assertIn("`opened` and process that event only when `github.event.issue.milestone != null`", triggers)
        self.assertIn("events-that-trigger-workflows#issues", triggers)

    def test_persona_measurement_inputs_and_in_place_reports(self):
        creator = (ROOT / ".github/aw/create-agentic-workflow.md").read_bytes()
        contract = normalized(creator.split(b"<!-- instruction-prefix-end -->", 1)[0].decode("utf-8"))
        self.assertIn("require measurement inputs (e.g. WCAG size classes)", contract)
        self.assertIn("if missing, mark the scenario incomplete, never default the inputs", contract)
        self.assertLessEqual(len(creator), 7986)

        evaluation = normalized((ROOT / ".github/aw/create-agentic-workflow-evaluation.md").read_text())
        self.assertIn("except missing measurement inputs", evaluation)
        self.assertIn("scenario incomplete; never default them", evaluation)

        report = normalized((ROOT / ".github/aw/report.md").read_text())
        for required in (
            "use `add-comment` or update its body in place with `update-issue`",
            'target: "*"',
            "required-labels: [weekly-report]",
            'required-title-prefix: "Weekly Status:"',
            "operation: replace-island",
            "if no match exists",
            "report ambiguity if multiple match",
        ):
            with self.subTest(required=required):
                self.assertIn(required, report)
        safe_outputs = (ROOT / ".github/aw/safe-outputs.md").read_bytes()[:8000].decode("utf-8")
        self.assertIn("`update-issue` scope keys `target`, `required-labels`, and `required-title-prefix`", safe_outputs)
        self.assertIn("](safe-outputs-management.md)", safe_outputs)

    def test_pr_policy_checks_use_trusted_policy_sources(self):
        triggers = normalized((ROOT / ".github/aw/triggers.md").read_text())
        self.assertIn(
            "read the policy from the default branch or a CODEOWNERS-protected path, never the PR head",
            triggers,
        )

    def test_trigger_prefix_and_milestone_tool_guidance(self):
        triggers = (ROOT / ".github/aw/triggers.md").read_bytes()
        self.assertIn(
            b"By default, `pull_request` triggers block all forks and only allow PRs from the same repository.",
            triggers[:8000],
        )

        mcp_tools = normalized((ROOT / ".github/aw/github-mcp-server-tools.md").read_text())
        self.assertIn("do not expose a milestone list/read operation", mcp_tools)
        self.assertIn("report milestone data unavailable", mcp_tools)

        trigger_details = normalized(
            (ROOT / ".github/aw/create-agentic-workflow-trigger-details.md").read_text()
        )
        for required in (
            "an `issues: read` token",
            "actions/github-script",
            "github.paginate(github.rest.issues.listMilestones",
            "github.rest.issues.listMilestones",
            "each milestone's `due_on` value",
            "do not infer them",
        ):
            with self.subTest(required=required):
                self.assertIn(required, trigger_details)

        safe_outputs = (ROOT / ".github/aw/safe-outputs.md").read_bytes()[:8000].decode("utf-8")
        self.assertIn("safe-outputs-content.md#create-pull-request-review-comment", safe_outputs)
        content = (ROOT / ".github/aw/safe-outputs-content.md").read_text()
        self.assertIn("- `create-pull-request-review-comment:`", content)

    def test_workflow_guidance_covers_deterministic_checks_outputs_and_pr_diffs(self):
        patterns = normalized((ROOT / ".github/aw/workflow-patterns.md").read_text())
        self.assertIn("Prefer `steps:` for fixed checks such as status probes, deterministic diffs, or policy tests", patterns)

        safe_outputs = normalized((ROOT / ".github/aw/safe-outputs.md").read_text())
        self.assertIn("Set `max` explicitly for `create-issue` and `add-comment`", safe_outputs)
        self.assertIn("state the reason in the workflow instructions", safe_outputs)

        triggers = normalized((ROOT / ".github/aw/triggers.md").read_text())
        for contract in ("`previous_filename`", "`fetch-depth: 0`", "three-dot diff"):
            with self.subTest(contract=contract):
                self.assertIn(contract, triggers)

    def test_local_sdlc_routes_to_squad_alongside_workflow_creation(self):
        for path, workflow_route in (
            (".github/skills/agentic-workflows/SKILL.md", "- Design workflows from scratch"),
            ("pkg/cli/data/agentic_workflows_skill.md", "- Design workflows from scratch"),
        ):
            content = (ROOT / path).read_text()
            route = next(line for line in content.splitlines() if line.startswith("- ") and "Local SDLC issue bootstrap" in line)
            with self.subTest(router=path):
                self.assertIn(".github/aw/squad.md", route)
                self.assertLessEqual(len(route.split()), 12)
                self.assertIn(workflow_route, content)

    def test_dispatcher_entry_prompt_contract_fits_prefix(self):
        paths = (".github/skills/agentic-workflows/SKILL.md", "pkg/cli/data/agentic_workflows_skill.md")
        for path in paths:
            data = (ROOT / path).read_bytes()
            marker = b"<!-- instruction-prefix-end -->"
            prefix, found, _ = data.partition(marker)
            with self.subTest(dispatcher=path):
                self.assertTrue(found)
                self.assertEqual(data.count(marker), 1)
                self.assertLessEqual(len(prefix) + len(marker), 7500)
                contract = normalized((prefix + marker).decode("utf-8"))
                for required in (
                    "Do not create/edit workflows unless requested",
                    "Do not dispatch for evidence",
                    "never bypass gates or retry authorization failures",
                    "safe-outputs.md",
                    "verification/output contract",
                    "`noop`",
                    "`report_incomplete`",
                    "failure clustering",
                    "debug-bootstrap.md",
                    "resolved guidance repository/ref",
                    "asciicharts.md",
                    "never merge manifest-only PRs",
                    "Bash is enabled by default",
                    "`gh aw run` over",
                    "also load `.github/aw/work-queue.md` after the primary prompt",
                    "Use only authorized tools/credentials",
                    "never expose secrets",
                ):
                    self.assertIn(required, contract)

    def test_squad_is_discoverable_from_instructions_and_pattern_router(self):
        for path in (
            ".github/aw/instructions.md",
            ".github/aw/github-agentic-workflows.md",
            ".github/aw/patterns.md",
        ):
            content = normalized((ROOT / path).read_text())
            with self.subTest(instructions=path):
                self.assertIn("squad.md", content)
                self.assertIn("local", content.lower())
        fallback = json.loads((ROOT / "pkg/cli/data/agentic_workflows_fallback_aw_files.json").read_text())
        self.assertIn("squad.md", fallback)
        skill = (SKILL / "SKILL.md").read_text()
        self.assertIn("- `.github/aw/squad.md`", skill)

    def test_squad_bootstrap_prompt_is_verbatim(self):
        guide = (ROOT / ".github/aw/squad.md").read_bytes()
        block = guide.split(b"```text\n", 1)[1].split(b"\n```", 1)[0]
        self.assertEqual(
            hashlib.sha256(block).hexdigest(),
            "3a59b74939616d97b41ebb161fe302a2f329de031efd9422aabc829374407f11",
        )

    def test_squad_bootstrap_requires_local_intent_and_preserves_existing_teams(self):
        guide = normalized((ROOT / ".github/aw/squad.md").read_text().split("```text", 1)[0])
        for required in (
            "Substantial work or a mention of Squad alone is not enough",
            "Keep explicit GitHub Actions automation requests on the workflow routes",
            "establish local SDLC intent before including setup authorization",
            "If Squad is already initialized, use the existing team",
            "unless the user explicitly requests reinitialization",
            "for a coding agent",
            "Copy the entire `<details>` section from the code block verbatim",
            "do not paraphrase, customize, or execute the prompt while preparing the issue",
        ):
            with self.subTest(guard=required):
                self.assertIn(required, guide)

    def test_creator_discovers_memory_reuse_before_selecting_persistence(self):
        designer = (ROOT / ".github/aw/designer.md").read_text()
        phase = designer.split("### Phase 4: Data Strategy\n", 1)[1].split("\n### Phase 5:", 1)[0]
        phase = normalized(phase)
        creator = (ROOT / ".github/aw/create-agentic-workflow.md").read_text()
        design = (ROOT / ".github/aw/create-agentic-workflow-design.md").read_text()
        self.assertLess(phase.index("#### Memory reuse checkpoint"), phase.index("Ask:"))
        self.assertIn("](memory.md#scheduled-dreaming)", phase)
        for required in (
            "Before choosing tools or persistence",
            "repeated investigations",
            "growing history or recall cost",
            "stale/contradictory advice",
            "even when the user does not mention memory or dreaming",
            "loading the guide does not mean adding a dreamer",
            "That guide owns the deterministic-first decision, cost gate, and input-scope checks",
            "Apply its decision before loading implementation guidance",
        ):
            with self.subTest(checkpoint=required):
                self.assertIn(required, phase)
        route = "](designer.md#memory-reuse-checkpoint)"
        self.assertIn(route, creator)
        self.assertLess(design.index(route), design.index("### 4. Select tools"))
        self.assertIn("even without an explicit memory or dreaming request", creator)
        memory = (ROOT / ".github/aw/memory.md").read_text()
        self.assertIn("A recurring schedule or a growing note count alone is not enough", normalized(memory))

    def test_dreaming_selection_prefers_deterministic_existing_work(self):
        memory = (ROOT / ".github/aw/memory.md").read_text()
        section = memory.split("## Scheduled dreaming\n", 1)[1].split("\n## ", 1)[0]
        section = normalized(section)
        self.assertLess(section.index("Deterministic cleanup in the existing workflow"), section.index("Bounded review by the already-running agent"))
        self.assertLess(section.index("Bounded review by the already-running agent"), section.index("A separate dreamer"))
        for required in (
            "Use the cheapest sufficient option, in this order",
            "no model invocation",
            "already-running agent; no additional workflow",
            "primary evidence",
            "later consumer",
            "extra workflow, model invocation, and maintenance",
            "Compare total cost",
            "quick design decision, not a separate investigation",
            "defer the dreamer",
            "one-off task",
            "small, current, and cheap to use",
            "does not verify the new assertion's meaning",
            "Never prune canonical ledger evidence or producer task state",
            "If the benefit is uncertain, do not add the dreamer",
        ):
            with self.subTest(cost_gate=required):
                self.assertIn(required, section)
        dreaming = normalized((ROOT / ".github/aw/dreaming.md").read_text())
        self.assertIn("post-agent `noop` does not avoid the model invocation cost", dreaming)

    def test_dreaming_is_discoverable_and_uses_current_memory_contracts(self):
        memory = (ROOT / ".github/aw/memory.md").read_text()
        section = normalized(memory.split("## Scheduled dreaming\n", 1)[1].split("\n## ", 1)[0])
        dreaming = normalized((ROOT / ".github/aw/dreaming.md").read_text())
        creator = normalized((ROOT / ".github/aw/create-agentic-workflow.md").read_text())
        self.assertIn("](memory.md#scheduled-dreaming)", creator)
        self.assertIn("](dreaming.md)", creator)
        self.assertIn("only after the [memory decision and input-scope checks](memory.md#scheduled-dreaming)", creator)
        self.assertIn("](dreaming.md)", section)
        self.assertIn("Do not load implementation details", section)
        self.assertIn("](memory.md#scheduled-dreaming)", dreaming)
        self.assertIn("Load this guide only after", dreaming)
        for implementation in ("```yaml", "max-patch-size", "ledger_note_add"):
            self.assertNotIn(implementation, section)
        self.assertFalse(has_dreaming_implementation_heading(section))
        for heading in ("## Write the Dreaming Prompt", "### Write the dreaming prompt"):
            with self.subTest(heading=heading):
                self.assertTrue(has_dreaming_implementation_heading(heading))
        for router in (SKILL / "SKILL.md", ROOT / "pkg/cli/data/agentic_workflows_skill.md"):
            routing = router.read_text()
            self.assertIn(".github/aw/memory.md#scheduled-dreaming", routing)
            self.assertIn(".github/aw/dreaming.md` only when the decision and input scope justify implementation", routing)
        fallback = json.loads((ROOT / "pkg/cli/data/agentic_workflows_fallback_aw_files.json").read_text())
        self.assertIn("dreaming.md", fallback)
        for required in (
            "filters **persistence**, not reads",
            "logical record IDs",
            "ledger_note_add",
            "ledger_note_vote",
            "mode=ro",
            "not durable success",
            "not atomic",
            "Omission or local deletion does not remove",
            "explicit authorization",
            "consumer",
        ):
            with self.subTest(contract=required):
                self.assertIn(normalized(required), dreaming)
        for guidance in (section, dreaming):
            for link in re.findall(r"\]\(([^)]+)\)", guidance):
                if not link.startswith("https://"):
                    path, _, anchor = link.partition("#")
                    target = (ROOT / ".github/aw") / path
                    with self.subTest(link=link):
                        self.assertTrue(target.is_file())
                        if anchor:
                            headings = re.findall(r"^#{1,6} (.+)$", target.read_text(), re.MULTILINE)
                            self.assertIn(anchor, [heading_anchor(heading) for heading in headings])

    def test_dreaming_cache_scope_is_owned_by_memory_guide(self):
        memory = (ROOT / ".github/aw/memory.md").read_text()
        section = normalized(memory.split("## Scheduled dreaming\n", 1)[1].split("\n## ", 1)[0])
        for required in (
            "scheduled and manual dreamer runs must use the repository's actual default branch",
            "default-branch history only, not PR-local caches",
            "PR merge-ref run may restore an eligible default-branch cache",
            "updates do not flow back to the default branch",
            "Keep PR-local cleanup inside the PR workflow",
            "default keys are workflow-scoped",
            "`scope: repo` broadens eligible restore keys, not GitHub's branch visibility",
            "Do not silently export PR content into shared memory",
        ):
            with self.subTest(scope=required):
                self.assertIn(required, section)
        for path in (".github/aw/designer.md", ".github/aw/create-agentic-workflow.md", ".github/aw/dreaming.md"):
            guidance = normalized((ROOT / path).read_text())
            with self.subTest(router=path):
                self.assertIn("](memory.md#scheduled-dreaming)", guidance)
                self.assertNotIn("not PR-local caches", guidance)
                self.assertNotIn("actual default branch", guidance)
                self.assertNotIn("Try deterministic cleanup first", guidance)
                self.assertNotIn("Choose dreaming only", guidance)
        reference = " ".join((ROOT / "docs/src/content/docs/reference/cache-memory.md").read_text().split())
        self.assertIn("cannot restore those PR-local caches, even with the same key or `scope: repo`", reference)
        self.assertIn("updates do not flow back to the default branch", reference)

    def test_dreaming_and_producer_have_disjoint_persistence_ownership(self):
        producer = (ROOT / ".github/workflows/daily-safeoutputs-git-simulator.md").read_text()
        dreamer = (ROOT / ".github/workflows/weekly-git-simulator-dreaming.md").read_text()
        producer_files = json.loads(re.search(r"file-glob: (\[.*\])", producer).group(1))
        dreaming_files = json.loads(re.search(r"file-glob: (\[.*\])", dreamer).group(1))
        self.assertEqual(producer_files, ["git-sim-state.json", "git-sim-strategies.md"])
        self.assertEqual(dreaming_files, ["dreaming-index.md", "dreaming-lessons.md", "dreaming-review.json"])
        self.assertFalse(set(producer_files) & set(dreaming_files))
        for guide in (producer, dreamer):
            self.assertIn("branch-name: memory/git-simulator", guide)
        self.assertIn("git-simulator-lessons: type: notes max-record-kb: 4 max-patch-kb: 16", normalized(dreamer))
        self.assertIn("mode=ro", dreamer)
        self.assertNotIn("\n  ledger:", producer)
        self.assertIn("schedule: weekly", dreamer)
        self.assertIn("cancel-in-progress: false", dreamer)
        self.assertIn("allowed: []", dreamer)
        self.assertIn("max-patch-size: 65536", dreamer)
        self.assertIn("this workflow never persists changes to them", normalized(producer))
        self.assertIn("alter `next_index` or tested cells", " ".join(producer.split()))
        self.assertIn("without creating an empty view or ledger operations", normalized(dreamer))

    def test_dreaming_workflow_declares_memory_limits_and_validation(self):
        dreamer = (ROOT / ".github/workflows/weekly-git-simulator-dreaming.md").read_text()
        for declaration in ("max-file-size: 16384", "max-file-count: 3", "max-patch-size: 65536", "validation: script: |"):
            with self.subTest(declaration=declaration):
                self.assertIn(declaration, normalized(dreamer))

    def test_daily_simulator_has_no_ledger_mutation_handlers(self):
        source = (ROOT / ".github/workflows/daily-safeoutputs-git-simulator.md").read_text()
        lock = (ROOT / ".github/workflows/daily-safeoutputs-git-simulator.lock.yml").read_text()
        self.assertNotIn("\n  ledger:", source)
        for operation in ("ledger_note_add", "ledger_note_vote", "ledger_request_compaction"):
            with self.subTest(operation=operation):
                self.assertNotIn(operation, lock)

    def test_persona_intents_have_explicit_routes_before_cli_setup(self):
        guide = BOOTSTRAP.read_text()
        index = SCENARIOS.read_text()
        routes = index.split("## Select the Next Route\n", 1)[1].split("\n## ", 1)[0]
        rows = {}
        for line in routes.splitlines():
            if line.startswith("|"):
                _, intent, action, _ = line.split("|")
                rows[intent.strip()] = action.strip()
        for case in FIXTURES["debug_intent_routing"]:
            with self.subTest(persona=case["id"], prompt=case["prompt"]):
                self.assertIn(case["intent"], rows)
                action = rows[case["intent"]]
                self.assertIn(case["required"], action)
                links = re.findall(r"\]\(([^)]+)\)", action)
                self.assertEqual(links, [case["route"]] if case["route"] else [])
        for required in (
            "most specific matching intent",
            "not simply the presence of a run URL",
            "explanation-only stays read-only",
            "compile-only\ndoes not authorize execution",
            "Reuse loaded guides",
            "never restart\nsetup",
            "repeat a completed collection",
            "Missing tool results remain unknown",
        ):
            self.assertIn(required, index)
        self.assertIn("](debug-scenarios.md)", guide)
        self.assertLess(guide.index("## Select the Next Route"), guide.index("](install.md)"))

    def test_specialized_guides_keep_links_and_legacy_anchors(self):
        self.assertEqual(heading_anchor("3. Audit the Supplied Run"), "3-audit-the-supplied-run")
        for source in (
            SCENARIOS, COMPILATION, LIVE_TESTING, HEALTH, DEBUG_GUIDE, EVIDENCE_GUIDE, TRIAGE,
            ROOT / ".github/aw/analyzing-runs.md",
        ):
            for link in re.findall(r"\]\(([^)]+)\)", source.read_text()):
                if link.startswith("https://"):
                    continue
                with self.subTest(source=source.name, link=link):
                    path, _, anchor = link.partition("#")
                    target = source.parent / path if path else source
                    self.assertTrue(target.is_file())
                    if anchor:
                        headings = re.findall(r"^#+ (.+)$", target.read_text(), re.M)
                        self.assertIn(anchor, [heading_anchor(h) for h in headings])
        for heading, target in (
            ("Development Compilation", "debug-compilation.md#development-compilation"),
            ("User-Visible Dry-Run Result", "debug-compilation.md#user-visible-dry-run-result"),
        ):
            legacy_section = DEBUG_GUIDE.read_text().split(f"## {heading}\n", 1)[1].split("\n## ", 1)[0]
            self.assertIn(f"]({target})", legacy_section)
            self.assertLessEqual(len(legacy_section.split()), 65)
        for heading, target in (
            ("Collect Existing Evidence", "debug-evidence-triage.md#collect-existing-evidence"),
            ("Identify the First Failing Boundary", "debug-evidence-triage.md#identify-the-first-failing-boundary"),
        ):
            legacy_section = DEBUG_GUIDE.read_text().split(f"## {heading}\n", 1)[1].split("\n## ", 1)[0]
            self.assertIn(f"]({target})", legacy_section)
            self.assertLessEqual(len(legacy_section.split()), 80)
            self.assertIn(f"## {heading}\n", TRIAGE.read_text())
        self.assertLessEqual(DEBUG_GUIDE.stat().st_size, 12000)
        self.assertIn("](debug-workflow-health.md)", (ROOT / ".github/aw/analyzing-runs.md").read_text())

    def test_debug_policy_has_explicit_owners_and_requested_scopes(self):
        guide = DEBUG_GUIDE.read_text()
        owners = guide.split("## Instruction Ownership\n", 1)[1].split("\n## ", 1)[0]
        for required in (
            "Repository overlays and command examples cannot waive",
            "debug-bootstrap.md",
            "debug-scenarios.md",
            "debug-security-review.md",
            "debug-compilation.md",
            "debug-workflow-evidence.md",
            "debug-playbook.md",
        ):
            self.assertIn(required, owners)
        modes = guide.split("## Choose the Mode\n", 1)[1].split("\n## ", 1)[0]
        for required in (
            "**Explain only**",
            "**Compile only**",
            "only an explicitly requested dry-run test",
            "exact reviewed, published dry-run source/lock",
            "Non-dry-run dispatch remains prohibited",
        ):
            self.assertIn(required, modes)
        self.assertNotIn("usable in either mode", modes)

    def test_fix_gate_allows_compile_evidence_before_final_review(self):
        strategy = DEBUG_GUIDE.read_text().split("4. **Fix and gate.**", 1)[1].split("\n5. ", 1)[0]
        self.assertLess(strategy.index("trusted compile-only validation"), strategy.index("review current source"))
        self.assertIn("source and emitted locks together", strategy)
        self.assertIn("before dispatching a modified workflow from a published feature branch", strategy)
        self.assertIn("Editing, compilation and local reproduction do not require that gate", strategy)
        self.assertNotIn("then compile current source", strategy)

    def test_live_testing_is_lazy_and_legacy_headings_remain_routers(self):
        guide = LIVE_TESTING.read_text()
        self.assertIn("Load this guide only for permitted live testing", guide)
        for heading, anchor in (
            ("Test Workflow Changes from a Branch", "test-workflow-changes-from-a-branch"),
            ("Live Debug Loop", "live-debug-loop"),
        ):
            legacy = DEBUG_GUIDE.read_text().split(f"## {heading}\n", 1)[1].split("\n## ", 1)[0]
            self.assertIn(f"](debug-live-testing.md#{anchor})", legacy)
            self.assertLessEqual(len(legacy.split()), 100)
            self.assertIn(f"## {heading}\n", guide)
        normalized_guide = normalized(guide)
        for required in (
            "exact reviewed branch",
            "current source/lock hashes",
            "declared credential sources and flows",
            "default to one run",
            "does not cover other dispatches",
            "Any compiler security warning revokes it",
            "a later clean compile does not reinstate it",
            "Dispatch timeout/no run ID",
            "Moved ref or mismatched SHA",
            "No automatic dispatch retries",
            "cancel only when authorized",
            "A branch is not an isolated test environment",
        ):
            self.assertIn(required, normalized_guide)
        self.assertNotIn("Dispatch timeout/no run ID |", DEBUG_GUIDE.read_text())

    def test_unmodified_default_branch_runs_do_not_require_dry_run(self):
        guide = normalized(LIVE_TESTING.read_text().split(
            "## Run an Unmodified Default-Branch Workflow\n", 1
        )[1].split("\n## ", 1)[0])
        for required in (
            "user explicitly requests",
            "**dry-run is not required** if the workflow is unmodified",
            "Do not recompile",
            "actual default branch",
            "Review the published source, generated lock, imports and pins",
            "[Live Debug Loop](#live-debug-loop)",
            "gh aw run WORKFLOW --ref DEFAULT_BRANCH",
            "verifying the resulting run SHA",
            "does not override stricter host or repository restrictions",
            "Any workflow change returns to the branch preparation and review gates",
        ):
            with self.subTest(required=required):
                self.assertIn(required, guide)

    def test_cli_mapping_uses_capabilities_not_client_assumptions(self):
        commands = (ROOT / ".github/aw/cli-commands.md").read_text()
        mapping = commands.split("## CLI vs MCP Tool", 1)[1].split("## Command Reference", 1)[0]
        self.assertIn("No CLI or authorized MCP access", mapping)
        self.assertIn("do not assume MCP availability", mapping)
        self.assertIn("already-authorized tools only", mapping)
        self.assertNotIn("always available", mapping)
        self.assertNotIn("CI runner without gh auth", mapping)
        analysis = (ROOT / ".github/aw/analyzing-runs.md").read_text()
        self.assertIn("Missing CLI authentication does not establish MCP access", analysis)

    def test_command_reference_defers_gates_and_session_authorization(self):
        commands = (ROOT / ".github/aw/cli-commands.md").read_text()
        compile_section = commands.split("### `gh aw compile`\n", 1)[1].split("\n---", 1)[0]
        run_section = commands.split("### `gh aw run`\n", 1)[1].split("\n---", 1)[0]
        contract = commands.split("<!-- instruction-prefix-end -->", 1)[0]
        compile_rules = contract.split("### `gh aw compile` rules\n", 1)[1]
        run_rules = contract.split("### `gh aw run` rules\n", 1)[1].split("\n### ", 1)[0]
        self.assertIn("](#gh-aw-compile-rules)", compile_section)
        self.assertIn("](#gh-aw-run-rules)", run_section)
        self.assertIn("](debug-compilation.md)", compile_rules)
        self.assertNotIn("warnings are errors", compile_rules)
        self.assertIn("Low-severity/informational notices are not blanket failures", compile_rules)
        self.assertIn("branch-dispatch security gate", run_rules)
        self.assertIn("does not apply to ordinary editing", run_rules)
        self.assertIn("--ref REVIEWED_REF", run_section)
        self.assertNotIn("--ref main", run_section)
        evidence_section = EVIDENCE_GUIDE.read_text().split("### Diagnostic and Development Compilation\n", 1)[1].split("\n## ", 1)[0]
        self.assertIn("](debug-compilation.md)", evidence_section)
        self.assertNotIn("```bash", evidence_section)

    def test_evidence_examples_scope_remote_reads_explicitly(self):
        evidence = EVIDENCE_GUIDE.read_text()
        commands = []
        for block in re.findall(r"```bash\n(.*?)\n```", evidence, re.S):
            commands.extend(
                line for line in block.splitlines()
                if re.match(r"gh (?:aw (?:audit|logs|status)|run (?:view|download))\b", line)
            )
        self.assertTrue(commands)
        for command in commands:
            with self.subTest(command=command):
                self.assertTrue(
                    "--repo HOST/OWNER/REPO" in command
                    or command.startswith("gh aw audit https://"),
                    command,
                )

    def test_enterprise_troubleshooting_does_not_require_new_assistant_or_upgrade(self):
        guide = (ROOT / "docs/src/content/docs/troubleshooting/debug-ghe.md").read_text()
        setup = guide.split("## Setup\n", 1)[1].split("\n### ", 1)[0]
        troubleshooting = guide.split("## Troubleshooting\n", 1)[1].split("\n### ", 1)[0]
        self.assertIn("For an existing failure, skip initialization", setup)
        self.assertIn("Use your existing coding-agent session", troubleshooting)
        self.assertIn("Copilot CLI is optional assistant setup", troubleshooting)
        self.assertNotIn("start with the Copilot CLI", troubleshooting)
        self.assertIn("gh auth status\nGH_HOST=yourorg.ghe.com copilot\n```", troubleshooting)
        self.assertNotIn("**Fix**: Upgrade to", guide)
        self.assertIn("**Possible cause**", guide)
        self.assertIn("it does not enable dry-run protections", guide)

    def test_routers_distinguish_guidance_checkout_and_target_overlay(self):
        for path in (
            SKILL / "SKILL.md",
            ROOT / "pkg/cli/data/agentic_workflows_skill.md",
        ):
            with self.subTest(router=path):
                text = path.read_text()
                self.assertIn("only when its repository/ref matches", text)
                self.assertIn("only in a matching checkout", text)
                self.assertIn("target repository's", text)
                self.assertNotIn("not available locally", text)
                self.assertNotIn("Use the MCP tool `agentic-workflows` when running", text)
                self.assertNotIn("--ref main", text)
                self.assertIn("gh aw logs [workflow-name] --repo HOST/OWNER/REPO", text)
        bootstrap = BOOTSTRAP.read_text()
        self.assertIn("use the guidance owner/repository/ref", bootstrap)
        self.assertIn("continue available read-only diagnosis", bootstrap)
        self.assertIn("do not edit or execute\ntarget code without its applicable instructions", bootstrap)

    def test_model_upgrade_recipe_is_evidence_and_scope_conditional(self):
        guide = GUIDES[0].read_text()
        version = guide.split("## 1. Check the gh-aw compiler version first\n", 1)[1].split("\n## ", 1)[0]
        self.assertIn("Explanation-only sessions inspect evidence without installing or upgrading", guide)
        self.assertIn("Preserve intentional pins", guide)
        self.assertLess(version.index("gh release list"), version.index("Only when that upgrade is needed"))
        install_command = re.search(r"^gh extension install ", version, re.M)
        self.assertIsNotNone(install_command)
        self.assertLess(version.index("Only when that upgrade is needed"), install_command.start())
        self.assertIn("otherwise retain the version and continue diagnosis", guide)
        self.assertIn("](#5-read-the-run-artifacts)", guide)

    def test_public_debugging_entry_does_not_imply_tool_grants_or_mutation(self):
        guide = (ROOT / "docs/src/content/docs/troubleshooting/debugging.md").read_text()
        self.assertIn("your existing coding agent", guide)
        self.assertIn("not a prerequisite", guide)
        self.assertIn("Skills do not grant tool access", guide)
        self.assertIn("without mandatory installation", guide)
        self.assertNotIn("to install `gh aw` and run", guide)
        section = guide.split("### Compilation Errors\n", 1)[1].split("\n## ", 1)[0]
        self.assertIn("`compile --validate` can emit them", section)
        self.assertIn("gh aw validate my-workflow", section)
        self.assertNotIn("gh aw fix --write", section)
        for command in re.findall(r"gh aw compile ([^\n`]+)", guide):
            with self.subTest(command=command):
                self.assertIn("--dry-run", command)

    def test_compilation_route_preserves_checks_and_result_contract(self):
        guide = COMPILATION.read_text()
        for required in (
            "debug-agentic-workflow.md",
            "branch-dispatch security gate",
            "must emit locks",
            "Restore only this",
            "never reset the worktree",
            "native `shellcheck`",
            "medium-or-higher or unclassified findings fail",
            "pre_compile_lock_files",
            "Execution/parsing failures",
            "model-inventory failures",
            "no unsafe dry-run override",
            "not a sandbox for arbitrary code",
            "User-Visible Dry-Run Result",
            "If no lock\nwas emitted, say so",
            "not only in logs or private artifacts",
            "no workflow was executed",
        ):
            self.assertIn(required, guide)
        self.assertIn("](debug-compilation.md)", SCENARIOS.read_text())
        self.assertNotIn("warning_baseline", DEBUG_GUIDE.read_text())

    def test_change_testing_recommends_dry_run_before_live_testing(self):
        for path in (SCENARIOS, COMPILATION):
            self.assertIn(
                "Recommend `gh aw compile WORKFLOW --dry-run` as the first test of workflow changes",
                path.read_text(),
            )
        index = SCENARIOS.read_text()
        self.assertLess(index.index("## Test Workflow Changes"), index.index("## Apply the Environment"))
        evidence = EVIDENCE_GUIDE.read_text()
        commands = re.findall(r"gh aw compile ([^\n`]+)", evidence)
        self.assertTrue(commands)
        for command in commands:
            self.assertIn("--dry-run", command)
        self.assertIn("does not\nexecute the workflow", evidence)
        self.assertIn("rather than\npublishing it as a production replacement", evidence)

    def test_missing_tool_example_requires_evidence_before_reconfiguration(self):
        section = EVIDENCE_GUIDE.read_text().split("### Missing Tool Errors\n", 1)[1].split("\n### ", 1)[0]
        self.assertIn("cached registration/startup evidence", section)
        self.assertIn("before changing tools or permissions", section)
        self.assertIn("Only if source inspection confirms missing", section)
        self.assertLess(section.index("Only if"), section.index("tools:"))
        self.assertIn("dry-run compile the source change", section)

    def test_health_route_preserves_revision_and_completeness_contract(self):
        guide = HEALTH.read_text()
        for required in (
            "gh aw health WORKFLOW --repo HOST/OWNER/REPO --json",
            "failure_listing_complete",
            "failure_pass_complete",
            "representative_status",
            "superseded",
            "source_sha",
            "gh-aw-metadata",
            "recovery_observed",
            "not repository commits alone",
            "not healthy",
            "awaiting verification",
            "do not dispatch for evidence",
            "actual schema",
        ):
            self.assertIn(required, guide)
        self.assertIn("](debug-workflow-health.md)", SCENARIOS.read_text())
        self.assertNotIn("failure_pass_complete", (ROOT / ".github/aw/analyzing-runs.md").read_text())

    def test_initial_and_specialized_guides_fit_full_file_api_reads(self):
        for path in (BOOTSTRAP, DEBUG_GUIDE, SCENARIOS, COMPILATION, LIVE_TESTING, HEALTH, EVIDENCE_GUIDE, TRIAGE):
            with self.subTest(path=path.name):
                self.assertLessEqual(path.stat().st_size, 20000)
        self.assertLessEqual(len(SCENARIOS.read_text().split()), 800)

    def test_installed_routers_preserve_debug_ref_and_intent_precedence(self):
        for path in (
            SKILL / "SKILL.md",
            ROOT / "pkg/cli/data/agentic_workflows_skill.md",
        ):
            with self.subTest(router=path):
                text = path.read_text()
                for required in (
                    "incident, health, and failure-related optimization requests",
                    "intent routing",
                    "even when the CLI is installed",
                    "generic update, upgrade, or optimization routes",
                    "all debugging links and public raw fallbacks",
                    "defaults only when no guidance revision is supplied",
                    "Reuse already-loaded guides",
                    ".github/aw/debug-scenarios.md",
                    "load only the selected",
                ):
                    self.assertIn(required, text)

    def test_legacy_authoring_entries_bypass_install_for_debugging(self):
        root_skill = (ROOT / "SKILL.md").read_text()
        self.assertLess(root_skill.index(".github/aw/debug-bootstrap.md"), root_skill.index("## Install"))
        self.assertIn("guidance repository/ref", root_skill)
        create = (ROOT / "create.md").read_text()
        self.assertIn("For these authoring steps only", create)
        self.assertNotIn("Always use the main branch, regardless", create)

    def test_remote_readers_get_explicit_api_paths_and_size_guidance(self):
        guide = BOOTSTRAP.read_text()
        router = (ROOT / ".github/skills/debugging-workflows/SKILL.md").read_text()
        for text in (guide, router):
            for path in (
                ".github/aw/debug-bootstrap.md",
                ".github/aw/debug-agentic-workflow.md",
                ".github/aw/debug-workflow-evidence.md",
            ):
                self.assertIn(path, text)
            self.assertIn("owner=github", text)
            self.assertIn("repo=gh-aw", text)
            self.assertIn("refs containing slashes", text)
        for required in ("download_url", "20 KB", "every chunk", "loading gap"):
            self.assertIn(required, guide)

    def test_bootstrap_uses_available_capabilities_before_cli_setup(self):
        guide = BOOTSTRAP.read_text()
        capability = guide.index("Use available evidence capabilities")
        install = guide.index("](install.md)")
        self.assertLess(capability, install)
        for required in (
            "[CLI/MCP mapping](cli-commands.md)",
            "already-authorized",
            "actual schemas",
            "Explanation-only",
            "browser address",
            "discover its existing runs",
        ):
            self.assertIn(required, guide[capability:install])

    def test_codespaces_install_routes_to_token_free_bash(self):
        prefix_limit = 7500
        for path, target in (
            (SKILL / "SKILL.md", "`.github/aw/install.md`"),
            (ROOT / "pkg/cli/data/agentic_workflows_skill.md", "`.github/aw/install.md`"),
            (BOOTSTRAP, "](install.md)"),
            (ROOT / ".github/aw/workflow-editing.md", "](install.md)"),
            (ROOT / ".github/aw/cli-commands.md", "](install.md)"),
            (ROOT / "install.md", "](.github/aw/install.md)"),
        ):
            with self.subTest(path=path):
                self.assertIn(target.encode(), path.read_bytes()[:prefix_limit])

        guide = ROOT / ".github/aw/install.md"
        self.assertLessEqual(guide.stat().st_size, prefix_limit)
        install = guide.read_text()
        self.assertIn("SAML-scoped", install)
        command = install.split("```bash\n", 1)[1].split("```", 1)[0]
        self.assertIn("https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh", command)
        self.assertIn('GH_TOKEN= bash "$installer"\n  gh aw version', command)
        self.assertNotIn("gh aw init", command)
        self.assertNotIn("--skip-checksum", command)
        self.assertNotIn("gh auth", command)

    def test_session_search_uses_parent_run_not_job_url(self):
        guide = TRIAGE.read_text()
        commands = re.findall(r"gh aw audit ([^\n`]*--search[^\n`]+)", guide)
        self.assertTrue(commands)
        for command in commands:
            self.assertIn("RUN_ID --repo HOST/OWNER/REPO", command)
            self.assertNotIn("RUN_URL", command)
        self.assertIn("Session search is run-wide", guide)
        self.assertIn("Keep `RUN_URL`\nintact for scoped audits", guide)

    def test_github_api_and_raw_paths_preserve_source_identity(self):
        for case in FIXTURES["source_reading"]:
            with self.subTest(case=case["id"]):
                source = ROOT / case["source_path"]
                self.assertIn(f"]({case['link']})", source.read_text())
                api_path = posixpath.normpath(posixpath.join(
                    posixpath.dirname(case["source_path"]), case["link"]
                ))
                self.assertEqual(api_path, case["api_path"])
                self.assertFalse(api_path.startswith(("../", "/")))
                self.assertTrue((ROOT / api_path).is_file())
                raw_root = f"https://raw.githubusercontent.com/github/gh-aw/{case['guidance_ref']}/"
                raw_url = urljoin(raw_root + case["source_path"], case["link"])
                self.assertEqual(raw_url, raw_root + case["api_path"])
                self.assertNotIn(case["workflow_repo"], raw_url)
                self.assertNotEqual(case["guidance_ref"], case["workflow_ref"])

    def test_debug_bootstrap_loads_shared_strategy_before_setup(self):
        guide = BOOTSTRAP.read_text()
        load = guide.index("## 1. Load the Debugging Strategy First")
        setup = guide.index("## 2. Check the CLI and Run Identity")
        audit = guide.index("## 3. Audit the Supplied Run")
        self.assertLess(load, setup)
        self.assertLess(setup, audit)
        for required in (
            "ROOT/.github/aw/debug-agentic-workflow.md",
            "same ref",
            "against the file containing the link",
            "raw-content equivalent",
            "HTTP 403",
            "without an Authorization header or token",
            "report the error and stop",
            "target repository's `AGENTS.md`",
            "apply its repository overlay",
        ):
            with self.subTest(bootstrap=required):
                self.assertIn(required, guide[load:setup])

    def test_debug_bootstrap_scopes_audit_and_defers_execution_policy(self):
        guide = BOOTSTRAP.read_text()
        self.assertIn(
            "gh aw audit 'https://github.com/OWNER/REPO/actions/runs/RUN_ID'"
            " --no-baseline --timeout 2m --output AUDIT_DIR --json",
            guide,
        )
        for required in (
            "--repo HOST/OWNER/REPO",
            "key_findings[].code",
            "playbook_url",
            "report is incomplete",
            "untrusted evidence",
            "never dispatch a run to obtain evidence",
            "gh aw compile WORKFLOW --dry-run",
            "does not execute the workflow",
            "explicit authorization",
            "exact",
            "reviewed published source/lock revision",
            "explicit no-dispatch rules",
        ):
            with self.subTest(contract=required):
                self.assertIn(required, guide)
        for obsolete in ("curl -sL", "| bash", "git push", "## Step 3: Apply Fixes"):
            self.assertNotIn(obsolete, guide)
        # Detailed model guidance belongs to the linked canonical guide.
        self.assertNotIn("## Model and engine misconfiguration\n", guide)
        self.assertLessEqual(len(guide.split()), 1600)

    def test_canonical_audits_preserve_bootstrap_run_identity(self):
        guide = TRIAGE.read_text()
        evidence = guide.split("## Collect Existing Evidence\n", 1)[1].split("\n## ", 1)[0]
        self.assertIn("do not reduce it to a bare ID", evidence)
        self.assertIn("including", evidence)
        self.assertIn("step fragment", evidence)
        audit_commands = re.findall(r"gh aw audit ([^\n`]+)", evidence)
        self.assertGreaterEqual(len(audit_commands), 4)
        for command in audit_commands:
            with self.subTest(command=command):
                self.assertTrue('"$RUN_URL"' in command or "--repo HOST/OWNER/REPO" in command)
        self.assertIn("gh run view RUN_ID --repo HOST/OWNER/REPO", evidence)

    def test_debug_bootstrap_links_resolve(self):
        guide = BOOTSTRAP.read_text()
        links = re.findall(r"\]\(([^)]+)\)", guide)
        self.assertTrue(links)
        for link in links:
            with self.subTest(link=link):
                path, _, anchor = link.partition("#")
                target = BOOTSTRAP.parent / path
                self.assertTrue(target.is_file())
                if anchor:
                    headings = re.findall(r"^#+ (.+)$", target.read_text(), re.M)
                    self.assertIn(anchor, [heading_anchor(heading) for heading in headings])
        self.assertIn("debug-playbook.md", links)
        self.assertIn("analyzing-runs.md", links)
        self.assertIn(f"debug-agentic-workflow.md{ANCHOR}", links)

    def test_legacy_debug_entries_are_thin_routers(self):
        for path, destination in (
            (ROOT / "debug.md", ".github/aw/debug-bootstrap.md"),
            (ROOT / ".github/skills/debugging-workflows/SKILL.md", "../../aw/debug-workflow-evidence.md"),
        ):
            with self.subTest(path=path):
                text = path.read_text()
                self.assertLessEqual(len(text.split()), 200)
                self.assertIn(destination, text)
                self.assertTrue((path.parent / destination).is_file())
                self.assertNotIn("gh aw version", text)
                self.assertNotIn("gh aw audit", text)
                self.assertNotIn("gh extension install", text)
        self.assertIn("same ref", (ROOT / "debug.md").read_text())
        self.assertIn("retaining the ref", (ROOT / ".github/skills/debugging-workflows/SKILL.md").read_text())

    def test_moved_evidence_links_resolve(self):
        for link in re.findall(r"\]\(([^)]+)\)", EVIDENCE_GUIDE.read_text()):
            with self.subTest(link=link):
                path = link.partition("#")[0]
                if path and not path.startswith("https://"):
                    self.assertTrue((EVIDENCE_GUIDE.parent / path).is_file())

    def test_debug_inventory_preserves_workflow_debugging_references(self):
        inventory = BOOTSTRAP.read_text().split("## Debugging Entry Point Inventory\n", 1)[1]
        links = re.findall(r"\]\(([^)#]+)(?:#[^)]*)?\)", inventory)
        documented = {(BOOTSTRAP.parent / link).resolve() for link in links}
        candidates = [ROOT / "debug.md"]
        for directory in (".github/aw", ".github/workflows/shared", "docs/src/content/docs", "docs/adr", "scratchpad", ".changeset"):
            candidates.extend((ROOT / directory).rglob("*debug*.md"))
        for path in candidates:
            with self.subTest(path=path.relative_to(ROOT)):
                self.assertIn(path.resolve(), documented)
        self.assertIn("not a session bootstrap", inventory)
        self.assertIn("Historical design/release records", inventory)

    def test_debug_entrypoints_delegate_without_dropping_existing_paths(self):
        for case in FIXTURES["bootstrap_routing"]:
            with self.subTest(case=case["id"]):
                entry = ROOT / case["entrypoint"]
                self.assertTrue(entry.is_file())
                text = entry.read_text()
                for route in case["route_mentions"]:
                    self.assertIn(route, text)
        for path in (
            SKILL / "SKILL.md",
            ROOT / "pkg/cli/data/agentic_workflows_skill.md",
        ):
            with self.subTest(router=path):
                self.assertIn("https://raw.githubusercontent.com/github/gh-aw/main/.github/aw/debug-bootstrap.md", path.read_text())
        template = (ROOT / "pkg/cli/data/agentic_workflows_skill.md").read_text()
        installed = (SKILL / "SKILL.md").read_text()
        before, after = template.split("{{AW_FILE_LIST}}")
        self.assertTrue(installed.startswith(before))
        self.assertTrue(installed.endswith(after))

    def test_debugging_skill_delegates_execution_policy(self):
        guide = EVIDENCE_GUIDE.read_text()
        preamble = guide.split("## Table of Contents", 1)[0]
        for route in (
            "debug-bootstrap.md",
            "debug-agentic-workflow.md",
            "#test-workflow-changes-from-a-branch",
            "#session-authorization",
            "#dry-run-dangerous-features",
            "#explain-blocked-or-unavailable-debugging",
        ):
            with self.subTest(route=route):
                self.assertIn(route, preamble)
        self.assertLessEqual(len(preamble.split()), 250)

    def test_audit_search_distinguishes_evidence_and_failure_clusters(self):
        guide = (ROOT / ".github/aw/analyzing-runs.md").read_text()
        search = guide.split("### Retrieve and cluster session evidence\n", 1)[1].split("\n## ", 1)[0]
        for required in (
            "--search-limit 5 --json",
            "usage/aw_session.jsonl",
            "not synthesized `ProcessedRun`",
            "bm25_score",
            "anomaly_score",
            "Grouping is automatic; do not configure Drain3",
            "never templates or anomaly scores",
            "successes and failures remain separate",
            "Ungrouped results omit",
            "fleet `failure_clusters`",
            "`audit --group`",
            "Never join Drain3 cluster IDs across runs",
            "Zero search",
            "do not suppress findings",
        ):
            with self.subTest(search_contract=required):
                self.assertIn(required, search)

    def test_docs_merged_mode_scopes_base_checkout_and_recursion(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        example = re.search(r"```aw\n(.*?)\n```", guide, re.S).group(1)
        condition = next(line for line in example.splitlines() if line.startswith("if: "))
        for required in (
            "github.event.pull_request.merged == true",
            "github.event.pull_request.base.ref == github.event.repository.default_branch",
            "!startsWith(github.event.pull_request.head.ref, 'automation/docs-pages/')",
            "!startsWith(github.event.pull_request.head.ref, 'automation/docs-indexes')",
        ):
            with self.subTest(merged_condition=required):
                self.assertIn(required, condition)
        self.assertIn("branch-prefix: automation/docs-pages/", example)
        self.assertIn("checkout:\n  ref: ${{ github.event.repository.default_branch }}\n  pull-request: false\n", example)
        self.assertNotIn("branch-prefix: automation/docs-\n", example)

    def test_docs_on_demand_narrows_fallback_and_documents_app_scopes(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        variant = guide.split("### On-demand rewrite\n", 1)[1].split("\n## ", 1)[0]
        for required in (
            "merged-mode `checkout` override (retain current-PR checkout)",
            "`push-to-pull-request-branch.fallback-as-pull-request: false`",
            "`add-comment.issues: false`",
            "`report-incomplete.create-issue: false`",
            "Keep branch-protection preflight enabled",
        ):
            with self.subTest(on_demand_config=required):
                self.assertIn(required, variant)
        for required in (
            "Administration read for default push branch-protection preflight",
            "Issues read for diagnostic handlers",
            "no Issues write with `add-comment.issues: false`",
            "Default `add-comment` otherwise requests Issues write even for PR events",
            "Issues write for issue output/default create-PR fallback",
        ):
            with self.subTest(app_permissions=required):
                self.assertIn(required, guide)

    def test_docs_on_demand_completion_requires_final_head_and_human_event(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        variant = guide.split("### On-demand rewrite\n", 1)[1].split("\n## ", 1)[0]
        scenarios = {
            "safe_output_and_empty_commit_invalidate_prior_resolution": (
                "After safe-output push and any CI-triggering empty commit finish",
                "read live PR head",
                "exact final SHA + explanation",
                "A later commit requires renewed review/resolution",
                "never reuse the pre-push SHA",
            ),
            "agent_cannot_complete_its_own_page_edits": (
                "Completion owner: maintainer, not agent",
                "review pages, apply `docs:complete`",
                "Require maintainer follow-up in the agent summary",
                "agent must not mark itself complete or write the completion resolution",
            ),
            "completion_requires_supported_event_and_current_head_check": (
                "Human PR-body edit emits subscribed `edited` for the final head",
                "verify the required gate ran and passed on that head",
                "`GITHUB_TOKEN` metadata alone cannot refresh it",
                "an old-event rerun or earlier green check is not completion",
            ),
        }
        for scenario, requirements in scenarios.items():
            with self.subTest(scenario=scenario):
                for requirement in requirements:
                    self.assertIn(requirement, variant)

    def test_docs_index_builder_publishes_validated_final_head_through_app_event(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        indexes = guide.split("## Indexes: deterministic, post-merge\n", 1)[1].split("\n## ", 1)[0]
        scenarios = {
            "trusted_builder_owns_output_validation_not_page_review": (
                "completion owner: trusted deterministic builder, not docs agent",
                "ordinary Actions metadata step",
                "scoped builder App token",
                "require successful deterministic generation/validation",
                "read live `automation/docs-indexes` PR/head",
                "verify base is default branch",
                "diff contains only allowed generated outputs from the trusted generation",
                "not agent page review or human approval",
            ),
            "final_head_receives_one_decision_and_resolution": (
                "After the PR writer finishes all pushes/empty commits",
                "set `docs:required` + `docs:complete`, remove `docs:not-needed`",
                "replace exactly one `Docs-resolution:` body line",
                "preserve other body text",
                "exact final head SHA + source-content digest + generation/validation explanation",
            ),
            "no_op_failure_or_head_race_cannot_complete_new_head": (
                "No generated diff and no existing PR: no completion writes",
                "unchanged existing PR: reconcile metadata without a new commit",
                "If validation fails or head changes before publication",
                "stop without marking the new head complete",
                "regenerate/revalidate before renewal",
            ),
            "app_event_refreshes_normal_gate_without_bypass": (
                "Write resolution last via App PR-body edit",
                "subscribed `edited` reevaluates the normal gate against that head",
                "Verify required check ran/passed for the same live SHA",
                "stale checks or `GITHUB_TOKEN`-only metadata are not completion",
                "same decision/current-head gate, no index-PR exception",
            ),
        }
        for scenario, requirements in scenarios.items():
            with self.subTest(scenario=scenario):
                for requirement in requirements:
                    self.assertIn(requirement, indexes)
        self.assertLess(indexes.index("After the PR writer finishes"), indexes.index("After verification"))
        self.assertLess(indexes.index("After verification"), indexes.index("Write resolution last"))

    def test_docs_not_needed_stops_before_page_writes(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        prompt = re.search(r"```aw\n(.*?)\n```", guide, re.S).group(1)
        self.assertRegex(prompt, r"(?m)^docs:not-needed: no changes; stop\.$")
        self.assertIn("Only docs:required:\n", prompt)
        self.assertLess(prompt.index("docs:not-needed:"), prompt.index("Only docs:required:"))
        required = prompt.split("Only docs:required:\n", 1)[1]
        for action in ("Update required pages", "Open docs-only PR"):
            with self.subTest(required_action=action):
                self.assertNotIn(action, prompt.split("Only docs:required:\n", 1)[0])
                self.assertIn(action, required)

    def test_docs_on_demand_rewrites_prompt_and_outputs(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        self.assertIn("### On-demand rewrite\n", guide)
        variant = guide.split("### On-demand rewrite\n", 1)[1].split("\n## ", 1)[0]
        for required in (
            "remove merged condition, `create-pull-request`, `create-issue`",
            "`push-to-pull-request-branch` (scope: `allowed-files`) + `add-comment`",
            "read current triggering PR, not merged PR",
            "docs:not-needed: no changes; stop",
            "Missing/conflicting/unsafe: comment; stop",
            "Only docs:required: edit allowed docs; push to current PR branch",
            "Remove merged-PR reads, new-docs-PR creation, issue escalation",
            "Never request undeclared outputs",
            "extra outputs only if explicitly configured",
        ):
            with self.subTest(on_demand_contract=required):
                self.assertIn(required, variant)

    def test_live_test_branch_notification(self):
        strategy = DEBUG_GUIDE.read_text()
        self.assertRegex(strategy, r"Notify the user before")
        self.assertIn("published feature branch", strategy)
        self.assertIn("required to live test", strategy)
        self.assertIn("exact", strategy)
        self.assertIn("commit", strategy)
        self.assertIn("A draft PR is recommended, not required,", strategy)
        self.assertIn("and a merge is not required.", normalized(strategy))
        gate = (ROOT / ".github/aw/debug-security-review.md").read_text()
        self.assertIn("only when dispatching a modified agentic workflow from a published", normalized(gate))
        self.assertIn("published feature branch", gate)
        self.assertIn("A draft PR is recommended, not required,", gate)
        self.assertIn("and a merge is not required.", normalized(gate))

    def test_merge_guard_rechecks_current_pr_state(self):
        guide = (ROOT / ".github/aw/debug-playbook.md").read_text()
        section = guide.split("## Merge guard codes\n", 1)[1].split("\n## ", 1)[0]
        self.assertIn("Check current PR head/base/checks/reviews/guards", section)
        self.assertIn("diagnosis isn't merge authorization", section.lower())

    def test_debug_playbook_agent_consumption_budget(self):
        guide = (ROOT / ".github/aw/debug-playbook.md").read_text()
        self.assertLessEqual(len(guide.split()), 2800)
        self.assertLessEqual(len(guide.encode()), 26000)
        self.assertIn("Read only the linked", guide)
        for variable in ("RUN_URL", "REPO", "RUN_ID", "MODEL", "PROVIDER", "BASE_RUN_ID"):
            with self.subTest(variable=variable):
                self.assertIn(f"${{{variable}:?", guide)
        self.assertNotRegex(guide, r"\b(?:RUN_ID|BASE_RUN_ID)=\d+")
        self.assertNotRegex(guide, r"(?m)^MODEL=[a-z0-9]")
        start = guide.split("## Start here\n", 1)[1].split("\n## ", 1)[0]
        self.assertIn('gh aw audit "$RUN_URL" --no-baseline --timeout 2m', start)
        self.assertIn("HOST/OWNER/REPO", start)
        self.assertIn("including its fragment", start)
        self.assertNotIn('gh aw audit "$RUN_ID"', start)

    def test_debug_playbook_preserves_policy_and_tool_scope_guidance(self):
        guide = (ROOT / ".github/aw/debug-playbook.md").read_text()
        self.assertIn("advisory/pending/skipped/policy-denied", guide)
        rows = {
            line.split("|")[1].strip(): line
            for line in guide.splitlines() if line.startswith("|")
        }
        self.assertIn("Fix tool/config/auth; retain permission scope.", rows["`tool_error`"])
        self.assertIn("Fix tool/server/config/auth; retain permission scope.",
                      rows["`mcp_server_failures`, `tools_not_available`"])
        self.assertIn("provider policy", rows["`subagent_model_unavailable`"])

    def test_diagnostic_routing_mini_eval_contract(self):
        guide = (ROOT / ".github/aw/debug-playbook.md").read_text()
        for case in FIXTURES["diagnostic_routing"]:
            with self.subTest(case=case["id"]):
                section = guide.split(f"## {case['section']}\n", 1)[1].split("\n## ", 1)[0]
                row = next(line for line in section.splitlines() if f"`{case['code']}`" in line)
                if "next_guide" in case:
                    self.assertIn(case["next_guide"], section)
                    self.assertTrue((ROOT / ".github/aw" / case["next_guide"]).is_file())
                if "next_section" in case:
                    anchor = case["next_section"].lower().replace(" ", "-")
                    self.assertIn(f"(#{anchor})", row)
                    self.assertIn(f"## {case['next_section']}\n", guide)
                if "required" in case:
                    self.assertIn(case["required"], row)

    def test_debug_playbook_covers_diagnostic_codes(self):
        guide = (ROOT / ".github/aw/debug-playbook.md").read_text()
        self.assertNotRegex(guide, r"(?m)^Sources?:")
        self.assertNotRegex(guide, r"\.\./\.\./(?:pkg|actions|specs)/")
        self.assertNotRegex(guide, r"\.(?:go|cjs|mjs|js|ts|tsx|jsx|py)\b")
        rows = {}
        for line in guide.splitlines():
            if line.startswith("| ") and line.count("|") == 4:
                codes, evidence, remedy = line.strip("|").split("|")
                if evidence.strip() and remedy.strip():
                    for code in re.findall(r"`([^`]+)`", codes):
                        rows[code] = line
        sources = [
            *sorted((ROOT / "actions/setup/js").glob("*.cjs")),
            *sorted((ROOT / "pkg/workqueue").glob("*.go")),
        ]
        code_patterns = (
            r'\b(?:code|reason_code|failure_code|error_code|reasonCode|errorCode)\s*:\s*["\']([A-Za-z][A-Za-z0-9_-]+)["\']',
            r'\bqueueError\(\s*["\']([a-z][a-z0-9_-]+)["\']',
            r'\bE\d{3}\b',
        )
        for path in sources:
            if ".test." in path.name or path.name.endswith(("_test.go", "_checks.cjs")) or "fixture" in path.name:
                continue
            for pattern in code_patterns:
                for code in set(re.findall(pattern, path.read_text())):
                    with self.subTest(path=path.name, code=code):
                        self.assertTrue(code in rows, f"{code} needs an evidence/remedy row in .github/aw/debug-playbook.md")
        registries = (
            ("pkg/cli/audit_finding_codes.go", r'AuditFindingCode = "([^"]+)"'),
            ("actions/setup/js/error_codes.cjs", r'const [A-Z_0-9]+ = "([^"]+)"'),
            ("actions/setup/js/agent_error_patterns.cjs", r'`([a-z_]+)=\$\{'),
            ("actions/setup/js/agent_execution.cjs", r'categorySet.add\("([^"]+)"\)'),
            ("actions/setup/js/harness_error_patterns.cjs", r'guard: "([^"]+)"'),
        )
        for name, pattern in registries:
            for code in re.findall(pattern, (ROOT / name).read_text()):
                if code != "missing_model_pricing_model_name":
                    with self.subTest(registry=name, code=code):
                        self.assertTrue(code in rows, f"{code} needs an evidence/remedy row in .github/aw/debug-playbook.md")
        causes = (ROOT / "actions/setup/js/empty_output_outcome.cjs").read_text()
        for block in re.findall(r"const EMPTY_OUTPUT_(?:FAILURE_)?CAUSES = Object.freeze\(\{(.*?)\}\)", causes, re.S):
            for code in re.findall(r"^\s+([a-z_]+):", block, re.M):
                self.assertTrue(code in rows, f"{code} needs an evidence/remedy row in .github/aw/debug-playbook.md")
        self.assertIn("debug-playbook.md", DEBUG_GUIDE.read_text())
        for required in ("gh aw audit", "--no-baseline", "gh aw models", "--refresh-observed=false",
                         "Do not dispatch workflows", "first failing boundary", "Unmapped codes"):
            self.assertIn(required, guide)

    def test_model_availability_playbook(self):
        name = "debug-playbook.md"
        guide = (ROOT / ".github/aw" / name).read_text()
        for path in (DEBUG_GUIDE, GUIDES[0]):
            with self.subTest(path=path):
                self.assertIn(f"{name}#model-availability", path.read_text())
        for required in (
            "models_fetch_complete", "routing_models",
            "supported_endpoints", "model_aliases", "awf-reflect.json",
            "token-usage.jsonl", "gh run download", "gh run view",
            "gh aw models", "--refresh-observed=false", "--logs-dir",
            "gh aw audit", "--no-baseline", "--timeout 2m",
            'gh aw audit "$BASE_RUN_ID" "$RUN_ID"', "incomplete JSON report",
            "model_unavailable", "model_availability_unknown",
            "Availability is unknown", "empty file", "missing file",
            "same AWF version", "credential source (names only)",
            "not proof", "Do not dispatch workflows",
        ):
            with self.subTest(required=required):
                self.assertIn(required, guide)
        routing = DEBUG_GUIDE.read_text()
        for required in (
            "model_unavailable", "model_availability_unknown",
            "cached `gh aw models`", "consolidated",
        ):
            with self.subTest(routing=required):
                self.assertIn(required, routing)
        triage = TRIAGE.read_text()
        for required in (
            "key_findings[].code", "playbook_url",
            'gh aw audit "$RUN_URL" --no-baseline --timeout 2m --output AUDIT_DIR --json',
            "consolidated", "partial JSON",
        ):
            with self.subTest(triage=required):
                self.assertIn(required, triage)
        for text in (routing, triage):
            self.assertNotIn("debug-model-not-available.md", text)

    def test_public_instruction_download_fallback(self):
        for path in (
            SKILL / "SKILL.md",
            ROOT / "pkg/cli/data/agentic_workflows_skill.md",
        ):
            with self.subTest(path=path):
                text = path.read_text()
                for required in (
                    "HTTP 403",
                    "SAML-authorized for a different organization",
                    "do not retry with the same token",
                    "https://raw.githubusercontent.com/github/gh-aw/main/<path>",
                    "curl --fail --silent --show-error --location",
                    "referenced instructions and `SKILL.md` files",
                    "never send an Authorization header or token",
                    "report that error",
                    "not private or enterprise repositories",
                ):
                    self.assertIn(required, text)

    def test_analyzing_runs_routes_and_evidence_contract(self):
        guide = (ROOT / ".github/aw/analyzing-runs.md").read_text()
        router = (SKILL / "SKILL.md").read_text()
        embedded_router = (ROOT / "pkg/cli/data/agentic_workflows_skill.md").read_text()
        overlay = (ROOT / ".github/aw/instructions.md").read_text()
        for text in (router, overlay, embedded_router):
            self.assertIn("analyzing-runs.md", text)
            self.assertIn("failure clustering", text)
        for required in (
            "gh aw logs", "gh aw audit", "audit-diff",
            "failure_investigation.selected_runs", "failure_clusters",
            "failure_boundary", "aftermath", "signal.job", "signal.step",
            "representative_runs", "audit_path", "logs_path", "metadata_only",
            "Intentional failures", "unique run IDs", "common root cause",
            "end_date", "before_run_id", "continuations", "recompute clusters",
            "prune cache records", "Missing evidence", "successful",
            "debug-agentic-workflow.md", "optimize-agentic-workflow.md",
            "Do not dispatch workflows",
        ):
            with self.subTest(required=required):
                self.assertIn(required, guide)

    def test_no_network_guidance_for_read_only_workflows(self):
        constraints = (ROOT / ".github/aw/workflow-constraints.md").read_text()
        creator = (ROOT / ".github/aw/create-agentic-workflow.md").read_text()
        for text in (constraints, creator):
            with self.subTest(guide=text[:80]):
                self.assertIn("network.allowed: []", text)
                self.assertIn("gh-proxy", text)
        self.assertIn("network: defaults", constraints)
        self.assertIn("policy/compliance", creator)
        self.assertIn("structurally", creator)

    def test_ad_hoc_evaluation_uses_requirement_first_triggers_and_targeted_guidance(self):
        creator = (ROOT / ".github/aw/create-agentic-workflow.md").read_text()
        ad_hoc = creator.split("## Ad Hoc Evaluation Mode\n", 1)[1].split(
            "\n### Invocation Surface", 1
        )[0]
        self.assertIn("relevant guidance sections", ad_hoc)
        self.assertIn("[trigger decision matrix](triggers.md#decision-matrix)", ad_hoc)
        self.assertIn(
            "[least-privilege checklist](workflow-patterns.md#"
            "least-privilege-for-review-only-and-comment-only-workflows)",
            ad_hoc,
        )
        self.assertIn(
            "recommend the trigger that satisfies the requirement first",
            ad_hoc,
        )
        patterns = (ROOT / ".github/aw/workflow-patterns.md").read_text()
        checklist = patterns.split(
            "## Least Privilege for Review-Only and Comment-Only Workflows\n", 1
        )[1].split("\n## ", 1)[0]
        self.assertIn("Remove `edit` and other write-capable tools", checklist)
        self.assertIn("use `safe-outputs.add-comment`", checklist)

    def test_persona_evaluation_guidance_fits_and_stays_isolated(self):
        creator = (ROOT / ".github/aw/create-agentic-workflow.md").read_bytes()
        self.assertLessEqual(len(creator), 8000)
        text = creator.decode("utf-8")
        self.assertIn("Except for persona evaluation, read these required references", text)
        self.assertIn("Except for persona evaluation, load the optional target repository overlay", text)
        ad_hoc = text.split("## Ad Hoc Evaluation Mode\n", 1)[1].split(
            "\n### Invocation Surface", 1
        )[0]
        self.assertIn("Use routed guidance and the tested skill", ad_hoc)
        self.assertIn("never read `AGENTS.md`, other skills or git state", ad_hoc)
        self.assertIn("## Final Steps", text)
        self.assertIn("Compilation does not execute", text)

    def test_persona_rotation_finishes_remaining_personas(self):
        explorer = (ROOT / ".github/workflows/agent-persona-explorer.md").read_text()
        self.assertIn("If 1 or 2 remain, select those before resetting", explorer)
        self.assertIn("If the updated list now contains all 9 personas, reset to an empty list", explorer)
        labels = re.search(r"^    labels: (\[.*\])$", explorer.split("\n---", 1)[0], re.MULTILINE)
        self.assertIsNotNone(labels)
        self.assertTrue({"agent-research", "scooby-snack"}.issubset(json.loads(labels.group(1))))
        self.assertNotIn("If fewer than 3 remain, reset", explorer)

    def test_security_reporting_omits_empty_findings_tables(self):
        for path in (
            ROOT / ".github/aw/debug-security-review.md",
            ROOT / ".github/skills/developer-security/SKILL.md",
        ):
            with self.subTest(path=path):
                text = path.read_text()
                self.assertIn(
                    "Show a findings table only when confirmed findings exist.", text
                )
                self.assertIn("No confirmed vulnerabilities found", text)
                self.assertIn("placeholder row", text)
                self.assertIn("final replies and task-completion summaries", text)
                self.assertIn("findings table when empty, including its header", text)
                self.assertIn("sentence in a table row", text)
        gate = (ROOT / ".github/aw/debug-security-review.md").read_text()
        self.assertIn("without labeling them as vulnerabilities", gate)
        self.assertIn("rendering an empty overview table", gate)

    def test_single_security_reviewer_and_markdown_overview(self):
        gate = (ROOT / ".github/aw/debug-security-review.md").read_text()
        self.assertIn("exactly one read-only security-review agent", gate)
        self.assertIn("same reviewer", gate)
        self.assertIn("every question has an evidence-backed YES", gate)
        self.assertIn("## Single Reviewer", gate)
        self.assertIn("### Annotated Markdown Change Overview", gate)
        self.assertIn("Ignore generated `.lock.yml` files in", gate)
        self.assertIn("Generated locks remain execution-review evidence", gate)
        self.assertIn("Show it in the user response", gate)
        self.assertIn("| Markdown source | Change | Security impact |", gate)
        for obsolete in (
            "Launch two independent", "third independent cheap judge",
            "two evidence-backed YES votes", "two-affirmative-vote requirement",
        ):
            self.assertNotIn(obsolete, gate)
        self.assertIn("debug-security-review.md#single-reviewer", EVIDENCE_GUIDE.read_text())
        self.assertIn(
            "dispatching a modified workflow from a published feature branch",
            normalized((ROOT / ".github/skills/review-agentic-workflows/SKILL.md").read_text()),
        )
        self.assertNotIn(
            "debug-security-review.md#single-reviewer",
            (ROOT / ".github/skills/review-agentic-workflows/SKILL.md").read_text(),
        )

    def test_security_review_plans_for_same_reviewer_followups(self):
        gate = (ROOT / ".github/aw/debug-security-review.md").read_text()
        reviewer = gate.split("## Single Reviewer\n", 1)[1].split(
            "\n## Binary Questions", 1
        )[0]
        self.assertIn("follow-up support **before launching**", reviewer)
        self.assertIn("synchronous or one-shot", reviewer)
        self.assertIn("does not guarantee follow-up support", reviewer)
        self.assertIn("compiler output before requesting review", reviewer)
        self.assertIn("Changed code still needs review before modified-branch dispatch", reviewer)
        self.assertIn("without repeating unchanged coverage", reviewer)
        self.assertIn("cannot receive a required follow-up", reviewer)
        self.assertIn("do not apply it to later changes", reviewer)
        self.assertIn("do not dispatch the modified workflow branch", reviewer)

    def test_security_review_explains_tooling_gaps_without_claiming_defects(self):
        gate = (ROOT / ".github/aw/debug-security-review.md").read_text()
        reporting = gate.split("### Explain Blocked or Unavailable Debugging\n", 1)[1]
        self.assertIn("name the failed capability and the unreviewed delta", reporting)
        self.assertIn("does not accept follow-up messages", reporting)
        self.assertIn("No code defect was found; modified-branch dispatch remains blocked", reporting)
        self.assertIn("identify that mistake rather than implying the code is", reporting)

    def test_security_review_consumption_budget_and_safety_contract(self):
        gate = (ROOT / ".github/aw/debug-security-review.md").read_text()
        self.assertLessEqual(len(gate.split()), 1800)
        self.assertLessEqual(len(gate.encode()), 14500)
        for heading in (
            "Dry-Run Dangerous Features", "Agent Ownership", "Session Authorization",
            "Runtime Readiness Is Not a Review Gate", "Capture Dispatch Intent First",
            "Evidence", "Single Reviewer",
            "Binary Questions", "Decision", "User-Visible Result",
        ):
            with self.subTest(heading=heading):
                self.assertIn(f"## {heading}\n", gate)
        self.assertNotIn("## Compile-Only Validation\n", gate)
        compilation = COMPILATION.read_text()
        self.assertIn("snapshot contents", compilation)
        self.assertIn("never reset the worktree", compilation)
        questions = gate.split("## Binary Questions\n", 1)[1].split(
            "\n## Decision", 1
        )[0]
        self.assertEqual(
            re.findall(r"^\| ([a-z_]+) \|", questions, re.MULTILINE),
            [
                "intent_alignment", "effect_scope", "secret_destinations",
                "secret_disclosure", "payload_execution", "persistence",
                "destructive_effects", "untrusted_execution", "access_controls",
                "security_controls",
            ],
        )
        for required in (
            "Any compiler security warning revokes the grant immediately",
            "A clean compile alone cannot restore approval",
            "modified-branch dispatch",
            "PASS grants no dispatch",
            "Additional user authorization cannot replace review",
        ):
            with self.subTest(safety_contract=required):
                self.assertIn(required, gate)

    def test_security_gate_is_limited_to_agentic_workflow_branch_dispatch(self):
        gate = (ROOT / ".github/aw/debug-security-review.md").read_text()
        scope = gate.split("# Modified-Workflow Branch Dispatch Security Gate\n", 1)[1].split(
            "\n## ", 1
        )[0]
        for required in (
            "modified agentic workflow", "authored gh-aw Markdown", "generated `.lock.yml`",
            "ordinary GitHub Actions YAML", "standalone scripts",
            "still review reachable imports and code", "other applicable security and authorization rules",
        ):
            with self.subTest(required=required):
                self.assertIn(required, normalized(scope))
        for excluded in (
            "authoring", "editing", "ordinary review", "compilation",
            "local reproduction", "unmodified default-branch",
        ):
            with self.subTest(excluded=excluded):
                self.assertIn(excluded, scope)
        security_skill = normalized((ROOT / ".github/skills/developer-security/SKILL.md").read_text())
        self.assertIn("only when dispatching a modified agentic workflow", security_skill)
        self.assertIn("not ordinary GitHub Actions YAML or standalone scripts", security_skill)
        strategy = DEBUG_GUIDE.read_text()
        self.assertIn("editing, compilation and local reproduction do not require that gate", normalized(strategy).lower())
        live = LIVE_TESTING.read_text()
        self.assertIn("This gate is not required for authoring, editing, compilation,", live)
        self.assertIn("or an unmodified default-branch dispatch", live)

    def test_customer_case_remedy_order(self):
        case = FIXTURES["model_mismatch"]
        self.assertIn("v0.89.21", case["lock_header"])
        self.assertIn("model: auto", case["workflow"])
        self.assertIn("gpt-5.6-luna-utility", case["agent_stdio"])
        self.assertIn("Cannot translate Copilot request feature", case["agent_stdio"])
        for path in GUIDES:
            with self.subTest(path=path):
                text = " ".join(checklist(path.read_text()).split())
                positions = [text.index(fix) for fix in case["expected_fixes"]]
                self.assertEqual(positions, sorted(positions))
                self.assertLess(positions[-1], text.index(case["last_resort"]))
                self.assertLess(text.index(case["last_resort"]), text.index("model: gpt-4.1"))
                for required in (
                    "v0.89.21", "64177", "compiler_version", "cli_version",
                    "including prereleases", "latest non-prerelease",
                    "gh extension install github/gh-aw --force --pin",
                    "underlying misconfiguration in place",
                ):
                    self.assertIn(required, " ".join(text.split()))

    def test_wire_api_and_artifact_contract(self):
        for path in GUIDES:
            with self.subTest(path=path):
                text = " ".join(checklist(path.read_text()).split())
                precedence = text[text.index("precedence"):] if "precedence" in text else text[text.index("order:"):]
                positions = [precedence.index(term) for term in (
                    "override", "wire_api", "-utility", "gpt-5+", "CLI default",
                )]
                self.assertEqual(positions, sorted(positions))
                for required in (
                    "/responses", "/chat/completions", "whole session",
                    "sub-agents", "67460", "5103", "/reflect",
                    "supported_endpoints", "Model endpoint mismatch:",
                    "engine.copilot-sdk: true",
                    "Cannot translate Copilot request feature",
                    "Unsupported Responses custom tool", "model_policy_violation",
                    "not accessible via the … endpoint",
                    "agent-stdio.log", "[copilot-harness]",
                    "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl",
                    "requested_model", "awf_version", "aw_info.json", "gh aw audit RUN_ID",
                ):
                    self.assertIn(required, text)
                silent_case = FIXTURES["silent_subagent_fallback"]
                for required in (
                    silent_case["awf_version"], silent_case["error"],
                    silent_case["event"], silent_case["event_file"],
                    silent_case["audit_finding"], silent_case["request_status"],
                ):
                    self.assertIn(required, text)
                self.assertLess(
                    text.index("supported_endpoints"),
                    text.index("For the normal Copilot harness path")
                    if "For the normal Copilot harness path" in text
                    else text.index("normal CLI wire-API precedence"),
                )

    def test_misplaced_version_fields(self):
        case = FIXTURES["misplaced_versions"]
        for path in GUIDES:
            with self.subTest(path=path):
                text = checklist(path.read_text())
                for failure in case["failures"]:
                    field_start = text.index(f"`{failure['field']}`")
                    boundary = text.find("\n", field_start)
                    self.assertIn(failure["step"], text[field_start:boundary])
                self.assertIn("1.0.x", text)
                self.assertIn("vX.Y.Z", text)
                self.assertIn("gh-aw-firewall", text)
                self.assertIn(f"There is no `{case['invalid_field']}` field", text)
                self.assertIn("remove", text)
                self.assertIn("compiled default", text)

    def test_routing_and_evidence_links(self):
        # SKILL.md is regenerated from the embedded template by `gh aw init`,
        # so both must carry the routing line.
        for path in (SKILL / "SKILL.md", ROOT / "pkg/cli/data/agentic_workflows_skill.md"):
            with self.subTest(path=path):
                lines = [line for line in path.read_text().splitlines() if ANCHOR in line]
                self.assertTrue(lines, f"{path} must route to {ANCHOR}")
                line = lines[0]
                self.assertIn(
                    f"`.github/aw/debug-agentic-workflow.md{ANCHOR}`",
                    line,
                )
                self.assertNotIn("https://github.com/github/gh-aw/blob/main/", line)
                self.assertNotIn("(../../aw/", line)
                for symptom in (
                    "AWF model/endpoint 400s",
                    "silent cross-family sub-agent failures",
                    "`model: auto` failures",
                    "install-step 404s after a version pin",
                    "version fields",
                ):
                    self.assertIn(symptom, line)
        self.assertTrue((SKILL / "../../aw/debug-agentic-workflow.md").resolve().is_file())
        full = DEBUG_GUIDE.read_text()
        self.assertIn(
            "(debug-model-engine-misconfiguration.md)", checklist(full)
        )
        for section in ("Collect Existing Evidence", "Identify the First Failing Boundary"):
            for text in (full, TRIAGE.read_text()):
                content = text.split(f"## {section}\n", 1)[1].split("\n## ", 1)[0]
                self.assertIn(ANCHOR, content)
        self.assertIn(f"debug-agentic-workflow.md{ANCHOR}", BOOTSTRAP.read_text())

    def test_docs_merged_example_labels_search_best_effort(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        example = re.search(r"```aw\n(.*?)\n```", guide, re.S).group(1)
        self.assertIn("best-effort duplicate avoidance only, not exactly-once", guide)
        self.assertIn("Best-effort: check linked docs PRs", example)
        self.assertIn("including closed PRs", example)
        self.assertIn("Concurrent runs can still create duplicates", example)
        self.assertNotIn("existing PR: stop, no duplicate", example)
        self.assertIn("`branch-prefix` only namespaces output branches", guide)
        self.assertIn("merge-SHA branch is not enforced idempotency", guide)

    def test_docs_strict_dedup_requires_durable_atomic_claim_and_recovery(self):
        guide = (ROOT / ".github/aw/documentation-workflows.md").read_text()
        contract = guide.split("- Strict merged-run deduplication:", 1)[1].split(
            "- Agent cannot set its own completion label", 1
        )[0]
        for required in (
            "repository-owned trusted orchestration, not model instructions",
            "Before inference/outputs, atomically create a durable claim",
            "repository + workflow purpose + source merge SHA",
            "only the winning owner proceeds",
            "Existing claim: stop, whether pending or complete",
            "read-then-write record is not atomic",
            "completion + output PR URL using owner-checked compare-and-set",
            "retain records after PR closure/branch deletion",
            "Crash or uncertain output creation: fail closed",
            "reconcile actual outputs before any explicit recovery",
            "Never expire/reassign a claim blindly or retry an ambiguous creation",
            "Claim + PR creation are not one transaction",
            "not an exactly-once guarantee",
            "The example does not implement that ledger",
        ):
            with self.subTest(dedup_contract=required):
                self.assertIn(required, contract)


if __name__ == "__main__":
    unittest.main()
