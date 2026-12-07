import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { checkAxioms, compareResults, extraFixtures, theorems, validateSources } from "./check.mjs";
import { project } from "../check.mjs";

const sources = () => Object.fromEntries(["Outcome.lean", "Audit.lean", "Main.lean"].map(name => [name, readFileSync(new URL(name, import.meta.url), "utf8")]));

test("reviewed proof sources and closed axiom audit", () => {
  validateSources(sources());
  const log = theorems.map(name => `'Outcome.${name}' depends on axioms: [propext, Classical.choice, Quot.sound]`).join("\n");
  assert.equal(Object.keys(checkAxioms(log)).length, theorems.length);
  for (const axiom of ["sorryAx", "Lean.ofReduceBool", "Unauthorized.claim"])
    assert.throws(() => checkAxioms(log.replace("propext", axiom)), /Unauthorized axiom/);
  assert.throws(() => checkAxioms(log.split("\n").slice(1).join("\n")), /Missing or unexpected/);
  assert.throws(() => checkAxioms(log + "\n" + log), /Duplicate/);
});

test("reject proof escapes, import escapes, and weakened specifications", () => {
  for (const escape of ["sorry", "axiom fabricated : False", "unsafe def escape := 0", "set_option debug.skipKernelTC true", "native_decide"]) {
    const modified = sources();
    modified["Outcome.lean"] += `\n${escape}\n`;
    assert.throws(() => validateSources(modified), /forbidden verification escape/);
  }
  const imported = sources();
  imported["Outcome.lean"] = imported["Outcome.lean"].replace("import Lean", "import Untrusted");
  assert.throws(() => validateSources(imported), /unreviewed import/);
  const weakened = sources();
  weakened["Outcome.lean"] = weakened["Outcome.lean"].replace('o.state = "completed"\n  | .comment', "True\n  | .comment");
  assert.throws(() => validateSources(weakened), /Independent specification changed/);
  const missing = sources();
  missing["Audit.lean"] = missing["Audit.lean"].replace("#print axioms Outcome.readyHuman", "");
  assert.throws(() => validateSources(missing), /signatures\/audit changed/);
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
    assert.equal(project({
      item: { type: "dispatch_workflow", metadata: { run_id } },
      responses: {},
    }).execution, "missing", `invalid run ID ${JSON.stringify(run_id)}`);
  }
});
