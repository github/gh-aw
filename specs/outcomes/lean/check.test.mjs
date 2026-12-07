import assert from "node:assert/strict";
import { mkdtempSync, mkdirSync, readFileSync, rmSync, statSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import { auditedTheorems, checkAxioms, compareResults, createOutputDirectory, extraFixtures, isDirectInvocation, validateSources } from "./check.mjs";
import { project } from "../check.mjs";

const sources = () => Object.fromEntries(["Outcome.lean", "Audit.lean", "Main.lean"].map(name => [name, readFileSync(new URL(name, import.meta.url), "utf8")]));

test("reviewed proof sources and closed axiom audit", () => {
  validateSources(sources());
  const log = auditedTheorems.map(name => `'${name}' depends on axioms: [propext, Classical.choice, Quot.sound]`).join("\n");
  assert.equal(Object.keys(checkAxioms(log)).length, auditedTheorems.length);
  for (const axiom of ["sorryAx", "Lean.ofReduceBool", "Unauthorized.claim"]) assert.throws(() => checkAxioms(log.replace("propext", axiom)), /Unauthorized axiom/);
  assert.throws(() => checkAxioms(log.split("\n").slice(1).join("\n")), /Missing or unexpected/);
  assert.throws(() => checkAxioms(log + "\n" + log), /Duplicate/);
});

test("reject proof escapes, import escapes, and weakened specifications", () => {
  for (const escape of ["sorry", "axiom fabricated : False", "unsafe def escape := 0", "set_option debug.skipKernelTC true", "native_decide", 'notation "x" => 1', 'syntax "x" : term', "open scoped Foo"]) {
    const modified = sources();
    modified["Outcome.lean"] += `\n${escape}\n`;
    assert.throws(() => validateSources(modified), /forbidden verification escape/);
  }
  const imported = sources();
  imported["Outcome.lean"] = imported["Outcome.lean"].replace("import Lean", "import Untrusted");
  assert.throws(() => validateSources(imported), /unreviewed import/);
  const indentedImport = sources();
  indentedImport["Outcome.lean"] = indentedImport["Outcome.lean"].replace("import Lean", "  import Untrusted");
  assert.throws(() => validateSources(indentedImport), /unreviewed import/);
  const indentedDirective = sources();
  indentedDirective["Main.lean"] += "\n  #eval 1\n";
  assert.throws(() => validateSources(indentedDirective), /unreviewed command/);
  const weakened = sources();
  weakened["Outcome.lean"] = weakened["Outcome.lean"].replace('o.state = "completed"\n  | .comment', "True\n  | .comment");
  assert.throws(() => validateSources(weakened), /Independent specification changed/);
  const missing = sources();
  missing["Audit.lean"] = missing["Audit.lean"].replace("#print axioms Outcome.readyHuman", "");
  assert.throws(() => validateSources(missing), /unreviewed command/);
});

test("the pinned audit proves the resolved acceptance predicate and records output privately", () => {
  validateSources(sources());
  assert.match(sources()["Audit.lean"], /AcceptanceEvidence o = reviewedAcceptanceEvidence o := rfl/);
  const parent = mkdtempSync(join(tmpdir(), "outcome-output-test-"));
  try {
    const fresh = join(parent, "fresh");
    createOutputDirectory(fresh);
    assert.equal(statSync(fresh).mode & 0o077, 0);
    assert.throws(() => createOutputDirectory(fresh));
    const target = join(parent, "target");
    mkdirSync(target);
    const link = join(parent, "link");
    symlinkSync(target, link);
    assert.throws(() => createOutputDirectory(link));
  } finally {
    rmSync(parent, { recursive: true, force: true });
  }
});

test("TLC verifier direct-execution guard follows symlink paths", () => {
  const parent = mkdtempSync(join(tmpdir(), "outcome-check-link-"));
  const source = fileURLToPath(new URL("../check.mjs", import.meta.url));
  const link = join(parent, "check.mjs");
  try {
    symlinkSync(source, link);
    assert.equal(isDirectInvocation(link, source), true);
    assert.equal(isDirectInvocation(fileURLToPath(import.meta.url), source), false);
  } finally {
    rmSync(parent, { recursive: true, force: true });
  }
});

test("correspondence fails on missing, reclassified, or malformed executable results", () => {
  const fixtures = [{ name: "open creation", expected: { adoption_status: "pending", evidence_strength: "medium", signal: "open" } }];
  const result = { status: "pending", strength: "medium", signal: "open", zeroTouch: false };
  assert.equal(compareResults(fixtures, [result], 1)[0].zero_touch, false);
  assert.throws(() => compareResults(fixtures, [], 1), /Missing or extra/);
  assert.throws(() => compareResults(fixtures, [{ ...result, status: "accepted" }], 1), /open creation/);
  assert.throws(() => compareResults(fixtures, [{ ...result, zeroTouch: true }], 1), /zero-touch/);
  assert.throws(() => compareResults(fixtures, [{ ...result, omitted: true }], 1));
});

test("all shared and generated raw inputs project without expected results", () => {
  const shared = JSON.parse(readFileSync(new URL("../../../pkg/cli/testdata/outcome_conformance.json", import.meta.url)));
  for (const fixture of [...shared, ...extraFixtures()]) {
    const { item, responses, errors } = fixture;
    assert.deepEqual(project({ item, responses, errors }), project({ ...fixture, expected: { adoption_status: "invented" } }));
  }
  assert.throws(() => project({ item: { type: "unmapped" } }), /Unmapped fixture type/);
});

test("assignment projection uses recorded repository identity, never a same-number local PR", () => {
  const shared = JSON.parse(readFileSync(new URL("../../../pkg/cli/testdata/outcome_conformance.json", import.meta.url)));
  const facts = name => project(shared.find(fixture => fixture.name === name));
  assert.equal(facts("cross repository agent PR is not confused with merged local PR").state, "open");
  assert.equal(facts("cross repository agent PR merge is accepted").state, "merged");
  assert.equal(facts("agent PR without repository evidence is unknown").execution, "missing");
});

test("linked repositories accept Enterprise API paths and use canonical endpoints", () => {
  const projectLinked = repositoryURL =>
    project({
      item: { type: "assign_to_agent", number: 1, timestamp: "2026-01-01T00:00:00Z" },
      responses: {
        "issues/1/timeline": [
          {
            event: "cross-referenced",
            created_at: "2026-01-02T00:00:00Z",
            source: { issue: { number: 2, repository_url: repositoryURL, pull_request: {}, user: { login: "copilot-swe-agent" } } },
          },
        ],
        "pulls/2": { merged: true },
        "repos/acme/repo/pulls/2": { state: "closed", merged: false },
        "repos/acme/other/pulls/2": { state: "closed", merged: false },
      },
    });
  assert.equal(projectLinked("https://ghe.example/api/v3/repos/acme/other").state, "closed");
  assert.equal(projectLinked("https://api.github.com/repos/acme/repo").state, "closed");
  for (const invalid of [
    "not a url",
    "http://api.github.com/repos/acme/other",
    "https://[::1",
    "https://user@ghe.example/api/v3/repos/acme/other",
    "https://ghe.example/api/v3/repos/acme",
    "https://ghe.example/api/v3/repos/acme/other/extra",
    null,
    42,
  ]) {
    const facts = projectLinked(invalid);
    assert.equal(facts.execution, "missing", `accepted invalid repository URL ${JSON.stringify(invalid)}`);
  }
});

test("dispatch projection normalizes captured run IDs and preserves production bounds", () => {
  for (const run_id of [123456, "123456", " 00123456 "]) {
    const facts = project({
      item: { type: "dispatch_workflow", metadata: { run_id } },
      responses: { "actions/runs/123456": { status: "completed", conclusion: "success" } },
    });
    assert.equal(facts.execution, "present");
    assert.equal(facts.primary, "ok");
    assert.equal(facts.state, "success");
  }
  const numericBoundary = project({
    item: { type: "dispatch_workflow", metadata: { run_id: 2 ** 53 } },
    responses: { [`actions/runs/${2 ** 53}`]: { status: "completed", conclusion: "success" } },
  });
  assert.equal(numericBoundary.execution, "present");
  assert.equal(numericBoundary.primary, "ok");
  for (const run_id of ["123456extra", "+123456", "1e5", "", 0, -1, 1.5, true, null, String(2 ** 53), 2 ** 53 + 2]) {
    assert.equal(
      project({
        item: { type: "dispatch_workflow", metadata: { run_id } },
        responses: {},
      }).execution,
      "missing",
      `invalid run ID ${JSON.stringify(run_id)}`
    );
  }
});
