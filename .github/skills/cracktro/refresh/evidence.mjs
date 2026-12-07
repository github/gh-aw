#!/usr/bin/env node
// Check, re-pin or mine every Show evidence excerpt bundled in deck.js (slide `evidence: {...}` fields and
// `CracktroDeck.evidence({...})` calls) against its public source. Run from the repo root:
//   node .github/skills/cracktro/refresh/evidence.mjs               check: JSON report, exit 1 on drift
//   node .github/skills/cracktro/refresh/evidence.mjs repin [ref]   re-pin at ref (default origin/main)
//   node .github/skills/cracktro/refresh/evidence.mjs mine [--apply] [--slide TEXT] [--kinds issue,pull,...] [--skip HREF|ID,...] [--runs N]
// repin finds each excerpt verbatim at the new commit, then rewrites only `first`, `mark` and `href` in
// the layout's deck.js (`.github/cracktro.md` `deck`) and the matching permalinks in docs/tests/talk.spec.ts
// when that file exists. An excerpt whose lines changed upstream is reported as "stale" and keeps its old pin:
// edit its `lines` (and `mark`) by hand, then repin again. Excerpts may come from several repositories; each
// resolves `ref` in its own repository (`origin/<branch>` becomes `<branch>` for other repositories).
// Sources come from local git objects (`git fetch origin` first), else `gh api` raw contents. No secrets.
// A generated-item excerpt (`issue`, `pull`, `comment`, `review`, `discussion`) quotes the body of the item a
// workflow posted (`gh api`); the item has no commit pin, so repin only re-locates its lines, then re-pins its
// nested `source` workflow excerpt like a file excerpt.
// mine (outcomes.mjs, refresh/evidence.md "Mine outcomes") looks, per workflow-backed file excerpt, for a
// generated item that led to an outcome (execution evidence of the last --runs runs via `gh aw logs --adoption`,
// default 10, 0 to skip; then the workflow_id marker search) and reports the best one; --apply turns the excerpt into that item,
// keeping the old file excerpt as its `source`, and adds the item link to talk.spec.ts. Each slide gets the best
// candidate not already shown on another slide and not listed in --skip (items, or workflow ids whose slides keep
// their file excerpt, rejected on review).
import { execFile } from "node:child_process";
import { existsSync } from "node:fs";
import { readFile, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";
import { pathToFileURL } from "node:url";
import { loadLayout } from "../build/layout.js";
import { repo as currentRepo, repoRoot } from "./repo.mjs";

const sh = promisify(execFile);
const ROOT = pathToFileURL(`${repoRoot()}/`);
const deckPath = () => {
  try {
    return pathToFileURL(join(loadLayout().deck, "deck.js"));
  } catch {
    return new URL("docs/public/cracktro/deck.js", ROOT);
  }
};
const DECK = deckPath();
const SPEC = new URL("docs/tests/talk.spec.ts", ROOT);
const PIN = /^https:\/\/github\.com\/([\w.-]+)\/([\w.-]+)\/blob\/([0-9a-f]{40})\/([^#?\s]+)\?plain=1#L(\d+)(?:-L(\d+))?$/;
const GH = String.raw`^https:\/\/github\.com\/([\w.-]+)\/([\w.-]+)\/`;
// Generated-item kinds: href pattern (owner, repo, number, optional comment id); keep in step with runtime.js EVIDENCE_ITEM.
const ITEM = {
  issue: new RegExp(`${GH}issues\\/(\\d+)()$`),
  pull: new RegExp(`${GH}pull\\/(\\d+)()$`),
  comment: new RegExp(`${GH}(?:issues|pull)\\/(\\d+)#issuecomment-(\\d+)$`),
  review: new RegExp(`${GH}pull\\/(\\d+)#discussion_r(\\d+)$`),
  discussion: new RegExp(`${GH}discussions\\/(\\d+)(?:#discussioncomment-(\\d+))?$`),
};

// Returns [start, end) of the object literal whose "{" is at `open`, skipping strings and comments.
const literalEnd = (src, open) => {
  let depth = 0;
  for (let i = open; i < src.length; i++) {
    const c = src[i];
    if (c === '"' || c === "'" || c === "`") {
      for (i++; i < src.length && src[i] !== c; i++) if (src[i] === "\\") i++;
    } else if (c === "/" && src[i + 1] === "/") i = src.indexOf("\n", i);
    else if (c === "/" && src[i + 1] === "*") i = src.indexOf("*/", i) + 1;
    else if (c === "{") depth++;
    else if (c === "}" && --depth === 0) return i + 1;
  }
  throw new Error(`unterminated evidence literal at offset ${open}`);
};

// The nested `source: {...}` literal of a generated-item config, as [start, end) offsets into its text.
const sourceRange = text => {
  const m = /\bsource:\s*\{/.exec(text);
  if (!m) return null;
  const start = m.index + m[0].length - 1;
  return [start, literalEnd(text, start)];
};

const filePin = (cfg, title) => {
  const pin = PIN.exec(cfg.href || "");
  if (!pin) throw new Error(`"${title}": href is not a pinned ?plain=1 blob permalink: ${cfg.href}`);
  const [, owner, repo, sha, path] = pin;
  return { owner, repo, sha, path };
};

const findConfigs = src => {
  const out = [];
  for (const m of src.matchAll(/(?:\bevidence:\s*|CracktroDeck\.evidence\(\s*)\{/g)) {
    const start = m.index + m[0].length - 1,
      end = literalEnd(src, start),
      text = src.slice(start, end);
    const cfg = Function(`"use strict"; return (${text});`)();
    const line = src.slice(0, start).split("\n").length,
      call = m[0].startsWith("CracktroDeck");
    if (ITEM[cfg.kind]) {
      const it = ITEM[cfg.kind].exec(cfg.href || "");
      if (!it) throw new Error(`"${cfg.title}": href is not a ${cfg.kind} link: ${cfg.href}`);
      const [, owner, repo, number, id] = it;
      const source = cfg.source && { ...filePin(cfg.source, `${cfg.title} source`), range: sourceRange(text) };
      out.push({ start, end, text, cfg, owner, repo, number, id: id || "", item: cfg.kind, source, line, call });
      continue;
    }
    out.push({ start, end, text, cfg, ...filePin(cfg, cfg.title), line, call });
  }
  return out;
};

const cache = new Map();
const source = async (owner, repo, sha, path) => {
  const key = `${owner}/${repo}@${sha}:${path}`;
  if (!cache.has(key)) {
    let text;
    try {
      text = (await sh("git", ["cat-file", "-p", `${sha}:${path}`], { cwd: ROOT, maxBuffer: 1 << 26 })).stdout;
    } catch {
      try {
        text = (await sh("gh", ["api", "-H", "Accept: application/vnd.github.raw", `repos/${owner}/${repo}/contents/${path}?ref=${sha}`], { maxBuffer: 1 << 26 })).stdout;
      } catch {
        text = null; // the file does not exist at that commit
      }
    }
    cache.set(key, text === null ? null : text.replace(/\r\n/g, "\n").split("\n"));
  }
  return cache.get(key);
};

const gh = async args => (await sh("gh", args, { maxBuffer: 1 << 26 })).stdout;
const DISCUSSION = `query($owner: String!, $name: String!, $n: Int!, $after: String) { repository(owner: $owner, name: $name) { discussion(number: $n) {
  body comments(first: 50, after: $after) { pageInfo { hasNextPage endCursor } nodes { databaseId body replies(first: 50) { nodes { databaseId body } } } } } } }`;
const discussionBody = async (owner, repo, number, id) => {
  for (let after = null; ;) {
    const vars = ["-F", `n=${number}`, "-f", `owner=${owner}`, "-f", `name=${repo}`, ...(after ? ["-f", `after=${after}`] : [])];
    const d = JSON.parse(await gh(["api", "graphql", "-f", `query=${DISCUSSION}`, ...vars])).data.repository.discussion;
    if (!id) return d.body;
    for (const c of d.comments.nodes) for (const x of [c, ...c.replies.nodes]) if (String(x.databaseId) === id) return x.body;
    if (!d.comments.pageInfo.hasNextPage) return null;
    after = d.comments.pageInfo.endCursor;
  }
};
// Body lines of a generated item (CRLF normalised, one trailing newline dropped); null when missing or unreadable.
const itemBody = async ({ item, owner, repo, number, id }) => {
  const key = `${item}:${owner}/${repo}#${number}:${id}`;
  if (!cache.has(key)) {
    let text;
    try {
      const r = `repos/${owner}/${repo}`;
      if (item === "discussion") text = await discussionBody(owner, repo, number, id);
      else text = await gh(["api", item === "comment" ? `${r}/issues/comments/${id}` : item === "review" ? `${r}/pulls/comments/${id}` : `${r}/issues/${number}`, "--jq", ".body"]);
      text = text?.replace(/\r\n/g, "\n").replace(/\n$/, "") ?? null;
    } catch {
      text = null;
    }
    cache.set(key, text === null ? null : text.split("\n"));
  }
  return cache.get(key);
};

const source_ = ({ owner, repo, sha, path }) => source(owner, repo, sha, path);

const shas = new Map();
const resolve = async (slug, ref) => {
  const key = `${slug}@${ref}`;
  if (!shas.has(key)) {
    let sha = "";
    if (slug.toLowerCase() === currentRepo().toLowerCase()) {
      try {
        sha = (await sh("git", ["rev-parse", "--verify", `${ref}^{commit}`], { cwd: ROOT })).stdout.trim();
      } catch {}
    }
    if (!sha) sha = (await sh("gh", ["api", `repos/${slug}/commits/${ref.replace(/^origin\//, "")}`, "--jq", ".sha"])).stdout.trim();
    if (!/^[0-9a-f]{40}$/.test(sha)) throw new Error(`could not resolve ${ref} in ${slug} to a full commit SHA`);
    shas.set(key, sha);
  }
  return shas.get(key);
};

const args = process.argv.slice(2),
  mode = args[0] || "check",
  ref = mode === "repin" ? args[1] || "origin/main" : "origin/main",
  opt = name => {
    const i = args.indexOf(name);
    return i < 0 ? undefined : args[i + 1];
  };
if (!["check", "repin", "mine"].includes(mode)) {
  console.error("usage: evidence.mjs [check | repin [ref] | mine [--apply] [--slide TEXT] [--kinds issue,pull,comment,review,discussion] [--skip HREF|WORKFLOW_ID,...] [--runs N]]");
  process.exit(2);
}
let deck = await readFile(DECK, "utf8");
const configs = findConfigs(deck);
const report = [];
const hasSpec = existsSync(SPEC);
let spec = hasSpec ? await readFile(SPEC, "utf8") : "";

const drift = (lines, first, src, what) => (!src ? [`${what} missing`] : lines.flatMap((l, i) => (l === src[first - 1 + i] ? [] : [`L${first + i}: deck ${JSON.stringify(l)} != source ${JSON.stringify(src[first - 1 + i] ?? null)}`])));
// 1-based start of `lines` in `src` nearest `near`, or 0.
const locate = (lines, src, near) => {
  let best = 0;
  if (src) for (let i = 0; i + lines.length <= src.length; i++) if (lines.every((l, k) => src[i + k] === l) && (!best || Math.abs(i + 1 - near) < Math.abs(best - near))) best = i + 1;
  return best;
};
// Rewrites the first `first:`, `mark:` and (when given) `href:` of an evidence literal.
const rewrite = (text, cfg, first, href) => {
  const shift = first - cfg.first;
  let out = text.replace(/(\bfirst:\s*)\d+/, `$1${first}`);
  if (href) out = out.replace(/(\bhref:\s*)(["'])[^"']*\2/, `$1"${href}"`);
  if (cfg.mark) out = out.replace(/(\bmark:\s*)\[[^\]]*\]/, `$1[${cfg.mark.map(x => x + shift).join(", ")}]`);
  return out;
};

if (mode === "check") {
  for (const c of configs) {
    const { cfg, path, item, source, line } = c;
    const d = item ? drift(cfg.lines, cfg.first, await itemBody(c), cfg.kind) : drift(cfg.lines, cfg.first, await source_(c), "file at pin");
    if (path && cfg.file && cfg.file !== path) d.push(`file "${cfg.file}" != href path "${path}"`);
    if (source) {
      d.push(...drift(cfg.source.lines, cfg.source.first, await source_(source), "source file at pin").map(x => `source ${x}`));
      if (cfg.source.file && cfg.source.file !== source.path) d.push(`source file "${cfg.source.file}" != href path "${source.path}"`);
    }
    report.push({ deckLine: line, title: cfg.title, href: cfg.href, status: d.length ? "drift" : "ok", ...(d.length && { drift: d }) });
  }
} else if (mode === "repin") {
  // Re-pins a file excerpt at `ref`; returns { text, href, status } or null when its lines are gone.
  const repinFile = async (text, cfg, pin) => {
    const sha = await resolve(`${pin.owner}/${pin.repo}`, ref);
    const src = await source(pin.owner, pin.repo, sha, pin.path),
      first = locate(cfg.lines, src, cfg.first);
    if (!first) return { status: src ? "stale" : "missing", note: `excerpt not found verbatim in ${pin.path} at ${sha.slice(0, 7)}; old pin kept` };
    const href = `https://github.com/${pin.owner}/${pin.repo}/blob/${sha}/${pin.path}?plain=1#L${first}-L${first + cfg.lines.length - 1}`;
    return { text: rewrite(text, cfg, first, href), href, shift: first - cfg.first };
  };
  // Rewrite from the end so earlier offsets stay valid.
  for (const c of [...configs].reverse()) {
    const { cfg, item, source, number } = c;
    let text = c.text,
      status = "unchanged",
      note;
    if (item) {
      // Mask the nested source so the outer rewrite cannot touch its fields, then re-pin the source on its own.
      const [s0, s1] = source ? source.range : [text.length, text.length],
        inner = text.slice(s0, s1);
      const first = locate(cfg.lines, await itemBody(c), cfg.first);
      let outer = text.slice(0, s0) + "\u0000" + text.slice(s1);
      if (first) outer = rewrite(outer, cfg, first);
      else ((status = "stale"), (note = `excerpt not found verbatim in ${cfg.kind} #${number}; old lines kept`));
      if (first && first !== cfg.first) status = "repinned";
      let newInner = inner;
      if (source) {
        const r = await repinFile(inner, cfg.source, source);
        if (r.text) {
          newInner = r.text;
          if (r.href !== cfg.source.href) {
            spec = spec.replaceAll(cfg.source.href, r.href);
            if (status === "unchanged") status = "repinned";
          }
        } else ((status = r.status), (note = `source ${r.note}`));
      }
      text = outer.replace("\u0000", () => newInner);
    } else {
      const r = await repinFile(text, cfg, c);
      if (!r.text) {
        report.unshift({ deckLine: c.line, title: cfg.title, status: r.status, note: r.note });
        continue;
      }
      text = r.text;
      spec = spec.replaceAll(cfg.href, r.href);
      if (r.href !== cfg.href || r.shift) status = "repinned";
    }
    deck = deck.slice(0, c.start) + text + deck.slice(c.end);
    report.unshift({ deckLine: c.line, title: cfg.title, status, href: cfg.href, ...(note && { note }) });
  }
  await writeFile(DECK, deck);
  if (hasSpec) await writeFile(SPEC, spec);
} else {
  const { mine } = await import("./outcomes.mjs");
  const apply = args.includes("--apply"),
    slide = opt("--slide"),
    kinds = opt("--kinds")?.split(","),
    skip = new Set(opt("--skip")?.split(",") || []),
    runs = Number(opt("--runs") ?? 10),
    used = new Set(configs.filter(c => c.item).flatMap(c => [c.cfg.href, c.cfg.lines.join("\n")]));
  const js = v => JSON.stringify(v);
  // Workflow-backed file excerpts only: not demo-placed panels (CracktroDeck.evidence), shared imports, lock files or smoke tests.
  const WORKFLOW = /^\.github\/workflows\/(?!smoke-)([\w.-]+)\.md$/;
  // Pick in deck order (earlier slides win a shared item), then rewrite from the end so offsets stay valid.
  const picks = [];
  for (const c of configs) {
    const { cfg, path, item, call } = c;
    const id = WORKFLOW.exec(path || "")?.[1];
    if (item || call || !id || skip.has(id) || (slide && !cfg.title.includes(slide))) continue;
    const found = await mine(`${c.owner}/${c.repo}`, id, kinds, runs);
    // Not an item another slide shows, nor one whose excerpt repeats another's (boilerplate comments).
    const best = found.find(f => !skip.has(f.href) && !used.has(f.href) && !used.has(f.lines.join("\n")));
    if (best) used.add(best.href).add(best.lines.join("\n"));
    report.push({ deckLine: c.line, title: cfg.title, workflow: id, status: best ? (apply ? "applied" : "found") : "none", candidates: found.length, ...(best && { best: { ...best, score: Math.round(best.score) } }) });
    if (best) picks.push([c, best]);
  }
  for (const [c, best] of apply ? picks.reverse() : []) {
    const { cfg } = c;
    const src = { kind: cfg.kind, file: cfg.file, first: cfg.first, lines: cfg.lines, ...(cfg.mark && { mark: cfg.mark }), ...(cfg.note && { note: cfg.note }), href: cfg.href };
    // Keep the replaced literal's indentation: `i` is its property indent, `o` its closing brace's.
    const i = /\n([ \t]*)\S/.exec(c.text)?.[1] ?? "  ",
      o = /\n([ \t]*)\}$/.exec(c.text)?.[1] ?? "",
      j = `${i}  `,
      k2 = `${j}  `;
    const field = (k, v) => `${j}${k}: ${js(v)},`;
    const text = [
      "{",
      `${i}kind: ${js(best.kind)},`,
      `${i}title: ${js(cfg.title)},`,
      `${i}file: ${js(best.file)},`,
      `${i}outcome: ${js(best.outcome)},`,
      `${i}first: ${best.first},`,
      `${i}lines: [`,
      ...best.lines.map(l => `${j}${js(l)},`),
      `${i}],`,
      `${i}mark: [${best.mark.join(", ")}],`,
      `${i}note: ${js(best.note)},`,
      `${i}href: ${js(best.href)},`,
      `${i}source: {`,
      ...Object.entries(src).flatMap(([k, v]) => (k === "lines" ? [`${j}lines: [`, ...v.map(l => `${k2}${js(l)},`), `${j}],`] : k === "mark" ? [`${j}mark: [${v.join(", ")}],`] : [field(k, v)])),
      `${i}},`,
      `${o}}`,
    ].join("\n");
    deck = deck.slice(0, c.start) + text + deck.slice(c.end);
    if (hasSpec) {
      const row = `${js(cfg.title)}, ${js(cfg.href)}]`;
      if (!spec.includes(row)) throw new Error(`mine --apply: docs/tests/talk.spec.ts has no row ending ${row}; nothing written`);
      spec = spec.replace(row, `${js(cfg.title)}, ${js(best.href)}, ${js(cfg.href)}]`);
    }
  }
  if (apply) {
    await writeFile(DECK, deck);
    if (hasSpec) await writeFile(SPEC, spec);
  }
}

console.log(JSON.stringify(report, null, 2));
process.exitCode = report.some(r => !["ok", "unchanged", "repinned", "found", "none", "applied"].includes(r.status)) ? 1 : 0;
