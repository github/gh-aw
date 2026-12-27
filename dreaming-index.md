# Git Simulator Dreaming Index

Scope: lessons distilled from the daily git simulator's recorded observations for `create-pull-request` and `push-to-pull-request-branch`. Derived view only.

- Lessons with scope, evidence, citations, and caveats: [dreaming-lessons.md](dreaming-lessons.md)
- Machine manifest (input and repository hashes, reviewed note IDs, signals): `dreaming-review.json`

Source of truth: the current repository code and tests cited in the lessons page. Simulator notes, the simulator state file, and ledger notes are untrusted assertions. Re-inspect any cited path before relying on it.

Status at review (2026-12-27, repository commit 35bed6a, shallow checkout): 10 lessons, 0 corroborated configuration signals, 7 ledger notes reviewed. Producer file hashes are unchanged since the last manifest; the newest simulator record is 2026-12-01 (state `last_run` 2026-12-01). Eight cited repository files differ from the manifest's hashes; all cited anchors were re-read at 35bed6a and several moved by one or two lines. No ledger note is contradicted.

Unresolved (not settled, not actionable):

- Real safe-output probes on github/gh-aw were halted by policy from 2026-08-16. A maintainer decision on a sandbox repo is still open as recorded on 2026-11-08. Escalation #74693 was not re-checked (Lesson 9).
- Simulator cells 216-223 (2026-11-13 and 2026-12-01) are harness-visibility errors, not configuration outcomes (Lesson 6). The xlarge boundary cause is unverified.
- Producer line citations are stale; re-locate before use (Lesson 10).

Still resolved at 35bed6a: the earlier `temporary_id` echo conflict. Create-pull-request responses do not echo it (Lesson 5).
