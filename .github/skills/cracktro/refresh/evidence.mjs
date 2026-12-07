#!/usr/bin/env node
// Check or re-pin every Show evidence excerpt bundled in deck.js (slide `evidence: {...}` fields and
// `CracktroDeck.evidence({...})` calls) against its pinned public source. Run from the repo root:
//   node .github/skills/cracktro/refresh/evidence.mjs               check: JSON report, exit 1 on drift
//   node .github/skills/cracktro/refresh/evidence.mjs repin [ref]   re-pin at ref (default origin/main)
// repin finds each excerpt verbatim at the new commit, then rewrites only `first`, `mark` and `href` in
// the layout's deck.js (`.github/cracktro.md` `deck`) and the matching permalinks in docs/tests/talk.spec.ts
// when that file exists. An excerpt whose lines changed upstream is reported as "stale" and keeps its old pin:
// edit its `lines` (and `mark`) by hand, then repin again. Excerpts may come from several repositories; each
// resolves `ref` in its own repository (`origin/<branch>` becomes `<branch>` for other repositories).
// Sources come from local git objects (`git fetch origin` first), else `gh api` raw contents. No secrets.
// An `issue` excerpt quotes an issue body (`gh api`); it has no commit pin, so repin only re-locates its lines.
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
const ISSUE = /^https:\/\/github\.com\/([\w.-]+)\/([\w.-]+)\/issues\/(\d+)$/;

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

const findConfigs = src => {
  const out = [];
  for (const m of src.matchAll(/(?:\bevidence:\s*|CracktroDeck\.evidence\(\s*)\{/g)) {
    const start = m.index + m[0].length - 1,
      end = literalEnd(src, start),
      text = src.slice(start, end);
    const cfg = Function(`"use strict"; return (${text});`)();
    const line = src.slice(0, start).split("\n").length;
    if (cfg.kind === "issue") {
      const issue = ISSUE.exec(cfg.href || "");
      if (!issue) throw new Error(`"${cfg.title}": href is not an issue link: ${cfg.href}`);
      const [, owner, repo, number] = issue;
      out.push({ start, end, text, cfg, owner, repo, number, line });
      continue;
    }
    const pin = PIN.exec(cfg.href || "");
    if (!pin) throw new Error(`"${cfg.title}": href is not a pinned ?plain=1 blob permalink: ${cfg.href}`);
    const [, owner, repo, sha, path] = pin;
    out.push({ start, end, text, cfg, owner, repo, sha, path, line });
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

const issueBody = async (owner, repo, number) => {
  const key = `${owner}/${repo}#${number}`;
  if (!cache.has(key)) {
    let text;
    try {
      text = (await sh("gh", ["api", `repos/${owner}/${repo}/issues/${number}`, "--jq", ".body"], { maxBuffer: 1 << 26 })).stdout.replace(/\n$/, "");
    } catch {
      text = null; // the issue does not exist or is not readable
    }
    cache.set(key, text === null ? null : text.replace(/\r\n/g, "\n").split("\n"));
  }
  return cache.get(key);
};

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

const [mode = "check", ref = "origin/main"] = process.argv.slice(2);
if (!["check", "repin"].includes(mode)) {
  console.error("usage: evidence.mjs [check | repin [ref]]");
  process.exit(2);
}
let deck = await readFile(DECK, "utf8");
const configs = findConfigs(deck);
const report = [];

if (mode === "check") {
  for (const { cfg, owner, repo, sha, path, number, line } of configs) {
    const src = number ? await issueBody(owner, repo, number) : await source(owner, repo, sha, path);
    const got = src?.slice(cfg.first - 1, cfg.first - 1 + cfg.lines.length);
    const drift = !src ? [number ? "issue missing" : "file missing at pin"] : cfg.lines.flatMap((l, i) => (l === got[i] ? [] : [`L${cfg.first + i}: deck ${JSON.stringify(l)} != source ${JSON.stringify(got[i] ?? null)}`]));
    if (path && cfg.file && cfg.file !== path) drift.push(`file "${cfg.file}" != href path "${path}"`);
    report.push({ deckLine: line, title: cfg.title, href: cfg.href, status: drift.length ? "drift" : "ok", ...(drift.length && { drift }) });
  }
} else {
  const hasSpec = existsSync(SPEC);
  let spec = hasSpec ? await readFile(SPEC, "utf8") : "";
  // Rewrite from the end so earlier offsets stay valid.
  for (const c of [...configs].reverse()) {
    const { cfg, owner, repo, path, number } = c;
    const sha = number ? "" : await resolve(`${owner}/${repo}`, ref);
    const src = number ? await issueBody(owner, repo, number) : await source(owner, repo, sha, path);
    const n = cfg.lines.length,
      hits = [];
    if (src) for (let i = 0; i + n <= src.length; i++) if (cfg.lines.every((l, k) => src[i + k] === l)) hits.push(i + 1);
    if (!hits.length) {
      report.unshift({ deckLine: c.line, title: cfg.title, status: src ? "stale" : "missing", note: `excerpt not found verbatim in ${number ? `issue #${number}` : `${path} at ${sha.slice(0, 7)}`}; old pin kept` });
      continue;
    }
    const first = hits.reduce((a, b) => (Math.abs(b - cfg.first) < Math.abs(a - cfg.first) ? b : a)),
      shift = first - cfg.first,
      last = first + n - 1,
      href = number ? cfg.href : `https://github.com/${owner}/${repo}/blob/${sha}/${path}?plain=1#L${first}-L${last}`,
      mark = (cfg.mark || []).map(x => x + shift);
    let text = c.text.replace(/(\bfirst:\s*)\d+/, `$1${first}`).replace(/(\bhref:\s*)(["'])[^"']*\2/, `$1"${href}"`);
    if (cfg.mark) text = text.replace(/(\bmark:\s*)\[[^\]]*\]/, `$1[${mark.join(", ")}]`);
    deck = deck.slice(0, c.start) + text + deck.slice(c.end);
    spec = spec.replaceAll(cfg.href, href);
    report.unshift({ deckLine: c.line, title: cfg.title, status: href === cfg.href && !shift ? "unchanged" : "repinned", href, ...(shift && { shift }) });
  }
  await writeFile(DECK, deck);
  if (hasSpec) await writeFile(SPEC, spec);
}

console.log(JSON.stringify(report, null, 2));
process.exitCode = report.some(r => !["ok", "unchanged", "repinned"].includes(r.status)) ? 1 : 0;
