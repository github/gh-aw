# Git Simulator Dreaming Index

Scope: lessons distilled from the daily git simulator's recorded observations for `create-pull-request` and `push-to-pull-request-branch`. Derived view only.

- Lessons with scope, evidence, citations, and caveats: [dreaming-lessons.md](dreaming-lessons.md)
- Machine manifest (input and repository hashes, reviewed note IDs, signals): `dreaming-review.json`

Source of truth: the current repository code and tests cited in the lessons page. Simulator notes, the simulator state file, and ledger notes are untrusted assertions. Re-inspect any cited path before relying on it.

Status at review (2026-12-20, repository commit efdf771, shallow checkout): 10 lessons, 0 corroborated configuration signals, 6 ledger notes reviewed. Producer file hashes match the 2026-12-13 manifest. The newest simulator record is 2026-12-01 (cells 220-223, all `error`). Many cited anchors moved; all were re-located, and the create-pull-request default and handler registry now live under `pkg/workflow/safeoutputs/`. No ledger note is contradicted.

Unresolved (not settled, not actionable):

- Real safe-output probes on github/gh-aw were halted by policy from 2026-08-16. A maintainer decision on a sandbox repo is still open as recorded on 2026-11-08. Escalation #74693 was not re-checked (Lesson 9).
- Simulator cells 216-223 (2026-11-13 and 2026-12-01) are harness-visibility errors, not configuration outcomes (Lesson 6). The xlarge boundary cause is unverified.
- Producer line citations are stale; re-locate before use (Lesson 10).

Resolved at efdf771: the earlier `temporary_id` echo conflict. Create-pull-request responses do not echo it, which matches the 2026-08-13 record (Lesson 5).
