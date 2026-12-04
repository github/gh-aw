# Copilot CLI research notes

## 2026-12-04 — run 47261024512

- The December 3 root-level snapshot restored with the expected date, run ID and source revision; [#83658](https://github.com/github/gh-aw/issues/83658) is the independent baseline. Keep root-level paths until the workflow examples are corrected.
- Checkout `a75e5bdc12f052b1e73aed3ddaec4f1ad32fd344`: 375 pairs, 128 explicit Copilot workflows and 139 primary Copilot locks; version counts unchanged (93 at 1.0.113, 46 at 1.0.115). Direct routing blocks rose from nine to ten when Avenger opted into observe. Four sampled Avenger runs had failed agent jobs and successful routing-history jobs; writer success does not establish row coverage or explain the agent failures.
- Latest stable [1.0.120](https://github.com/github/copilot-cli/releases/tag/v1.0.120) adds headless final-answer changes worth CLI-only regression tests. SDK behavior is not established by prompt-mode release notes.
- Nov 26–Dec 3: eight distinct revisions; publisher median 904s versus Copilot median 127.5s, longer in all eight. On Dec 3 the offline extraction step occupied 1,084 of 1,103 publisher seconds; this step includes indexer setup. Seal and save took 3s and 1s.
- Compiled manifest census: safeoutputs 139, GitHub 74, agenticworkflows and work-queue 16 each, Serena 13, mcpscripts 6 and Graphify 1. Manifest presence is not runtime use.

## 2026-12-03 — run 47030496836

- Checkout `300e95a222dffd7743f2aa1c31909cf5f05a84ed`: 375 workflow source/lock pairs, 128 explicit Copilot declarations, 139 compiled primary selections. Compared with [December 2](https://github.com/github/gh-aw/issues/83222), three non-Copilot pairs were added; 46 Copilot locks advanced from 1.0.103 to 1.0.115, and 93 remain at 1.0.113. Locks are not runtime version evidence.
- Stable [1.0.119](https://github.com/github/copilot-cli/releases/tag/v1.0.119) includes headless OpenTelemetry and Auto endpoint fixes. Keep SDK pairing and verification separate; no canary was run.
- Of 128 explicit workflows, 48 declare max-tool-denials and none declare max-tool-calls; measure dispatches before piloting the SDK aggregate cap. Graphify was longer than Copilot execution in all eight completed runs sampled Nov 25–Dec 2, which had eight distinct head revisions.
- The mounted nested snapshot still dated to September 8 despite a green December 2 memory job. The workflow glob only matches root files; nested writes yielded a zero-byte eligible patch. The current snapshot is staged as root-level `copilot-cli-research-snapshot.json`. Check its date, revision, and run ID on the next restore; local validation does not establish downstream persistence.

## Historical notes — September 2026 (different counting method)

### Previously reported gaps
- --share flag: 1 workflow (unchanged for months)
- --disable-builtin-mcps: 2 workflows only
- manual --add-dir usage: 1 workflow
- plugins: (Agent Plugins) config: 0 workflows use `plugins:` despite Copilot supporting it
- engine.version genuine pinning for copilot: rare
- engine.model override in copilot: still mostly alias-based (`small`, `openai/gpt-5.4`) rather than explicit copilot slugs

## Resolved/Improved since Aug-23
- custom agent files (`agent:`) usage jumped from 215 → 246 workflows — strong adoption
- repo-memory adoption grew from 2 → 38 workflows — big improvement
- gh-proxy mode (tools.github.mode) now used in 104 workflows — solid adoption
- sandbox config now in 230 workflows (up from earlier low counts)

## Historical Trend
- total_workflows: 233 (May-21) → 261 (Jul-25) → 289 (Aug-23) → 299 (Sep-07)
- copilot engine (broad incl. extended id/engine block): ~109/299 (36%)

## New Focus Areas (Sep-07 run)
- Agent Plugins (`plugins:`) feature has zero real-world adoption — worth a demo workflow
- --share flag still essentially unused; conversation-tracking benefit not being leveraged
- BYOK (COPILOT_PROVIDER_*) usage remains low (3 workflows) — mostly smoke tests

## Run 2026-09-08 (34184590907) — stable, no regressions
- Numbers essentially unchanged from Sep-07 run (only counting method for extended id differs slightly: 88 vs 109 previously — using stricter "id: copilot" grep this run).
- plugins: still 0 real-world workflow adoption despite schema support (agent-plugins.org integration exists in engine schema).
- --share and --add-dir manual usage remain flat at 1 workflow each — confirmed persistent gap across 4+ runs now.
- --disable-builtin-mcps flat at 2.
- Model usage diversified: gpt-5.3-codex (47), openai/gpt-5.4 (43), aliases small/large (47 combined) still dominate; genuine copilot model slugs used in ~15% of configs.
- Engine version pinning for copilot only in 11 workflows — most rely on floating/default version.
