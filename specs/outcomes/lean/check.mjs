#!/usr/bin/env node

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { performance } from "node:perf_hooks";
import { fileURLToPath } from "node:url";
import { project } from "../check.mjs";

const directory = dirname(fileURLToPath(import.meta.url));
const root = resolve(directory, "../../..");
const hash = data => createHash("sha256").update(data).digest("hex");
export const theorems = [
  "determinism", "exhaustiveness", "mutualExclusivity", "acceptanceIff",
  "primaryFailure", "readyHuman", "openCreations", "deletionPrimary404",
  "zeroTouchIff", "zeroTouchAccepted",
];
const contractHash = "0102011e8f9396c4ddb46b497dd596c70db9d6cc39ceb9dcd9474d9a21789668";
const auditHash = "ee90cfe514ad7dc19f98ced7a350297e994dfdafb6b1c510cbae32516aedd6a6";
const allowedAxioms = new Set(["propext", "Classical.choice", "Quot.sound"]);

export function validateSources(sources) {
  assert.deepEqual(Object.keys(sources).sort(), ["Audit.lean", "Main.lean", "Outcome.lean"]);
  for (const [name, source] of Object.entries(sources)) {
    // Conservative lexical rejection supplements, but does not replace, kernel auditing.
    assert.doesNotMatch(source, /\b(sorry|admit|axiom|unsafe|partial|opaque|native_decide|implemented_by|extern|set_option|macro|elab|run_tac|initialize|attribute)\b/, `${name}: forbidden verification escape`);
    const imports = [...source.matchAll(/^import (.+)$/gm)].map(match => match[1]);
    assert.deepEqual(imports, name === "Outcome.lean" ? ["Lean"] : name === "Audit.lean" ? ["Outcome"] : ["Lean", "Outcome"], `${name}: unreviewed import`);
    if (name !== "Audit.lean") assert.doesNotMatch(source, /^#/m, `${name}: unreviewed command`);
  }
  const source = sources["Outcome.lean"];
  const start = source.indexOf("def AcceptanceEvidence");
  const end = source.indexOf("theorem determinism");
  assert(start >= 0 && end > start, "Missing independent acceptance contract");
  assert.equal(hash(source.slice(start, end)), contractHash, "Independent specification changed: requires contract review, not a proof-only fix");
  assert.equal(hash(sources["Audit.lean"]), auditHash, "Theorem signatures/audit changed: requires contract review");
}

export function checkAxioms(log) {
  const found = new Map();
  const pattern = /'Outcome\.(\w+)' (?:depends on axioms:\s*\[([^\]]*)\]|does not depend on any axioms)/g;
  for (const match of log.matchAll(pattern)) {
    assert(!found.has(match[1]), `Duplicate axiom audit for ${match[1]}`);
    const axioms = match[2] ? match[2].split(",").map(value => value.trim()).filter(Boolean) : [];
    for (const axiom of axioms) assert(allowedAxioms.has(axiom), `Unauthorized axiom: ${axiom}`);
    found.set(match[1], axioms);
  }
  assert.deepEqual([...found.keys()].sort(), [...theorems].sort(), "Missing or unexpected theorem audits");
  return Object.fromEntries(found);
}

export function extraFixtures() {
  const fixtures = [];
  const timestamp = "2026-01-01T00:00:00Z";
  for (const state of ["open", "closed", "merged"])
    for (const primary of [200, 404, 503])
      for (const reference of [false, true])
        for (const effort of [false, true])
          for (const human of [false, true]) {
            fixtures.push({
              name: `Lean PR grid ${state}/${primary}/${reference}/${effort}/${human}`,
              item: { type: "create_pull_request", number: reference ? 1 : 0, timestamp },
              responses: {
                "pulls/1": { state: state === "merged" ? "closed" : state, merged: state === "merged" },
                ...(effort ? {
                  "issues/1/comments": human ? [{ user: { login: "alice" }, created_at: "2026-01-01T00:00:01Z" }] : [],
                  "pulls/1/reviews": [], "pulls/1/commits": [],
                } : {}),
              },
              errors: primary === 200 ? {} : { "pulls/1": primary },
            });
          }
  for (const state of ["open", "closed"])
    for (const actor of [{ login: "alice" }, { login: "build[bot]", type: "Bot" }, {}])
      for (const submitted_at of ["2025-12-31T23:59:59Z", timestamp, "2026-01-01T00:00:01Z", "invalid"]) {
        fixtures.push({
          name: `Lean ready grid ${state}/${actor.login || "missing"}/${submitted_at}`,
          item: { type: "mark_pull_request_as_ready_for_review", number: 1, timestamp },
          responses: { "pulls/1": { state }, "pulls/1/reviews": [{ state: "APPROVED", user: actor, submitted_at }] },
        });
      }
  return fixtures;
}

export function compareResults(fixtures, results, sharedCount) {
  assert.equal(results.length, fixtures.length, "Missing or extra Lean classifications");
  return fixtures.map((fixture, index) => {
    const result = results[index];
    assert.deepEqual(Object.keys(result).sort(), ["signal", "status", "strength", "zeroTouch"]);
    assert.equal(typeof result.zeroTouch, "boolean");
    assert(["accepted", "rejected", "pending", "ignored", "unknown", "error", "lifecycle", "lifecycle_close", "skipped"].includes(result.status));
    assert(["strong", "medium", "weak", "none"].includes(result.strength));
    assert.equal(typeof result.signal, "string");
    const expected = {
      adoption_status: result.status, evidence_strength: result.strength, signal: result.signal,
    };
    if (index < sharedCount) {
      assert.deepEqual(expected, fixture.expected, fixture.name);
      assert.equal(result.zeroTouch, fixture.zero_touch ?? false, `${fixture.name}: zero-touch`);
    }
    return { ...fixture, expected, zero_touch: result.zeroTouch };
  });
}

function main() {
  const output = process.argv[2] ? resolve(process.argv[2]) : mkdtempSync(join(tmpdir(), "outcome-lean-"));
  mkdirSync(output, { recursive: true });
  const work = mkdtempSync(join(output, "kernel-"));
  const report = {
    verdict: "unfinished", toolchain: "leanprover/lean4:v4.24.0",
    archiveSHA256: "8f2ce2aa6de5ede5847a3e9517a930ede3d6954444f44535155da3250ac7f2fc",
    agentTokens: null, commands: [], sha256: {}, resultsDirectory: work,
  };
  const save = () => writeFileSync(join(output, "report.json"), JSON.stringify(report, null, 2) + "\n");
  save();
  try {
    const sources = Object.fromEntries(["Outcome.lean", "Audit.lean", "Main.lean"].map(name => [name, readFileSync(join(directory, name), "utf8")]));
    validateSources(sources);
    assert.equal(readFileSync(join(directory, "lean-toolchain"), "utf8").trim(), report.toolchain, "Unreviewed toolchain change");
    for (const [name, source] of Object.entries(sources)) {
      writeFileSync(join(work, name), source);
      report.sha256[name] = hash(source);
    }
    report.sha256.checker = hash(readFileSync(fileURLToPath(import.meta.url)));
    report.sha256.projector = hash(readFileSync(join(directory, "../check.mjs")));
    report.sha256.installer = hash(readFileSync(join(directory, "install.sh")));
    const lean = process.env.LEAN_BIN;
    assert(lean, "Set LEAN_BIN to the trusted checksum-verified Lean 4.24.0 installation; no automatic install or fallback");
    assert(lean.startsWith("/"), "LEAN_BIN must be absolute");
    function run(name, executable, args, options = {}) {
      const start = performance.now();
      const processResult = spawnSync(executable, args, {
        cwd: work, encoding: "utf8", timeout: 120000, maxBuffer: 32 * 1024 * 1024,
        env: { ...process.env, LEAN_PATH: work }, ...options,
      });
      const log = `${processResult.stdout || ""}${processResult.stderr || ""}`;
      writeFileSync(join(output, `${name}.log`), log);
      report.commands.push({ name, command: [executable, ...args], cwd: options.cwd || work, exitCode: processResult.status, signal: processResult.signal, error: processResult.error?.message, milliseconds: performance.now() - start, logSHA256: hash(log) });
      save();
      assert(!processResult.error && processResult.status === 0, `${name}: tooling/proof/test failure; see ${output}/${name}.log`);
      return processResult.stdout;
    }
    report.version = run("version", lean, ["--version"]).trim();
    assert.match(report.version, /^Lean \(version 4\.24\.0,.*Release\)$/);
    const flags = ["-DwarningAsError=true", "-DmaxHeartbeats=400000"];
    run("proofs", lean, [...flags, "-o", "Outcome.olean", "Outcome.lean"]);
    report.axioms = checkAxioms(run("axioms", lean, [...flags, "Audit.lean"]));
    const fixturePath = join(root, "pkg/cli/testdata/outcome_conformance.json");
    const raw = readFileSync(fixturePath);
    report.sha256.fixtures = hash(raw);
    const shared = JSON.parse(raw);
    const fixtures = [...shared, ...extraFixtures()];
    // Expected values never enter the projection or the executable Lean input.
    const facts = fixtures.map(({ item, responses, errors }) => project({ item, responses, errors }));
    const input = facts.map(fact => JSON.stringify(fact)).join("\n") + "\n";
    writeFileSync(join(output, "facts.jsonl"), input);
    report.sha256.projection = hash(input);
    const first = run("classify", lean, [...flags, "--run", "Main.lean"], { input });
    const second = run("classify-repeat", lean, [...flags, "--run", "Main.lean"], { input });
    assert.equal(first, second, "Repeated executable classification differed");
    const results = first.trim().split("\n").map(line => JSON.parse(line));
    const oracle = compareResults(fixtures, results, shared.length);
    const oraclePath = join(work, "oracle.json");
    writeFileSync(oraclePath, JSON.stringify(oracle, null, 2) + "\n");
    report.sha256.oracle = hash(readFileSync(oraclePath));
    report.coverage = { shared: shared.length, generated: fixtures.length - shared.length, total: fixtures.length, kinds: [...new Set(facts.map(fact => fact.kind))].sort() };
    run("go-differential", "go", ["test", "./pkg/cli", "-run", "^TestOutcome(Conformance|LeanDifferential)$", "-count=1", "-v"], { cwd: root, timeout: 600000, env: { ...process.env, GH_AW_LEAN_ORACLE: oraclePath } });
    // Recompile deliberately broken models, never stale .olean files.
    const mutations = [
      ["existence", 'result .unknown .weak "target_exists_only"', 'result .accepted .weak "target_exists_only"'],
      ["zero-touch", "o.effortKnown && o.timestampKnown && !o.humanActivity", "!o.humanActivity"],
      ["review-actor", 'o.engaged = true ∧ o.actor = "human" ∧ o.afterAction = true then', "o.engaged = true ∧ o.afterAction = true then"],
    ];
    report.negativeControls = [];
    for (const [name, before, after] of mutations) {
      assert(sources["Outcome.lean"].includes(before), `Missing mutation target: ${name}`);
      const mutation = mkdtempSync(join(output, `mutation-${name}-`));
      writeFileSync(join(mutation, "Outcome.lean"), sources["Outcome.lean"].replace(before, after));
      const start = performance.now();
      const failure = spawnSync(lean, [...flags, "-o", "Outcome.olean", "Outcome.lean"], { cwd: mutation, env: { ...process.env, LEAN_PATH: mutation }, encoding: "utf8", timeout: 120000, maxBuffer: 32 * 1024 * 1024 });
      const log = `${failure.stdout || ""}${failure.stderr || ""}`;
      writeFileSync(join(output, `negative-${name}.log`), log);
      assert(!failure.error && failure.status === 1 && /unsolved goals|grind.*failed|tactic.*failed/i.test(log), `${name}: expected a proof counterexample, not a setup, syntax, or timeout failure`);
      report.negativeControls.push({ name, command: [lean, ...flags, "-o", "Outcome.olean", "Outcome.lean"], exitCode: failure.status, milliseconds: performance.now() - start, sourceSHA256: hash(readFileSync(join(mutation, "Outcome.lean"))), logSHA256: hash(log) });
      save();
    }
    report.verdict = "verified";
    save();
    console.log(`Lean proofs, axiom audit, ${fixtures.length} production comparisons, and three proof mutations passed. Evidence: ${output}`);
  } catch (error) {
    report.verdict = "failed";
    report.error = String(error);
    save();
    throw error;
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main();
