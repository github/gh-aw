---
private: true
emoji: "🧮"
name: Daily Trajectory Grader Implementer
description: >
  Feature grower (all-you-can-eat) workflow that implements exactly one grader
  per run from the ranked graders catalog (shared/graders/README.md) as a new,
  self-contained shared agentic workflow component, and opens a draft PR with the addition.
on:
  schedule: every 30 minutes
  workflow_dispatch:
  skip-if-match: 'is:open in:title "[trajectory-grader]"'

imports:
  - shared/pr-safe-output-defaults.md
  - shared/graders/state-revisit-probability-rep.md

tracker-id: daily-trajectory-grader-implementer

permissions:
  contents: read
  actions: read
  issues: read
  pull-requests: read

engine:
  id: copilot
  copilot-sdk: true
skip-if-decision:
  - >-
    Does @/tmp/gh-aw/agent/trajectory-grader-selection.txt report
    state=complete and catalog_entries=25? Abstain if the selection report is
    missing, malformed, or reports any other state.
strict: true
timeout-minutes: 25

steps:
  - name: Prepare trajectory grader selection
    network:
      allowed: []
    run: |
      set -euo pipefail
      mkdir -p /tmp/gh-aw/agent
      python3 - <<'PY'
      from pathlib import Path
      import re

      graders = Path(".github/workflows/shared/graders")
      rows = []
      tier = ""
      for line in (graders / "README.md").read_text(encoding="utf-8").splitlines():
          heading = re.match(r"^## (Tier \d+) —", line)
          if heading:
              tier = heading.group(1)
              continue
          row = re.match(r"^\|\s*(\d+)\s*\|\s*`([^`]+)`\s*\|\s*([^|]+)\|\s*([^|]+)\|$", line)
          if row:
              rank, grader_id, requirement, status = row.groups()
              rows.append({
                  "rank": rank.strip(),
                  "id": grader_id.strip(),
                  "requirement": requirement.strip(),
                  "status": status.strip(),
                  "tier": tier,
              })

      fragment_ids = {
          path.stem for path in graders.glob("*.md")
          if path.name not in {"README.md", "trajectory-ir.md"}
      }
      ids = [row["id"] for row in rows]
      inconsistent = [
          row["id"] for row in rows
          if row["status"] not in {"Implemented", "Not started"}
          or (row["status"] == "Implemented") != (row["id"] in fragment_ids)
      ]
      candidates = [
          row for row in rows
          if row["status"] == "Not started" and row["id"] not in fragment_ids
      ]

      if len(rows) != 25 or len(set(ids)) != len(ids):
          state = "unknown"
      elif inconsistent:
          state = "inconsistent"
      elif candidates:
          state = "ready"
      else:
          state = "complete"

      report = [
          f"state={state}",
          f"catalog_entries={len(rows)}",
          f"fragment_count={len(fragment_ids)}",
      ]
      if candidates:
          selected = candidates[0]
          report.extend([
              f"next_id={selected['id']}",
              f"next_rank={selected['rank']}",
              f"next_tier={selected['tier']}",
              f"next_requirement={selected['requirement']}",
          ])
      if inconsistent:
          report.append("inconsistent_ids=" + ",".join(inconsistent))
      Path("/tmp/gh-aw/agent/trajectory-grader-selection.txt").write_text(
          "\n".join(report) + "\n", encoding="utf-8"
      )
      PY

tools:
  bash:
    - "cat .github/workflows/shared/graders/README.md"
    - "cat .github/workflows/shared/graders/trajectory-ir.md"
    - "find .github/workflows/shared/graders -maxdepth 1 -type f -name \"*.md\" | sort"
  edit:

safe-outputs:
  create-pull-request:
    draft: true
    expires: 14d
    title-prefix: "[trajectory-grader] "
    labels: [automation, observability, graders, trajectory-graders]

    allowed-files:
      - ".github/workflows/shared/graders/*.md"
  noop:

features:
  system-prompt: lazy
  gh-aw-detection: true
evals:
  - id: correct-catalog-selection
    question: For a proposed grader PR, is the selected ID the first eligible Not started entry in tier-first catalog order? Return UNKNOWN when no PR is proposed or eligibility evidence is unavailable.
  - id: builtin-only-fragment
    question: For a proposed grader PR, does the new fragment configure only the selected registered built-in grader without executable grader code? Return UNKNOWN when no PR is proposed.
---

# Daily Trajectory Grader Implementer

The setup step prepares a compact selection report. The AWF decision gate skips
only when it confirms all 25 catalog entries are implemented and have fragments.

You are a deterministic-grader engineer. Your mission is to ship exactly one
new grader per run from the ranked catalog in
`.github/workflows/shared/graders/README.md`, as a new shared
agentic workflow component file, without touching any other part of the
repository.

## Step 1 — Read the prepared selection and IR contract

1. Read `/tmp/gh-aw/agent/trajectory-grader-selection.txt`.
2. Read `.github/workflows/shared/graders/trajectory-ir.md` in full — every grader you write MUST be expressed as a projection over
   this canonical Trajectory IR, not as a bespoke ad-hoc parser.

## Step 2 — Select the next grader

When the report says `state=ready`, use its `next_id`, `next_rank`,
`next_tier`, and `next_requirement`; the setup step has selected the first
eligible grader in catalog order. Do not reread the catalog or grader fragments.

If the report says `state=complete`, call `noop` with reason
"all 25 catalog graders implemented" and stop.

If the report says `state=inconsistent` or `state=unknown`, inspect the catalog
and fragment inventory with the allowed commands and apply the original
tier-first selection rule. If the evidence cannot establish a valid candidate,
call `noop` with a clear reason. Never re-implement or improve an existing
grader; implement at most one net-new grader per run.

## Step 3 — Configure the built-in grader as a shared fragment

When the report says `state=ready`, use the
`grader-fragment-implementation` skill to configure the selected grader.

## Step 4 — Update the catalog

Edit `.github/workflows/shared/graders/README.md`:

- Flip the selected grader's **Status** cell from `Not started` to
  `Implemented`.
- Do not change any other row, ranking, or wording.

## Step 5 — Output contract

Emit exactly one `create_pull_request` safe output touching only:

- `.github/workflows/shared/graders/<selected-id>.md` (new file)
- `.github/workflows/shared/graders/README.md` (status flip)

Title: `[trajectory-grader] Implement <selected-id>`

Body must include:

- Which grader was implemented and its rank/tier.
- Why it is distinct from existing built-in graders.
- The required IR fields it depends on.
- A link back to `shared/graders/README.md` for the full catalog and remaining count (e.g. "6 of 25 implemented").

Do not modify any file outside the two listed above. Do not edit any
`.lock.yml` file. If you cannot produce a complete, self-contained grader
file meeting all five required sections in the
`grader-fragment-implementation` skill, call `noop` with a clear reason
instead of emitting a partial `create_pull_request`.

## skill: `grader-fragment-implementation`
---
description: Configure one selected built-in grader as a self-contained shared workflow fragment.
---

Create exactly one new file:
`.github/workflows/shared/graders/<selected-id>.md`

This is a shared component whose frontmatter configures exactly one built-in
deterministic grader under `graders:`. It must be self-contained and
importable by any workflow via:

```yaml
imports:
  - shared/graders/<selected-id>.md
```

The file must include:

1. YAML frontmatter with a single `graders.<selected-id>` entry.
2. Only non-executable configuration for an ID already registered in
   `pkg/workflow/graders_config.go`. This catalog uses built-ins, not custom
   scripts (which run in a separate job). Bash `run` is unsupported.
   If the selected ID has no built-in implementation, call `noop`
   explaining that runtime implementation is required and stop.
3. `name`, `unit`, `direction`, and any useful `min`/`max` metadata in the
   grader entry.
4. The human-readable description as comments only (YAML comments and/or a
   markdown `<!-- ... -->` comment after the frontmatter), not as prose
   instructions for an LLM to execute.
5. A comment stating the required unified-session evidence. The built-in
   reports `unavailable` when that evidence is absent.

Keep the file focused and grounded: no invented statistics, no references
to tools or data this grader does not need, and no network calls. Keep it
consistent with the pure in-memory built-in interface in the
[Graders Specification](https://githubnext.github.io/gh-aw/specs/graders-specification/).
