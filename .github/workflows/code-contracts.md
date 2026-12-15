---
name: Code Contracts
emoji: "🔎"
description: Continuously inspects bounded module slices for broken contracts, drifting duplicate rules, silent fallbacks, and untested behavioral invariants, opening at most one concrete issue per run.

on:
  schedule:
    - cron: "17 */3 * * 1-5" # Every 3 hours on weekdays; pre-activation skips cleanly at zero AI cost when 5 unassigned issues are open
  workflow_dispatch:
    inputs:
      target:
        description: "Optional file path or family prefix (e.g. pkg/workflow/compiler) to inspect instead of automatic triage"
        required: false
        type: string
  # Native zero-token WIP gate (marks capped runs skipped, never failed).
  # Accepting an issue (assigning it to Copilot or a teammate) frees a slot automatically.
  skip-if-match:
    query: "is:issue is:open label:code-contracts no:assignee"
    max: 5

checkout:
  fetch-depth: 300

concurrency:
  group: code-contracts
  cancel-in-progress: false
  job-discriminator: "${{ github.run_id }}"

permissions:
  contents: read
  issues: read
  pull-requests: read
  copilot-requests: write

model: router/balanced
engine:
  id: copilot
max-turns: 50
max-daily-ai-credits: 10000
timeout-minutes: 20
tracker-id: code-contracts
imports:
  - shared/otlp.md
  - shared/reporting.md

network:
  allowed:
    - defaults

# Zero per-repo config required for common languages; optionally add CODE_CONTRACTS_EXTRA_EXTS (e.g. "scala,ex,exs").
env:
  CODE_CONTRACTS_EXTRA_EXTS: ""

tools:
  cache-memory: true
  bash:
    - "cat:*"
    - "ls:*"
    - "find:*"
    - "grep:*"
    - "rg:*"
    - "head:*"
    - "tail:*"
    - "wc:*"
    - "git log:*"
    - "git grep:*"
    - "git show:*"
    - "git ls-files:*"
    - "git status:*"

safe-outputs:
  create-issue:
    max: 1
    labels: [code-contracts]
    title-prefix: "[code-contracts] "
    expires: 14d
  noop:

steps:
  - name: Select bounded code-contracts slice
    env:
      GH_TOKEN: ${{ github.token }}
      MANUAL_TARGET: ${{ github.event.inputs.target }}
    run: |
      set -euo pipefail
      mkdir -p /tmp/gh-aw/agent

      # Collect files in open PRs and open + recent closed issues (fail closed on API errors so dedupe/busy checks stay sound).
      gh pr list --state open --limit 100 --json files --jq '.[].files[].path' | sort -u > /tmp/gh-aw/agent/busy_pr_files.txt
      gh issue list --label code-contracts --state open --limit 100 --json number,title,state,stateReason,closedAt,body > /tmp/gh-aw/agent/open_issues.json
      gh issue list --label code-contracts --state closed --limit 100 --json number,title,state,stateReason,closedAt,body > /tmp/gh-aw/agent/closed_issues.json
      gh issue list --label code-architecture --state open --limit 50 --json number,title,state,body > /tmp/gh-aw/agent/open_arch_issues.json

      # Run deterministic, language-agnostic slice selection (2 to 5 files) with independent visit tracking.
      python3 - <<'PY' > /tmp/gh-aw/agent/slice.json
      import json, os, re, subprocess, sys, time
      from collections import defaultdict
      from datetime import datetime, timezone

      def sh(*args):
          return subprocess.run(args, capture_output=True, text=True, check=False).stdout

      manual = (os.environ.get("MANUAL_TARGET") or "").strip()
      extra_exts = [e.strip().lstrip(".") for e in os.environ.get("CODE_CONTRACTS_EXTRA_EXTS", "").split(",") if e.strip()]
      state_path = "/tmp/gh-aw/cache-memory/code-contracts-state.json"

      default_exts = ["go", "ts", "tsx", "js", "jsx", "mjs", "cjs", "py", "rs", "java", "kt", "cs", "rb", "php", "c", "cc", "cpp", "h", "hpp", "swift", "sh"]
      all_exts = sorted(set(default_exts + extra_exts))
      CODE_EXT = re.compile(r"\.(" + "|".join(re.escape(e) for e in all_exts) + r")$", re.I)
      EXCLUDE_DIRS = re.compile(r"(^|/)(?:\.[^/]+|vendor|third_party|node_modules|dist|build|target|out|bin|obj|testdata|test_data|fixtures|migrations|docs|docs[-_]?site|website|public)/")
      TEST_RE = re.compile(r"(^|/)(tests?|spec|__tests__)/|[._](test|spec)\.|(^|/)test_|Tests?\.")

      all_files = [f for f in sh("git", "ls-files").splitlines() if f]
      src_files, test_files = [], set()
      for f in all_files:
          if not CODE_EXT.search(f) or EXCLUDE_DIRS.search(f) or f.endswith((".pb.go", ".d.ts")):
              continue
          try:
              with open(f, "r", encoding="utf-8", errors="strict") as fh:
                  head = "".join(fh.readline() for _ in range(5))
              if any(m in head for m in ("DO NOT EDIT", "@generated", "Code generated")):
                  continue
          except Exception:
              continue
          if TEST_RE.search(f):
              test_files.add(f)
          else:
              src_files.append(f)

      if not src_files:
          print(json.dumps({"skip": True, "reason": "no recognized source files found; configure CODE_CONTRACTS_EXTRA_EXTS if this repository uses another language"}))
          raise SystemExit(0)

      src_file_set = set(src_files)

      # Group files into cohesive families of <=4 files: dirname + first stem token,
      # refining to two stem tokens when a 1-token bucket exceeds 4 files (e.g. compiler_orchestrator_*),
      # and keying any remaining chunks stably by their first file stem (never #N).
      def stem_tokens(path):
          base = os.path.basename(path)
          stem = re.sub(r"\.[^.]+$", "", base)
          toks = [t.lower() for t in re.split(r"[_.-]|(?<=[a-z])(?=[A-Z])", stem) if t]
          return toks or [stem.lower()]

      def family_key(path, depth=1):
          d = os.path.dirname(path)
          tok = "_".join(stem_tokens(path)[:depth])
          return f"{d}/{tok}" if d else tok

      raw_fams = defaultdict(list)
      for f in sorted(src_files):
          raw_fams[family_key(f, 1)].append(f)

      refined_fams = defaultdict(list)
      for base, files in raw_fams.items():
          if len(files) <= 4:
              refined_fams[base].extend(files)
          else:
              for f in files:
                  refined_fams[family_key(f, 2)].append(f)

      families = {}
      for base, files in refined_fams.items():
          if len(files) <= 4:
              families[base] = files
          else:
              for i in range(0, len(files), 4):
                  chunk = files[i:i + 4]
                  first_stem = re.sub(r"\.[^.]+$", "", os.path.basename(chunk[0]))
                  families[f"{base}@{first_stem}"] = chunk

      # Busy files (in any open PR or edited in last 24h).
      busy = set()
      try:
          with open("/tmp/gh-aw/agent/busy_pr_files.txt") as fh:
              busy.update(l.strip() for l in fh if l.strip())
      except FileNotFoundError:
          pass

      # Cooldowns & cross-family dedupe list: keep ALL open issues (contracts + architecture) + most recent 30 closed issues.
      now = time.time()
      cooled = set()
      open_items, closed_items = [], []
      footer_re = re.compile(r"(?im)^\W*code-contracts\s+family\W*:?\s*`*([^\s`*]+)")

      def parse_ts(s):
          return datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp() if s else 0

      def load_json(p):
          try:
              return json.load(open(p))
          except Exception:
              return []

      for path, is_open in (
          ("/tmp/gh-aw/agent/open_issues.json", True),
          ("/tmp/gh-aw/agent/closed_issues.json", False),
      ):
          for it in load_json(path):
              body = it.get("body") or ""
              m = footer_re.search(body)
              fam = m.group(1).replace(r"\_", "_") if m else ""
              closed_ts = parse_ts(it.get("closedAt"))
              age_days = (now - closed_ts) / 86400.0 if closed_ts else 0
              rec = {
                  "number": it.get("number"),
                  "state": (it.get("state") or "").upper(),
                  "title": it.get("title", ""),
                  "family": fam,
              }
              if is_open:
                  open_items.append(rec)
                  if fam:
                      cooled.add(fam)
              elif age_days <= 60:
                  closed_items.append((closed_ts, rec))
                  if fam:
                      completed = (it.get("stateReason") == "COMPLETED")
                      if age_days <= (21 if completed else 60):
                          cooled.add(fam)

      for it in load_json("/tmp/gh-aw/agent/open_arch_issues.json"):
          open_items.append({
              "number": it.get("number"),
              "state": "OPEN",
              "title": it.get("title", ""),
              "family": "code-architecture",
          })

      closed_items.sort(key=lambda x: -x[0])
      recent_items = open_items + [rec for _, rec in closed_items[:30]]

      run_number = int(os.environ["GITHUB_RUN_NUMBER"])
      try:
          with open(state_path) as fh:
              state = json.load(fh)
          if (not isinstance(state, dict)
              or any(type(state.get(k, 0)) is not int or state.get(k, 0) < 0 for k in ("completed_runs", "last_run"))
              or state.get("last_run", 0) > run_number
              or not isinstance(state.get("visited", {}), dict)
              or any(type(v) is not int or not 0 <= v <= now for v in state.get("visited", {}).values())):
              raise ValueError("invalid visit state")
      except FileNotFoundError:
          state = {}
      except ValueError as exc:
          print(f"Ignoring {state_path}: {exc}", file=sys.stderr)
          state = {}
      visited = state.get("visited", {})
      completed_runs = state.get("completed_runs", 0)
      # Keep the top rank after a saved visit; advance for each unsaved run.
      offset = run_number - 1 - state.get("last_run", 0)

      # The shallow boundary has no parent on disk; don't count its tree as a mass addition.
      log_out = subprocess.run(
          ("git", "-c", "log.showRoot=false", "log", "--max-count=300", "--first-parent", "--no-renames",
           "--numstat", "--format=%x00%ct\t%an\t%h\t%s"),
          stdout=subprocess.PIPE, text=True, check=True,
      ).stdout
      history_times = []
      commits_in_window = 0
      churn_7d = defaultdict(int)
      sampled_commits = defaultdict(int)
      last_edit_ts = defaultdict(int)
      cochange = defaultdict(lambda: defaultdict(int))
      cochange_samples = defaultdict(lambda: defaultdict(list))
      seven_days_ago = now - 7 * 86400
      one_day_ago = now - 86400
      window_days = 90

      for block in log_out.split("\0")[1:]:
          lines = block.splitlines()
          timestamp, author, sha, subj = lines[0].split("\t", 3)
          ts = int(timestamp)
          history_times.append(ts)
          if ts < now - window_days * 86400:
              continue
          commits_in_window += 1
          rows = [row.split("\t", 2) for row in lines[1:] if row]
          if ts >= one_day_ago:
              busy.update(cols[2] for cols in rows if len(cols) == 3)
          if "[bot]" in author.lower() or "code-contracts" in subj.lower() or "code-health" in subj.lower():
              continue
          touched = []
          for cols in rows:
              if len(cols) == 3 and cols[0].isdigit() and cols[1].isdigit():
                  touched.append((cols[2], int(cols[0]) + int(cols[1])))
          if len(touched) > 30:
              continue
          code_paths = [p for p, _ in touched if p in src_file_set]
          for p, delta in touched:
              if p not in src_file_set:
                  continue
              sampled_commits[p] += 1
              if ts > last_edit_ts[p]:
                  last_edit_ts[p] = ts
              if seven_days_ago <= ts <= one_day_ago:
                  churn_7d[p] += delta
          sample = f"{sha} {subj[:80]}".strip()
          for i, a in enumerate(code_paths):
              for b in code_paths[i + 1:]:
                  if os.path.dirname(a) != os.path.dirname(b):
                      cochange[a][b] += 1
                      cochange[b][a] += 1
                      if len(cochange_samples[a][b]) < 3:
                          cochange_samples[a][b].append(sample)
                      if len(cochange_samples[b][a]) < 3:
                          cochange_samples[b][a].append(sample)

      oldest_sampled_ts = min(history_times)
      history_sample = {
          "window_days": window_days,
          "sampled_commits": len(history_times),
          "commits_in_window": commits_in_window,
          "oldest_sampled_commit_at": datetime.fromtimestamp(oldest_sampled_ts, timezone.utc).isoformat(),
          "newest_sampled_commit_at": datetime.fromtimestamp(max(history_times), timezone.utc).isoformat(),
      }

      # Apply the 14-day floor only when the sample covers the visit and shows no edits.
      eligible = {}
      for k, fs in families.items():
          if k in cooled or any(f in busy for f in fs):
              continue
          last_vis = visited.get(k, 0)
          newest_edit = max((last_edit_ts[f] for f in fs), default=0)
          if last_vis:
              since_vis = now - last_vis
              if since_vis < 7 * 86400:
                  continue
              if since_vis < 14 * 86400 and history_times[-1] <= last_vis and newest_edit <= last_vis:
                  continue
          eligible[k] = fs

      selected_key, selection_mode = None, None
      if manual:
          matches = [k for k, fs in families.items() if manual in k or any(manual in f for f in fs)]
          if matches:
              selected_key, selection_mode = sorted(matches)[0], "manual"

      # Reserve every 3rd completed review for least-recently-reviewed family so busy repos never starve quiet code.
      if not selected_key and eligible:
          force_sweep = (completed_runs % 3 == 2)
          recent = [] if force_sweep else sorted(
              ((sum(churn_7d[f] for f in fs), k) for k, fs in eligible.items()
               if sum(churn_7d[f] for f in fs) > 0 and max((last_edit_ts[f] for f in fs), default=0) > visited.get(k, 0)),
              reverse=True,
          )
          ranked = [k for _, k in recent]
          ranked.extend(sorted(
              eligible.keys() - set(ranked),
              key=lambda k: (visited.get(k, 0), -sum(sampled_commits[f] for f in eligible[k]), k),
          ))
          index = offset % len(ranked)
          selected_key = ranked[index]
          selection_mode = "recent-drift" if index < len(recent) else "lru-sweep"

      if not selected_key:
          print(json.dumps({"skip": True, "reason": "all families are temporarily ineligible (busy or cooldown windows)", "history_sample": history_sample}))
          raise SystemExit(0)

      visited[selected_key] = int(now)
      state["last_run"] = run_number
      state["completed_runs"] = completed_runs + 1
      state["visited"] = {k: v for k, v in visited.items() if k in families}
      json.dump(state, open(state_path, "w"))

      slice_files = list(families[selected_key])
      slice_dir = os.path.dirname(slice_files[0])
      companions = []
      for f in slice_files:
          d, base = os.path.dirname(f), os.path.splitext(os.path.basename(f))[0]
          for tf in sorted(test_files):
              if os.path.dirname(tf) == d and base in os.path.basename(tf) and tf not in companions:
                  companions.append(tf)
                  break

      co_scores = defaultdict(int)
      co_examples = defaultdict(list)
      for f in slice_files:
          for other, cnt in cochange[f].items():
              if other not in slice_files and cnt >= 2:
                  co_scores[other] += cnt
                  for s in cochange_samples[f][other]:
                      if s not in co_examples[other] and len(co_examples[other]) < 3:
                          co_examples[other].append(s)
      top_cochange = sorted(co_scores.items(), key=lambda kv: (-kv[1], kv[0]))[:3]

      print(json.dumps({
          "skip": False,
          "selection_mode": selection_mode,
          "family": selected_key,
          "slice_dir": slice_dir,
          "files": slice_files,
          "test_companions": companions[:2],
          "top_cross_dir_cochange": [
              {"path": p, "shared_commits": c, "sample_commits": co_examples[p]}
              for p, c in top_cochange
          ],
          "history_sample": history_sample,
          "sampled_commits_by_file": {f: sampled_commits[f] for f in slice_files},
          "recent_items": recent_items,
      }, indent=2))
      PY
      cat /tmp/gh-aw/agent/slice.json
---

# Code Contracts Review

You are conducting a focused, read-only **contract, invariant, and single-source-of-truth review** of one bounded slice of this repository. (Broader subsystem architecture and central-type structure are handled separately by `code-architecture`; focus here on concrete behavioral contracts, drifting rules, and boundary mismatches.)

## Step 1: Load the Selected Slice & Check Existing Items

Read `/tmp/gh-aw/agent/slice.json`.

- If `"skip": true`, call `noop` with the skip reason and stop immediately.
- Read `recent_items` first so you **never duplicate an open or recently closed finding** (if your suspected finding overlaps one of those by defect, symbol, or shared file pair, emit `noop`).
- Read all files listed in `files` and `test_companions`.
- **Static review only:** Verify contracts from source, callers, and tests. Do not try to execute `go`, `node`, test runners, or container commands, and do not mention blocked execution probes in issues or `noop` notes.
- **Mandatory context step:** Before proposing any issue, you **must trace at least one real caller/consumer, sibling module, or behavioral test outside the inspected function** (you may read anywhere in the repository) to verify actual usage, module boundaries, and concrete consequences.
- **Investigation budget:** Around ~25 tool calls, stop opening new leads and commit to your strongest candidate (or `noop`). Use any remaining calls only to verify that single candidate. If it is not verified by ~40 tool calls, emit `noop` noting what you would check next — never file a half-verified issue just to justify the effort spent.

## Step 2: Evaluate the Slice Through Core Contract Principles

Reason from first principles rather than checking off a narrow bug list. Focus on places where callers, siblings, or cross-layer consumers silently disagree or depend on unstated assumptions:

- **Single Authority for Domain Rules:** When a rule, default, schema, or transformation is needed in multiple places, does it have one authoritative owner? Where two paths interpret the same input or state, do they actually agree on edge cases?
- **Explicit Contracts & Honest Error Handling:** Can a caller use this code safely from its types and signatures alone without remembering hidden preconditions, ordering rules, or undocumented defaults? Are failures or invalid inputs silently masked into plausible defaults?
- **Boundary & Representation Integrity:** Does this slice respect clear module boundaries (clean typed representations where meaning is relied on, safe ownership of mutable state across calls), or do callers and producers make conflicting assumptions about shape, lifecycle, or ownership?
- **Safety Net:** Are hot, behavior-critical contracts actually exercised by tests, or could a broken assumption or past regression pass CI silently?

Always check the legitimate exceptions before flagging anything: intentionally independent policies across separate domains, deliberate top-level degraded-mode handlers, open-ended pass-through metadata, and local mutation confined to one owner.

## Step 3: Emit At Most ONE Concise Issue (or `noop`)

**`noop` is a normal, successful outcome.** If the slice is already well-designed, cohesive, and reasonably tested, call `noop` explaining briefly why nothing cleared the bar.

Pick only your **single highest-impact finding** supported by at least one traced caller/consumer or test and a **concrete consequence** (real bug, silent drift, cross-module change amplification, or unguarded hot invariant — never size, churn, or nesting alone).

Write for a maintainer who does not have the files open: keep the top summary high-level and easy to scan, then back it up with short verbatim code excerpts from current source so the reader can see the mismatch immediately. Name design principle(s) plainly (never by number) and avoid brittle line numbers. Every issue MUST follow this layered structure:
- **Summary:** Name the relevant design principle(s) (for example, `Boundary & Representation Integrity`) followed by a 2-sentence plain-English summary of the contract defect and its concrete consequence.
- **What happens today:** A short before/after scenario showing a real input, config, or state (what happens today versus what should happen instead), followed by **2 short verbatim code excerpts (about 4 to 10 lines each)** from current source showing the two disagreeing sites, each headed by its repository-relative file path and symbol name. Show only existing code that proves the mismatch; do not paste full files or proposed implementation patches.
- **Scope & coverage:** Affected files or components with at least 2 verified sites (including a traced caller/consumer or conflicting site), the observable signal, and current test coverage status (tuck lists of more than 4 files into a collapsible `<details>` block).
- **Proposed first PR:** The single owner/boundary and smallest 1-PR first step (including what native unit test would keep it fixed) so a maintainer can approve and assign it directly.
- A visible footer line at the bottom: plain text `Code-contracts family:` followed by the family in a single inline code span.

Keep prose concise while leaving room for the 2 short verbatim code excerpts. Check legitimate exceptions before filing, but do not print checklist boilerplate (such as "this is not an independent policy") or cite unrelated commits just to note they are non-causal; mention a caveat only when a human reviewer would genuinely question it.

### Strictly Banned Outputs (Emit `noop` Instead)
- Style, formatting, comment-only, or purely cosmetic naming issues.
- Splitting a cohesive file solely because of line count.
- Recommending interfaces with only one implementation and no real decoupling/testability payoff.
- Flattening nesting or minor local tweaks without a concrete caller, contract, or coupling payoff.
- Speculative generalizations or vague "consider refactoring..." issues without a concrete consequence and 1-PR first step.
- Duplicating any open or recent item in `recent_items`.
