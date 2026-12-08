---
description: Upgrade gh-aw and safely update or fix agentic workflows.
disable-model-invocation: true
---

# Agentic workflow upgrade playbook

Upgrade only the requested repositories and workflows. Use `gh aw`, not the
separate `copilot` runtime. Preserve repository instructions and workflow intent;
do not broaden permissions or invent configuration to pass. For authored
prompt or behavior changes, use
[update-agentic-workflow.md](update-agentic-workflow.md) instead.

## Choose the operation

| Goal | Command | Effect |
|---|---|---|
| Upgrade gh-aw and workflows | `gh aw upgrade` | May upgrade the extension; refreshes setup, applies codemods, updates actions, and compiles. |
| Refresh upstream workflows | `gh aw update [workflow-or-package]` | Updates `source:` workflows or a package; normally merges local changes, updates actions, and recompiles. |
| Migrate deprecated syntax | `gh aw fix [workflow]` | Previews codemods; `gh aw fix --write` applies them. Compile after writing. |
| Generate or validate locks | `gh aw compile [workflow]` | Compiles Markdown into Actions YAML; `--no-emit` validates without generating files. |

Use the requested operation rather than assuming an upgrade also refreshes
upstream sources. `gh aw update` selects releases for tag refs, advances branch
refs, and resolves a SHA ref to the source default branch's latest commit.
It can bump action major versions. Review its cooldown and version options;
`--no-merge` overwrites local edits and requires explicit authorization.

## Prepare each repository

1. Deduplicate requested repositories and identify the target version and
   delivery. Inspect repository instructions, branch, existing changes, workflow
   sources, setup, and open upgrade work. Do not overwrite unrelated changes or
   close existing PRs without authorization.
2. Record the current version when known. Review release notes and migration
   guidance through the target for breaking changes, permissions, defaults, and
   removed configuration.
3. Choose the requested `github/gh-aw` release tag or the latest stable tag.
   Verify the platform asset against that release's `checksums.txt` (integrity,
   not independent provenance). `gh extension install github/gh-aw --pin "$tag"`
   does not check it. Instead, save the verified binary as `gh-aw/gh-aw` under
   `$TMPDIR`, make it executable, and run `gh extension install .` from its
   `gh-aw` directory. Keep that directory until done. Use fresh `$TMPDIR` paths
   for `XDG_DATA_HOME` and `XDG_STATE_HOME` for installation and all runs;
   `GH_CONFIG_DIR` alone does not isolate extensions.
4. Match `gh aw --version` to the tag before and after upgrade. Use
   `--skip-extension-upgrade` to prevent self-upgrade only if the tag's source
   confirms support (the flag may be hidden). Do not proceed unless the release
   is verified and can be retained. Never change the user's install without
   authorization.

Work in the authorized checkout or `$TMPDIR` and respect sandbox restrictions.
Check remote side effects: PR flows can create branches, push, or close existing
upgrade PRs. Do not enable auto-merge without authorization. On a target
authorization or sandbox denial, stop; do not retry with other credentials or
bypass the restriction.

## Run and repair

Run the selected command in each repository and keep its warnings and errors.
Check version-specific flags before using them:

- `gh aw fix --write` can also refresh dispatcher instructions and delete legacy
  agent files, even when a workflow is named. Inspect repository rules and
  side effects first. Some `gh aw upgrade` releases support `--no-agent` to
  avoid agent changes or legacy cleanup; verify its behavior in the selected
  release and review the diff. Do not claim a skipped component was upgraded.
- If a repository contains no agentic workflow Markdown,
  `gh aw upgrade --no-compile` can upgrade setup without inventing a workflow.
  Report it as setup-only. Do not use `--no-compile` to hide failures;
  `--no-fix` also skips action updates and compilation.
- Respect source provenance and target-repository policies. In `github/gh-aw`,
  workflows declaring `source:` are upstream-managed: use `gh aw update`, change
  only the source pin, or update upstream first. Do not manually edit their
  authored body or generated lock. Preserve permitted local changes elsewhere;
  never hand-edit generated locks.

Group failures by cause, consult the relevant release and
[syntax guidance](syntax.md), fix one class at a time, and recompile affected
workflows. Preserve security settings and existing triggers. For example, if
Copilot setup validation requires a supported trigger, retain an existing
`workflow_call` and add a permitted trigger only when repository policy allows
it; do not disable setup validation to conceal the failure. Load
[campaign.md](campaign.md) or [experiments.md](experiments.md) when migrating
those workflow patterns.

### Connector and runtime changes

Consult [connectors.md](connectors.md) and the selected release's connector
contract. Require approved literal provider origins and resource grants where
the contract requires them. Do not invent Jira sites, project keys, Linear team
IDs, or other targets; do not request secret values in chat. Verify separately
that the expected secret names, credential format, and provider permissions are
provisioned. A successful compile does not prove authorization: an expression
may be frozen literally in a digest-protected connector plan rather than
resolving to an approved runtime grant. If targets or credentials are missing,
leave the affected upgrade blocked and report the non-secret information needed.

Compare behavior as well as syntax. Some releases enable default model routing
for eligible workflows without explicit models. Explain changes in routing,
inference, permissions, triggers, or credentials. For current opt-out semantics,
see [syntax-engine.md](syntax-engine.md);
`model-routing: false` disables implicit routing but does not guarantee the
same model selection as an older runtime. Preserve the intended behavior or
obtain authorization for an intentional change.

## Verify and report

Run a normal `gh aw compile` after source or codemod changes so locks are
regenerated, then inspect the Markdown, setup, action pins, and generated YAML
diffs. Check that each affected executable workflow has its lock, run
`git diff --check`, and record compile counts, warnings, failures, and untested
runtime behavior. Do not describe partial compilation or a setup-only upgrade
as a complete workflow upgrade.

Compilation is not permission to execute a workflow. Dispatch only when the user
explicitly requests a dry run and the published revision passes the review,
compilation, and live-execution gates in
[debug-agentic-workflow.md](debug-agentic-workflow.md). Dry-run protections do
not suppress arbitrary script effects; non-dry-run cloud dispatch is prohibited.

Follow repository delivery requirements for validated changes. For each
repository, report the old and target versions when known, changed workflows and
setup, automatic and manual fixes, behavioral changes, validation results,
warnings, and any branch or PR. For blocked work, report the affected files,
exact non-secret errors, attempted fixes, and missing decision or configuration;
do not publish it as successful. Create an issue only when requested or required,
and respect a decision to leave the repository blocked.
