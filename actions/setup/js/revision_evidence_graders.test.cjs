import { afterEach, beforeEach, describe, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createSessionLookups } from "./grader_session.cjs";
import { analyzeRevisionEvidence } from "./revision_evidence_graders.cjs";
import { buildSafeOutputExecutions } from "./safe_output_execution.cjs";
import { createManifestLogger, extractCreatedItemFromResult } from "./safe_output_manifest.cjs";
import { collectUnifiedSession } from "./unified_session.cjs";

const MEMORY = "repo-memory-saved-version-coverage";
const PUBLICATION = "unconfirmed-publication-head-rate";
const sha = "a".repeat(40);
const otherSha = "b".repeat(64);
const saved = { jobResult: "failure", outcome: "success", status: "saved", branch: "memory/default", commit: sha };
const fork = { success: true, repo: "product/app", head_repo: "automation/app-fork", pull_request_url: "https://github.com/product/app/pull/42", commit_sha: sha };
const confirmed = { ...fork, head_sha: otherSha.toUpperCase(), revision_status: "confirmed" };
const grades = events => analyzeRevisionEvidence(createSessionLookups(events));

describe("revision evidence graders", () => {
  let root;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-revision-"));
  });
  afterEach(() => fs.rmSync(root, { recursive: true, force: true }));

  const collect = (options = {}) => collectUnifiedSession({ rootDir: root, memorySaveResults: "{}", jobResults: "{}", safeJobNames: "[]", ...options }).events;
  const saveResults = (memories = { default: saved }) => collect({ memorySaveResults: JSON.stringify(memories) });
  const log = (type, result) => createManifestLogger(path.join(root, "safe-output-items.jsonl"))(extractCreatedItemFromResult(type, result));
  const write = (file, records) => fs.writeFileSync(path.join(root, file), records.map(record => JSON.stringify(record)).join("\n") + "\n");

  it("counts distinct recorded saved stores, not requests, unchanged stores or successful sibling jobs", () => {
    const events = saveResults({
      default: saved,
      wiki: { ...saved, branch: "master", commit: otherSha },
      legacy: { jobResult: "success", status: "saved" },
      unchanged: { ...saved, status: "unchanged" },
      skipped: { outcome: "skipped", jobResult: "success" },
    });
    const copy = events.find(event => event.type === "memory.push" && event.data.memoryId === "default");
    const result = grades([...events, structuredClone(copy)])[MEMORY];
    expect(result).toMatchObject({ value: 2 / 3, diagnostics: { savedMemories: 3, versionedMemories: 2, excludedMemories: 2 } });
    expect(grades([...events, { ...copy, provenance: { ...copy.provenance, index: 50 } }])[MEMORY]).toMatchObject({ value: null, diagnostics: { incompleteInventory: true } });
  });

  it.each([
    { branch: "memory/no..ref" },
    { branch: "memory/invalid.lock" },
    { branch: "memory/\nno" },
    { branch: "" },
    { commit: "unknown" },
    { commit: sha.toUpperCase() },
    { commit: "a".repeat(41) },
    { commit: "0".repeat(40) },
    { commit: undefined },
  ])("does not credit a saved store without a valid checkpoint: %j", fields => {
    const result = grades(saveResults({ default: { ...saved, ...fields } }))[MEMORY];
    expect(result).toMatchObject({ value: 0, diagnostics: { savedMemories: 1, versionedMemories: 0 } });
  });

  it("does not select a winning remote commit or save status from contradictory observations for one memory", () => {
    const [first] = saveResults().filter(event => event.type === "memory.push");
    for (const change of [{ commit: otherSha }, { status: "unchanged" }]) {
      const second = { ...first, data: { ...first.data, ...change } };
      for (const events of [
        [first, second, first],
        [second, first],
      ]) {
        expect(grades(events)[MEMORY]).toMatchObject({ value: null, diagnostics: { conflictingMemories: 1 } });
      }
    }
  });

  it("grades explicit manifest verdicts, including fork heads and repeated pushes to the same PR", () => {
    log("create_pull_request", confirmed);
    log("push_to_pull_request_branch", confirmed);
    log("push_to_pull_request_branch", { ...fork, revision_status: "unavailable" });
    log("push_to_pull_request_branch", fork); // Successful legacy publication, but no verdict.
    log("push_to_pull_request_branch", { ...confirmed, success: undefined }); // Legacy item without explicit success.
    for (const flag of ["staged", "deferred", "delegated", "skipped", "cancelled"]) log("create_pull_request", { ...confirmed, [flag]: true });
    const events = collect({
      safeJobNames: '["create_pull_request"]',
      jobResults: JSON.stringify({ create_pull_request: { result: "success", outputs: { url: fork.pull_request_url } } }),
    });
    const copy = events.find(event => event.type === "safe_output.result" && event.data.headRepo === fork.head_repo);
    expect(grades([...events, structuredClone(copy)])[PUBLICATION]).toMatchObject({
      value: 1 / 3,
      diagnostics: { confirmed: 2, unavailable: 1, missing: 1, excluded: 1, excludedSourceRecords: 1 },
    });
  });

  it("does not grade staged, delegated or indeterminate results, pending requests, or successful tool executions", () => {
    write("safeoutputs.jsonl", [{ type: "push_to_pull_request_branch", ...confirmed }]);
    write("safe-output-executions.jsonl", buildSafeOutputExecutions([{ type: "push_to_pull_request_branch", messageIndex: 0, success: true }]));
    write("agent-session.jsonl", [{ type: "tool.execution_complete", data: { toolCallId: "p", toolName: "push_to_pull_request_branch", success: true } }]);
    write("safe-output-items.jsonl", [
      ...[{ status: "delegated" }, { status: "deferred" }, { status: "failed" }, { staged: true }, { operation_outcome: "indeterminate" }].map(fields => ({ type: "create_pull_request", status: "success", ...confirmed, ...fields })),
      { type: "create_issue", status: "success", ...confirmed },
    ]);
    expect(grades(collect())[PUBLICATION]).toMatchObject({ value: null, diagnostics: { confirmed: 0, unavailable: 0, excluded: 5 } });
  });

  it("reports missing sources and legacy omissions as unavailable grades, not measured zeroes or explicit unavailable heads", () => {
    const empty = grades(collect());
    expect(empty[MEMORY].value).toBeNull();
    expect(empty[PUBLICATION].value).toBeNull();
    log("create_pull_request", fork);
    const [legacy] = collect().filter(event => event.type === "safe_output.result");
    expect(grades([{ ...legacy, data: { ...legacy.data, headSha: sha } }])[PUBLICATION]).toMatchObject({ value: null, diagnostics: { confirmed: 0, unavailable: 0, missing: 1 } });
  });

  it("requires the exact collector component, phase and source path for each metric", () => {
    log("create_pull_request", confirmed);
    const events = saveResults();
    for (const [type, id] of [
      ["safe_output.result", PUBLICATION],
      ["memory.push", MEMORY],
    ]) {
      const trusted = events.find(event => event.type === type);
      const spoofs = [{ component: "agent" }, { path: "agent-session.jsonl" }, { phase: "agent" }].map(fields => ({
        ...trusted,
        provenance: { ...trusted.provenance, ...fields, native: trusted.provenance },
      }));
      expect(grades(spoofs)[id]).toMatchObject({ value: null, diagnostics: { excludedSourceRecords: 3 } });
    }
  });

  it("does not score the readable subset of an incomplete publication manifest", () => {
    log("create_pull_request", confirmed);
    fs.appendFileSync(path.join(root, "safe-output-items.jsonl"), "{\n");
    const events = collect({ warn: () => {} });
    expect(grades(events)[PUBLICATION]).toMatchObject({ value: null, diagnostics: { confirmed: 1, incompleteManifest: true } });
  });

  it("checks all collected publication manifest coordinates before selecting successful PR items", () => {
    log("create_pull_request", confirmed);
    log("create_issue", { success: true, number: 7 });
    log("push_to_pull_request_branch", { ...fork, revision_status: "unavailable" });
    const events = collect({
      safeJobNames: '["create_pull_request"]',
      jobResults: JSON.stringify({ create_pull_request: { result: "success" } }),
    });
    const items = events.filter(event => event.type === "safe_output.result" && event.provenance.path === "safe-output-items.jsonl");
    const replay = [...events, structuredClone(items[0])];
    expect(grades(replay)[PUBLICATION]).toMatchObject({ value: 1 / 2, diagnostics: { confirmed: 1, unavailable: 1 } });
    const interleaved = replay.map(event => (event === items[1] ? { ...event, type: "safe_output.metadata" } : event));
    expect(grades(interleaved)[PUBLICATION].value).toBe(1 / 2);
    for (const dropped of [items[1], items[2]]) {
      expect(grades(replay.filter(event => event !== dropped))[PUBLICATION]).toMatchObject({ value: null, diagnostics: { incompleteManifest: true } });
    }
  });

  it("checks all collected memory coordinates before selecting saved stores", () => {
    const events = saveResults({ a: saved, b: { ...saved, status: "unchanged" }, c: { jobResult: "success", status: "saved" } });
    const memories = events.filter(event => event.type === "memory.push");
    const replay = [...events, structuredClone(memories[0])];
    expect(grades(replay)[MEMORY]).toMatchObject({ value: 1 / 2, diagnostics: { savedMemories: 2, excludedMemories: 1 } });
    const interleaved = replay.map(event => (event === memories[1] ? { ...event, type: "memory.metadata" } : event));
    expect(grades(interleaved)[MEMORY].value).toBe(1 / 2);
    for (const dropped of [memories[1], memories[2]]) {
      expect(grades(replay.filter(event => event !== dropped))[MEMORY]).toMatchObject({ value: null, diagnostics: { incompleteInventory: true } });
    }
  });

  it("separates the producer's explicit unavailable verdict from malformed or conflicting replay evidence", () => {
    log("create_pull_request", { ...fork, head_sha: "short", revision_status: "confirmed" });
    const [item] = collect().filter(event => event.type === "safe_output.result");
    expect(grades([item])[PUBLICATION]).toMatchObject({ value: 1, diagnostics: { unavailable: 1 } });
    for (const change of [{ revisionStatus: "confirmed" }, { revisionStatus: "confirmed", headSha: "short" }, { headSha: sha }, { revisionStatus: "unexpected" }]) {
      expect(grades([{ ...item, data: { ...item.data, ...change } }])[PUBLICATION]).toMatchObject({ value: null, diagnostics: { malformed: 1 } });
    }
    const known = { ...item, data: { ...item.data, revisionStatus: "confirmed", headSha: sha } };
    expect(grades([known])[PUBLICATION].value).toBe(0);
    for (const other of [item, { ...known, data: { ...known.data, headSha: otherSha } }, { ...known, data: { ...known.data, staged: true } }]) {
      for (const replay of [
        [known, other, known],
        [other, known],
      ]) {
        expect(grades(replay)[PUBLICATION]).toMatchObject({ value: null, diagnostics: { conflicting: 1 } });
      }
    }
  });
});
