---
name: review-agentic-workflows
description: Review agentic workflow changes for correctness, security posture, and optimization opportunities with compile, validation, and audit evidence.
---

# Review Agentic Workflows

Use this skill when asked to review `.github/workflows/*.md` agentic workflows or their generated `.lock.yml` outputs.
Reference workflow authoring skill guidance at: https://raw.githubusercontent.com/github/gh-aw/main/.github/skills/agentic-workflows/SKILL.md

## Agent ownership

The agent inspects sources/dependencies, compiles, runs scanners, gathers
evidence, resolves findings and cleans up. Do not assign technical review to
the user; report blockers and request only decisions/authorization the agent
cannot supply. For modified-workflow branch dispatch, follow the
[branch-dispatch gate](../../aw/debug-security-review.md); the agent prepares
evidence for human validation.

For an explicit workflow review, require exactly one read-only security-review
agent per reviewed revision. Resolve coverage questions with that reviewer; do
not require parallel judges, majority votes or a tie-breaker. Use the same
reviewer for follow-ups; never shop for a favorable verdict.
This review task is independent of the branch-dispatch gate. Only dispatching
a modified workflow from a published feature branch requires that gate's
session authorization and live-dispatch steps.

For a modified-workflow branch dispatch, the user may explicitly authorize live
debugging for the current session rather than approve each run. Record the grant
and agreed scope/bounds; reuse it for in-scope revisions only after the agent
repeats the required technical review. Any compiler security warning invalidates
session approval immediately, even if later fixed: resolve it, re-review, and
obtain fresh explicit authorization. Follow the shared
[session authorization rules](../../aw/debug-security-review.md#session-authorization);
a request to update this skill is not itself a session-wide execution grant.

Workflow registration/activation and secret presence, validity, or expiry are
runtime readiness checks, not pre-dispatch review gates. Do not require workflow
or secret inventories, organization-admin access, or proof of usable credentials
before an otherwise authorized run. Dispatch and the workflow's startup/authentication
checks establish readiness; report their actual failures without automatic retries
or enabling workflows. Continue to review declared credential flows, authorized
destinations, permissions, and redaction without retrieving secret values. Missing
readiness metadata alone is not a security finding or an UNKNOWN safety verdict.

## Self-contained setup (do not assume environment is ready)

### Step 0) Verify CLI

From the repository root, confirm `gh aw --help` works. If unavailable, run
`./install-gh-aw.sh` when present and verify again; otherwise report the blocker.

## Review workflow

### 1) Scope the review

Run this scope check in the review step:

```bash
BASE_REF="${BASE_REF:-origin/main}"
if git rev-parse --verify "$BASE_REF" >/dev/null 2>&1; then
  git diff --name-only "$BASE_REF...HEAD" -- .github/workflows/
else
  git diff --name-only -- .github/workflows/
fi
```

If source `.md` files changed, treat generated `.lock.yml` drift as part of the review.

### 2) Compile with validation + security tools

For changed workflows, run strict compilation with validators:

```bash
gh aw compile --strict --actionlint --zizmor --poutine --runner-guard --yamllint --shellcheck
```

If `gh aw` extension is unavailable but local binary exists:

```bash
./gh-aw compile --strict --actionlint --zizmor --poutine --runner-guard --yamllint --shellcheck
```

For debug/dry-run reviews, the agent runs `gh aw compile WORKFLOW --dry-run`,
adding available scanners as required by the shared guidance. Do not combine
`--dry-run` with `--no-emit`: emitted locks are part of the evidence. A
disposable checkout is optional. Running in the current checkout and reverting
only compiler-generated changes is permitted after snapshotting all affected
files, preserving diagnostic outputs, and checking for concurrent edits.
Restore pre-existing user changes exactly; never use a broad worktree reset.
Follow the independent compile-only preservation instructions in
[`debug-compilation.md`](../../aw/debug-compilation.md#development-compilation);
they do not require the branch-dispatch security gate.

Fail review on compilation errors or High/Critical security findings unless explicitly justified.

### 3) Enforce security best practices

Require and verify:

- least-privilege `permissions:` (no `write-all` without explicit rationale)
- pinned third-party actions by full commit SHA
- safe handling of untrusted GitHub event data (no direct template injection into shell)
- explicit `safe-outputs` limits (`max`, constrained event/action sets)
- no broadening of network/tool access without justification
- no integrity downgrades (for example lower `min-integrity`)

### 4) Detect suspicious weakening changes

Treat these as suspicious until proven safe:

- permission expansion (especially new `write` scopes or global writes)
- relaxed security controls (`strict: false`, reduced guardrails, disabled scans)
- larger write blast radius (`safe-outputs` limits removed or sharply increased)
- reduced provenance controls (unpinning actions, mutable refs)
- wider external access (new unrestricted network domains/ecosystems)
- prompt or script edits that reintroduce command/template injection risk

Use targeted diffs and call out before/after impact.

### 5) Audit and optimize (when run data exists)

Use `gh aw audit <run-id-or-url>` and `gh aw logs --start-date -14d
--workflow-name <name>` when run IDs/URLs are available. Look for excess
tokens/cost, retries, slow steps, redundant tools and firewall denials.

Recommend minimal, safe optimizations that keep or improve security posture.

## Review output contract

Show an annotated before/after overview of changed authored Markdown with
source links, security impact, preserved controls and evidence gaps. Exclude
generated lock diffs, but include locks in execution-review evidence. State
scope, outcome, checks, findings and gaps in visible result sentences; keep
review and dry-run results separate.
Return **Security regressions (must-fix)**, **Validation/scanner results**, and
**Optimization opportunities** (only when supported by run evidence). Each
finding names severity, files, rationale and remediation. Follow the shared
[dry-run result](../../aw/debug-compilation.md#user-visible-dry-run-result) contract.
