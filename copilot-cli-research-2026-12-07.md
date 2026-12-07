### December 7 research notes

- Graphify cancelled during extraction on Dec 5 and 6; Copilot did not start. Job duration was consistent with the 20-minute publisher budget, but metadata alone does not establish the cancellation cause. Dec 7 extracted in 1,121 seconds. Prioritize stage timings and trusted incremental extraction; retain strict snapshot validation.
- Compared with [Dec 4](https://github.com/github/gh-aw/issues/84188), 11 direct Copilot workflows moved to Pi, explaining the decline from 139 to 128 compiled primary Copilot workflows. Compare outcomes on paired fixtures instead of attributing the shift to runtime performance. Manifest coverage for work-queue grew from 16 to 34; six current Copilot manifests declare LSP.
- Canary [CLI v1.0.121](https://github.com/github/copilot-cli/releases/tag/v1.0.121) against 1.0.115 for headless final-answer and MCP continuity behavior, separately from SDK 2.0.0 / CLI 1.0.113. No canary was dispatched.
- The Dec 4 root snapshot restored. Keep dated snapshots at the root and verify the Dec 7 entry on a later restore.
