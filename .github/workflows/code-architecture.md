---
name: Code Architecture
emoji: "🏛️"
description: Periodically reviews one central type or module boundary using computed structural facts to surface high-leverage encapsulation, decoupling, state-lifetime, and abstraction issues, opening at most one concrete issue per run.

on:
  schedule:
    - cron: "37 */3 * * 1-5" # Every 3 hours on weekdays; pre-activation skips cleanly at zero AI cost when 5 unassigned issues are open
  workflow_dispatch:
    inputs:
      mode:
        description: "Optional review mode: 'type' (central type) or 'boundary' (directory/package surface); blank = automatic"
        required: false
        type: string
      target:
        description: "Optional type name (e.g. Compiler, WorkflowData) or directory path (e.g. pkg/workflow) to review"
        required: false
        type: string
  # Native zero-token WIP gate (at most 5 open unassigned architectural proposals per repository).
  skip-if-match:
    query: "is:issue is:open label:code-architecture no:assignee"
    max: 5

checkout:
  fetch-depth: 300

concurrency:
  group: code-architecture
  cancel-in-progress: false
  job-discriminator: "${{ github.run_id }}"

permissions:
  contents: read
  issues: read
  pull-requests: read
  copilot-requests: write

# Valid router tiers: router, router/economy, router/balanced, router/robust.
# Pilot results showed router/balanced (Sol/Sonnet) already performs strongly; switch to router/robust for maximum depth.
model: router/balanced
engine:
  id: copilot
max-turns: 60
max-daily-ai-credits: 10000
timeout-minutes: 30
tracker-id: code-architecture
imports:
  - shared/otlp.md
  - shared/reporting.md

network:
  allowed:
    - defaults

env:
  CODE_ARCHITECTURE_EXTRA_EXTS: ""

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
    labels: [code-architecture]
    title-prefix: "[code-architecture] "
    expires: 30d
  noop:

steps:
  - name: Collect open issue and PR state
    env:
      GH_TOKEN: ${{ github.token }}
    run: |
      set -euo pipefail
      mkdir -p /tmp/gh-aw/agent
      gh issue list --label code-architecture --state open --limit 50 --json number,title,state,stateReason,closedAt,body > /tmp/gh-aw/agent/open_arch.json
      gh issue list --label code-architecture --state closed --limit 50 --json number,title,state,stateReason,closedAt,body > /tmp/gh-aw/agent/closed_arch.json
      gh issue list --label code-contracts --state open --limit 50 --json number,title,state,body > /tmp/gh-aw/agent/open_contracts.json
      gh pr list --state open --limit 100 --json files --jq '.[].files[].path' | sort -u > /tmp/gh-aw/agent/busy_pr_files.txt

  - name: Build structural fact sheet for one central type or module boundary
    env:
      MANUAL_MODE: ${{ github.event.inputs.mode }}
      MANUAL_TARGET: ${{ github.event.inputs.target }}
    run: |
      set -euo pipefail
      python3 - <<'PY' > /tmp/gh-aw/agent/factsheet.json
      import json, math, os, posixpath, re, subprocess, sys, time
      from collections import Counter, defaultdict
      from datetime import datetime, timezone

      def sh(*args):
        return subprocess.run(args, capture_output=True, text=True, check=False).stdout

      def read_text(p):
        try:
          return open(p, encoding="utf-8", errors="ignore").read()
        except Exception:
          return ""

      def load_json(p):
        try:
          return json.load(open(p))
        except Exception:
          return []

      manual_mode = (os.environ.get("MANUAL_MODE") or "").strip().lower()
      manual_target = (os.environ.get("MANUAL_TARGET") or "").strip()
      extra_exts = [e.strip().lstrip(".") for e in os.environ.get("CODE_ARCHITECTURE_EXTRA_EXTS", "").split(",") if e.strip()]
      state_path = "/tmp/gh-aw/cache-memory/code-architecture-state.json"

      default_exts = ["go", "ts", "tsx", "js", "jsx", "mjs", "cjs", "py", "rs", "java", "kt", "cs", "rb", "php", "c", "cc", "cpp", "h", "hpp", "swift"]
      all_exts = sorted(set(default_exts + extra_exts))
      CODE_EXT = re.compile(r"\.(" + "|".join(re.escape(e) for e in all_exts) + r")$", re.I)
      EXCLUDE_DIRS = re.compile(r"(^|/)(?:\.[^/]+|vendor|third_party|node_modules|dist|build|target|out|bin|obj|testdata|test_data|fixtures|migrations|docs|docs[-_]?site|website|public)/")
      TEST_RE = re.compile(r"(^|/)(tests?|spec|__tests__)/|[._](test|spec)\.|(^|/)test_|Tests?\.")

      all_files = [f for f in sh("git", "ls-files").splitlines() if f]
      src_files = []
      for f in all_files:
        if not CODE_EXT.search(f) or EXCLUDE_DIRS.search(f) or TEST_RE.search(f) or f.endswith((".pb.go", ".d.ts")):
          continue
        try:
          with open(f, "r", encoding="utf-8", errors="strict") as fh:
            head = "".join(fh.readline() for _ in range(5))
          if any(m in head for m in ("DO NOT EDIT", "@generated", "Code generated")):
            continue
        except Exception:
          continue
        src_files.append(f)

      if not src_files:
        print(json.dumps({"skip": True, "reason": "no recognized source files found"}))
        raise SystemExit(0)

      src_set = set(src_files)

      now, cooled, recent_items = time.time(), set(), []
      footer_re = re.compile(r"(?im)^\W*code-architecture\s+target\W*:?\s*`*([^\s`*]+)")
      parse_ts = lambda s: datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp() if s else 0

      for path, label, is_open in (
        ("/tmp/gh-aw/agent/open_arch.json", "code-architecture", True),
        ("/tmp/gh-aw/agent/closed_arch.json", "code-architecture", False),
        ("/tmp/gh-aw/agent/open_contracts.json", "code-contracts", True),
      ):
        for it in load_json(path):
          m = footer_re.search(it.get("body") or "")
          tgt = m.group(1).replace(r"\_", "_") if m else ""
          age = (now - parse_ts(it.get("closedAt"))) / 86400.0 if it.get("closedAt") else 0
          if is_open or age <= 90:
            recent_items.append({"label": label, "number": it.get("number"), "state": (it.get("state") or "").upper(), "title": it.get("title", ""), "target": tgt})
            if label == "code-architecture" and tgt:
              cooled.add(tgt)

      run_number = int(os.environ["GITHUB_RUN_NUMBER"])
      try:
        state = json.load(open(state_path))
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
      visited, completed_runs = state.get("visited", {}), state.get("completed_runs", 0)
      offset = run_number - 1 - state.get("last_run", 0)
      busy = {l.strip() for l in read_text("/tmp/gh-aw/agent/busy_pr_files.txt").splitlines() if l.strip()}

      # The shallow boundary has no parent on disk; don't count its tree as a mass addition.
      log_out = subprocess.run(
        ("git", "-c", "log.showRoot=false", "log", "--max-count=300", "--first-parent", "--no-renames", "--name-only", "--format=%x00%ct\t%an\t%h\t%s"),
        stdout=subprocess.PIPE, text=True, check=True,
      ).stdout
      window_days, history_times, commits_in_window = 180, [], 0
      commits_by_file, sampled_commits_list = defaultdict(list), []
      for block in log_out.split("\0")[1:]:
        lines = block.splitlines()
        timestamp, author, sha, subj = lines[0].split("\t", 3)
        ts = int(timestamp)
        history_times.append(ts)
        if ts < now - window_days * 86400:
          continue
        commits_in_window += 1
        if "[bot]" in author.lower():
          continue
        touched = [p for p in lines[1:] if p in src_set]
        if 0 < len(touched) <= 40:
          rec = {"sha": sha, "files_touched": len(touched), "source_files": touched, "subject": subj[:90]}
          sampled_commits_list.append(rec)
          for p in touched:
            commits_by_file[p].append(rec)

      history_sample = {
        "window_days": window_days,
        "sampled_commits": len(history_times),
        "commits_in_window": commits_in_window,
        "oldest_sampled_commit_at": datetime.fromtimestamp(min(history_times), timezone.utc).isoformat(),
        "newest_sampled_commit_at": datetime.fromtimestamp(max(history_times), timezone.utc).isoformat(),
      }

      # Type fact sheet.
      def parse_type_decls():
        cands = []
        for f in src_files:
          lines = read_text(f).splitlines()
          for idx, line in enumerate(lines):
            m_go = re.match(r"^type\s+([A-Z]\w*)\s+struct\s*\{", line)
            m_ts = re.match(r"^(?:export\s+)?(?:abstract\s+)?(?:class|interface)\s+([A-Z]\w*)\b.*\{", line)
            m_py = re.match(r"^class\s+([A-Z]\w*)\b.*:", line)
            m = m_go or m_ts or m_py
            if not m:
              continue
            name, fields = m.group(1), []
            if m_py:
              for b in lines[idx + 1:idx + 120]:
                if b and not b[0].isspace():
                  break
                fm = re.match(r"^\s+self\.([A-Za-z_]\w*)\s*=|^\s+([A-Za-z_]\w*)\s*:", b)
                if fm:
                  fields.append(fm.group(1) or fm.group(2))
            else:
              depth = line.count("{") - line.count("}")
              for b in lines[idx + 1:idx + 350]:
                if depth <= 0:
                  break
                if depth == 1:
                  s = b.strip()
                  if s and not s.startswith(("//", "/*", "*", "}", "func ", "function ", "constructor", "public ", "private ", "protected ", "async ", "get ", "set ")):
                    fm = re.match(r"^(?:readonly\s+)?([A-Za-z_]\w*)\??\s*(?:[:=]|[A-Za-z0-9_*\[\]<>])", s)
                    if fm and fm.group(1) not in ("return", "if", "for", "switch", "case", "type"):
                      fields.append(fm.group(1))
                depth += b.count("{") - b.count("}")
            fields = list(dict.fromkeys(fields))
            if len(fields) >= 6:
              cands.append({"name": name, "path": f, "line": idx + 1, "fields": fields})
        return cands

      def build_type_factsheet(cand):
        name, def_path, fields = cand["name"], cand["path"], cand["fields"]
        ref_files = [p for p in sh("git", "grep", "-l", "-w", name).splitlines() if p in src_set]
        bind_re = re.compile(rf"\b([a-z][A-Za-z0-9_]*)\s+(?:\*?{re.escape(name)}|:\s*(?:Readonly<)?{re.escape(name)})\b")
        var_counts, file_texts = Counter(), {}
        for p in ref_files:
          txt = read_text(p)
          if not txt:
            continue
          file_texts[p] = txt
          for vm in bind_re.finditer(txt):
            if vm.group(1) != "_":
              var_counts[vm.group(1)] += 1
        bound_vars = [v for v, c in var_counts.most_common(12) if c >= 3 and (len(v) > 1 or c >= 10)] or [v for v, _ in var_counts.most_common(4)]
        var_pat = "|".join(re.escape(v) for v in bound_vars) if bound_vars else "self|this"

        field_readers, field_writers, field_lazy, field_reparsed = defaultdict(set), defaultdict(set), defaultdict(set), defaultdict(set)
        for fn in fields:
          ef = re.escape(fn)
          acc_re = re.compile(rf"\b(?:{var_pat})\.{ef}\b")
          write_re = re.compile(rf"\b(?:{var_pat})\.{ef}\s*(?:\[[^\]]+\])?\s*(?:=[^=]|\+=|-=)|\bappend\(\s*(?:{var_pat})\.{ef}\b|\b(?:{var_pat})\.{ef}\.(?:push|set|delete|add)\(")
          lazy_re = re.compile(rf"(?:{var_pat})\.{ef}\s*==\s*(?:nil|null|undefined)")
          reparse_re = re.compile(rf"(?:parse|Parse|Unmarshal|New\w*Parser)\w*\([^)]{{0,1000}}?{acc_re.pattern}")
          for p, txt in file_texts.items():
            if p != def_path and acc_re.search(txt):
              field_readers[fn].add(p)
              if write_re.search(txt):
                field_writers[fn].add(p)
                if lazy_re.search(txt):
                  field_lazy[fn].add(p)
              if reparse_re.search(txt):
                field_reparsed[fn].add(p)

        multi_writer_fields = sorted(
          ({"field": fn, "writer_files_count": len(field_writers[fn]), "reader_files_count": len(field_readers[fn]),
            "lazy_init_files": sorted(field_lazy[fn])[:5], "writer_files_sample": sorted(field_writers[fn])[:8]}
           for fn in fields if len(field_writers[fn]) >= 2),
          key=lambda x: (-x["writer_files_count"], -x["reader_files_count"], x["field"]),
        )[:25]
        wide_read_fields = sorted(
          ({"field": fn, "reader_files_count": len(field_readers[fn]), "writer_files_count": len(field_writers[fn])}
           for fn in fields if len(field_readers[fn]) >= 6),
          key=lambda x: (-x["reader_files_count"], x["field"]),
        )[:20]
        reparsed_fields = [{"field": fn, "files": sorted(field_reparsed[fn])[:6]} for fn in fields if field_reparsed[fn]][:10]

        method_total, method_unused_recv, narrow_methods_sample = 0, 0, []
        method_re = re.compile(rf"^func\s+\(([A-Za-z_]\w*)\s+\*?{re.escape(name)}\)\s+([A-Za-z_]\w*)\(")
        for p, txt in file_texts.items():
          lines = txt.splitlines()
          for i, l in enumerate(lines):
            mm = method_re.match(l)
            if not mm:
              continue
            method_total += 1
            recv, mname, body, depth, opened = mm.group(1), mm.group(2), [], 0, False
            for bl in lines[i:i + 151]:
              if not opened:
                brace = bl.find("{")
                if brace == -1:
                  continue
                opened, bl = True, bl[brace + 1:]
                depth = 1 + bl.count("{") - bl.count("}")
              else:
                depth += bl.count("{") - bl.count("}")
              body.append(bl)
              if depth <= 0:
                break
            if opened and not re.search(rf"\b{re.escape(recv)}\b", "\n".join(body)):
              method_unused_recv += 1
              if len(narrow_methods_sample) < 10:
                narrow_methods_sample.append(f"{p}:{i + 1} {mname} (receiver unused)")

        clusters = []
        for fn in sorted((fn for fn in fields if len(field_readers[fn]) >= 2), key=lambda x: -len(field_readers[x])):
          rset = field_readers[fn]
          for cl in clusters:
            if len(rset & cl["files"]) / len(rset | cl["files"]) >= 0.35:
              cl["fields"].append(fn)
              cl["files"] |= rset
              break
          else:
            if len(clusters) < 12:
              clusters.append({"fields": [fn], "files": set(rset)})
        disjoint_clusters = [
          {"fields": cl["fields"][:8], "field_count": len(cl["fields"]), "reader_file_count": len(cl["files"]), "sample_files": sorted(cl["files"])[:4]}
          for cl in clusters if len(cl["fields"]) >= 2
        ][:8]

        def_commits = commits_by_file.get(def_path, [])
        avg_blast = round(sum(c["files_touched"] for c in def_commits) / len(def_commits), 1) if def_commits else 0
        return {
          "skip": False, "mode": "type", "target_key": f"{name}@{def_path}", "type_name": name,
          "definition": f"{def_path}:{cand['line']}", "field_count": len(fields),
          "referencing_src_files": len(ref_files), "referencing_dirs": sorted({os.path.dirname(p) for p in ref_files})[:15],
          "bound_variable_names": bound_vars,
          "methods_summary": {"total_methods": method_total, "methods_not_referencing_receiver": method_unused_recv, "sample_unused_receiver_methods": narrow_methods_sample},
          "multi_writer_fields": multi_writer_fields, "widely_read_fields": wide_read_fields,
          "potentially_reparsed_fields": reparsed_fields, "reader_file_clusters": disjoint_clusters,
          "recent_definition_commits": {"count_in_sample": len(def_commits), "avg_src_files_per_commit": avg_blast, "samples": def_commits[:8]},
          "active_pr_files_overlapping": sorted(p for p in ref_files if p in busy)[:15],
          "recent_items": recent_items,
        }

      # Boundary fact sheet.
      def count_cjs_exports(txt):
        m = re.search(r"module\.exports\s*=\s*\{", txt)
        if not m:
          return 1 if re.search(r"^module\.exports\s*=\s*[A-Za-z_]\w*\b", txt, re.M) else 0
        s, i, n = txt[m.end():], 0, len(txt) - m.end()
        depth, quote, top = 1, "", []
        while i < n and depth > 0:
          ch = s[i]
          if quote:
            if ch == "\\":
              i += 1
            elif ch == quote:
              quote = ""
          elif s[i:i + 2] == "//":
            i = s.find("\n", i)
            if i == -1:
              break
          elif s[i:i + 2] == "/*":
            end = s.find("*/", i + 2)
            if end == -1:
              break
            i = end + 1
          elif ch in ("'", '"', "`"):
            quote = ch
          elif ch in "{[(":
            depth += 1
          elif ch in "}])":
            depth -= 1
          elif depth == 1:
            top.append(ch)
          i += 1
        return sum(1 for item in "".join(top).split(",") if re.match(r"^\s*['\"]?[A-Za-z_]\w*", item))

      def build_boundary_factsheet(target_dir):
        dir_files = sorted(f for f in src_files if os.path.dirname(f) == target_dir)
        dir_set = set(dir_files)
        exported, total_loc = 0, 0
        go_exp_re = re.compile(r"^(?:func|type)\s+[A-Z]\w*\b")
        ts_exp_re = re.compile(r"^export\s+(?:default\s+)?(?:(?:async\s+)?function|class|const|type|interface)\s+[A-Za-z_]\w*\b")
        cjs_prop_re = re.compile(r"^(?:module\.)?exports\.[A-Za-z_]\w*\s*=")
        for f in dir_files:
          txt = read_text(f)
          if not txt:
            continue
          lines = txt.splitlines()
          total_loc += len(lines)
          exported += sum(1 for l in lines if go_exp_re.match(l) or ts_exp_re.match(l) or cjs_prop_re.match(l))
          exported += count_cjs_exports(txt)

        prefix_groups, file_prefix = defaultdict(list), {}
        for f in dir_files:
          stem = re.sub(r"\.[^.]+$", "", os.path.basename(f))
          tok = re.split(r"[_.-]|(?<=[a-z])(?=[A-Z])", stem)[0].lower() or stem.lower()
          prefix_groups[tok].append(f)
          file_prefix[f] = tok
        largest_groups = sorted(
          ({"prefix": k, "file_count": len(fs), "sample_files": fs[:4]} for k, fs in prefix_groups.items()),
          key=lambda x: (-x["file_count"], x["prefix"]),
        )[:15]

        ext_importers = set()
        if target_dir:
          ext_importers = {p for p in sh("git", "grep", "-l", target_dir).splitlines() if p in src_set and os.path.dirname(p) != target_dir}
          rel_re = re.compile(r"""(?:from\s+|require\s*\(\s*)['"](\.\.?/[^'"]+)['"]""")
          for line in sh("git", "grep", "-E", r"(from[[:space:]]+|require[[:space:]]*\([[:space:]]*)['\"]\.\.?/").splitlines():
            path, _, rest = line.partition(":")
            if path not in src_set or os.path.dirname(path) == target_dir or path in ext_importers:
              continue
            pdir = posixpath.dirname(path)
            for m in rel_re.finditer(rest):
              resolved = posixpath.normpath(posixpath.join(pdir, m.group(1)))
              if resolved == target_dir or resolved.startswith(target_dir + "/"):
                ext_importers.add(path)
                break
        ext_importer_dirs = Counter(os.path.dirname(p) for p in ext_importers)

        most_changed = sorted(
          (
            {"path": f, "commits": len(commits_by_file[f]),
            "avg_src_files_per_commit": round(sum(c["files_touched"] for c in commits_by_file[f]) / len(commits_by_file[f]), 1)}
            for f in dir_files if commits_by_file.get(f)
          ),
          key=lambda x: (-x["commits"], -x["avg_src_files_per_commit"], x["path"]),
        )[:10]

        co_counts, co_samples, multi_commits = Counter(), defaultdict(list), []
        for c in sampled_commits_list:
          in_dir = [p for p in c["source_files"] if p in dir_set]
          if not in_dir:
            continue
          if 4 <= len(in_dir) <= 15:
            multi_commits.append({"sha": c["sha"], "dir_files_touched": len(in_dir), "total_src_files": c["files_touched"], "subject": c["subject"], "dir_files": in_dir[:10]})
          sample = f"{c['sha']} {c['subject']}".strip()
          for a in in_dir:
            for b in c["source_files"]:
              if b in dir_set:
                if a >= b or file_prefix[a] == file_prefix[b]:
                  continue
                pair = (a, b)
              else:
                pair = (a, b) if a < b else (b, a)
              co_counts[pair] += 1
              if len(co_samples[pair]) < 3:
                co_samples[pair].append(sample)

        top_cochanged = [
          {"files": [a, b], "shared_commits": cnt, "sample_commits": co_samples[(a, b)]}
          for (a, b), cnt in sorted(co_counts.items(), key=lambda kv: (-kv[1], kv[0])) if cnt >= 2
        ][:10]
        multi_commits.sort(key=lambda c: (-c["dir_files_touched"], -c["total_src_files"], c["sha"]))

        return {
          "skip": False, "mode": "boundary", "target_key": f"dir:{target_dir}", "directory": target_dir,
          "non_test_file_count": len(dir_files), "approx_loc": total_loc,
          "exported_top_level_declarations": exported,
          "external_importer_dirs": [{"dir": d, "files": c} for d, c in ext_importer_dirs.most_common(12)],
          "largest_filename_prefix_groups": largest_groups,
          "most_changed_files": most_changed,
          "top_cochanged_pairs": top_cochanged,
          "multi_file_commits_sample": multi_commits[:6],
          "recent_items": recent_items,
        }

      def select_type():
        cands = parse_type_decls()
        if manual_target:
          matches = [c for c in cands if c["name"].lower() == manual_target.lower() or manual_target in c["path"]]
          if matches:
            chosen = sorted(matches, key=lambda c: -len(c["fields"]))[0]
            return build_type_factsheet(chosen)
        else:
          scored = []
          for c in cands:
            key = f"{c['name']}@{c['path']}"
            if key in cooled or c["path"] in busy:
              continue
            last_vis = visited.get(key, 0)
            if last_vis and (now - last_vis) < 90 * 86400:
              continue
            act = len(commits_by_file.get(c["path"], []))
            score = math.log(len(c["fields"]) + 1) * (1 + act)
            scored.append((last_vis > 0, -score, key, c))
          if scored:
            # Skip local DTOs with references in fewer than five files.
            pre = sorted(scored, key=lambda x: x[1])[:25]
            weighted = []
            for _, neg_base, key, c in pre:
              refs = [p for p in sh("git", "grep", "-l", "-w", c["name"]).splitlines() if p in src_set]
              if len(refs) < 5:
                continue
              weighted.append((visited.get(key, 0), -(len(refs) * (-neg_base)), key, c))
            if weighted:
              chosen_tuple = sorted(weighted, key=lambda x: (x[0], x[1]))[offset % len(weighted)]
              return build_type_factsheet(chosen_tuple[3])

      def select_boundary():
        dir_counts = Counter(os.path.dirname(f) for f in src_files)
        if manual_target:
          target_dir = manual_target.strip("/")
          if dir_counts.get(target_dir, 0) > 0:
            return build_boundary_factsheet(target_dir)
        else:
          top_dirs = [d for d, cnt in dir_counts.most_common(10) if cnt >= 10 and f"dir:{d}" not in cooled and (now - visited.get(f"dir:{d}", 0)) >= 90 * 86400]
          if top_dirs:
            d = sorted(top_dirs, key=lambda x: (visited.get(f"dir:{x}", 0), -dir_counts[x]))[offset % len(top_dirs)]
            return build_boundary_factsheet(d)

      # A skipped run cannot advance the saved counter. Try the other pool before skipping.
      automatic = manual_mode not in ("type", "boundary")
      boundary = completed_runs % 3 == 2 if automatic else manual_mode == "boundary"
      output = select_boundary() if boundary else select_type()
      if not output and automatic and not manual_target:
        output = select_type() if boundary else select_boundary()

      if not output:
        print(json.dumps({"skip": True, "reason": "no eligible central type or module boundary outside 90-day cooldown", "history_sample": history_sample}))
        raise SystemExit(0)

      visited[output["target_key"]] = int(now)
      state["last_run"] = run_number
      state["completed_runs"] = completed_runs + 1
      state["visited"] = visited
      json.dump(state, open(state_path, "w"))
      output["history_sample"] = history_sample
      print(json.dumps(output, indent=2))
      PY
      cat /tmp/gh-aw/agent/factsheet.json
---

# Code Architecture Review

You are conducting a focused, read-only **structural design and architecture review** of one central type or module boundary in this repository. (Localized point bugs and pairwise contract mismatches belong to `code-contracts`; do **not** file standalone point bugs here.)

## Step 1: Load the Structural Fact Sheet & Check Existing Items

Read `/tmp/gh-aw/agent/factsheet.json`.

- If `"skip": true`, call `noop` with the skip reason and stop immediately.
- Read `recent_items` first so you **never duplicate an open or recently closed architectural or contract issue**.
- Treat structural counts as **leads, not final proof**. Verify relationships, ownership, and lifecycle in current source and callers.
- For historical cost, use the sampled commit subjects and files in `recent_definition_commits.samples` (type mode) or `most_changed_files`, `top_cochanged_pairs`, and `multi_file_commits_sample` (boundary mode), plus local Git metadata (`git log --no-patch`). The checkout is partial. Do not fetch or request historical diffs. Co-changes alone do not prove causation. Missing older blobs are not a reason to call `report_incomplete`; use `noop` if the evidence falls short.
- **Investigation budget:** Around ~30 tool calls, commit to your single strongest structural candidate (or `noop`) and use remaining calls only to verify it and check counter-evidence. Never file a speculative essay to justify effort spent.

## Step 2: Evaluate Structural Health From Core Design Principles

Reason from timeless software-architecture principles rather than hunting a fixed checklist of patterns. Ask what structural flaw, if fixed, would meaningfully reduce cognitive load, coupling, or future change cost:

- **Information Hiding & Encapsulation:** Does this type or module hide its internal representation and invariants behind a clear, narrow surface? Or must outside callers know internal storage formats, reach into mutable internals, or maintain invariants that belong to the owner?
- **State Ownership & Lifetimes:** Does mutable state have a clear owner and well-defined lifecycle (immutable options vs. long-lived services vs. batch accumulators vs. per-operation state)? Or do independent stages and callers mutate shared state across phases, rely on repeated manual resets, or mix incompatible lifecycles in one structure?
- **Low Coupling & Narrow Dependencies:** Are consumers forced to import, construct, or depend on far more than they actually use? Does a single conceptual change ripple across unrelated subsystems because dependencies point the wrong way or pass through an overly wide hub?
- **Cohesion & Clean Abstractions:** Does this boundary represent one coherent domain concept with one clear representation? Or does it blend unrelated responsibilities, carry competing representations of the same concept, or lack an abstraction where many call sites repeat the same structural dispatch?

## Step 3: Apply the Structural Evidence Bar (Emit At Most ONE Issue, or `noop`)

**`noop` is a normal, successful outcome.** A large type or busy package is *not* a finding by itself.

To file an issue, **verify all four elements using current source and the available history from Step 1** (if any element is missing, emit `noop`):

1. **Verified structural relationship:** Verify the owner and concrete independent witnesses in current source (reproducible counts/commands showing how callers, writers, or layers actually interact).
2. **Present cost already paid:** Show concrete evidence that this structure is actively hurting the codebase today (for example: recent focused commits forced to edit many files, multiple callers repeating the same initialization/reset protocol, tests forced to construct unrelated dependencies, or post-initialization mutations creating order-dependent stages).
3. **Clear target boundary & concrete first step:** Name the cleaner boundary/owner and quantify what shrinks (e.g. `writers 7 -> 1`, `external surface 450 -> 180`, `disjoint subsystem extracted`). Give a **concrete, behavior-preserving first PR** (touching <=10 files where possible, or explicitly note when a larger staged plan is needed while still giving a standalone PR #1) plus a native unit test or lint check that keeps the boundary from regressing.
4. **Checked falsifier:** Explicitly verify why this is *not* an intentional data-transfer object, composition root, cohesive state machine, or already-enforced lifecycle.

Write for a maintainer who does not have the files open: keep the top summary high-level and easy to scan, then back it up with short verbatim code excerpts from current source so the reader can see the boundary flaw immediately. Name the relevant **design principle(s) by name** (never by number) and avoid brittle line numbers. Every issue MUST follow this layered structure:
- **Summary:** Name the relevant design principle(s) (for example, `State Ownership & Lifetimes`) followed by a 2-sentence plain-English summary of the structural flaw and its present cost.
- **What happens today:** A short before/after scenario (a real caller sequence, lifecycle interaction, or recent multi-file change), followed by **2 short verbatim code excerpts (about 4 to 10 lines each)** from current source showing the shared state or duplicated boundary and a concrete caller or test workaround, each headed by its repository-relative file path and symbol name. Show only existing code that illustrates the flaw; do not paste full files or proposed implementation patches.
- **Scope & evidence:** Affected components or repository-relative file paths and verified counts in a compact table or short bullets (tuck lists of more than 4 files into a collapsible `<details>` block).
- **Proposed first PR:** The target boundary, what shrinks, a concrete behavior-preserving first PR (optionally a 2 to 3 line call-site sketch), and the enforcing unit test or lint check.
- A visible footer line at the bottom: plain text `Code-architecture target:` followed by the target key in a single inline code span.

Keep prose concise (under ~500 words plus one compact evidence table and the 2 short verbatim code excerpts). Verify falsifiers before filing, but do not print checklist boilerplate (such as "this is not merely a DTO") or cite unrelated commits just to note they are non-causal; mention a caveat only when a human reviewer would genuinely question it.

### Strictly Banned Outputs (Emit `noop` Instead)
- Standalone point bugs or edge-case disagreements (those belong in `code-contracts`).
- Vague "this class/package is too big" essays backed only by field counts, file counts, or line counts without present cost and a concrete first step.
- Speculative interfaces with a single implementation and no demonstrated decoupling or testability payoff.
- Shallow wrapper layers that leave callers with the same obligations.
- Duplicating any open or recent item in `recent_items`.
