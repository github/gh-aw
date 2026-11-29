import { afterEach, describe, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { collectParallelExperimentState, main } from "./parallel_experiment_state.cjs";

describe("parallel experiment branch state", () => {
  let root;

  afterEach(() => {
    if (root) fs.rmSync(root, { recursive: true, force: true });
  });

  it("collects compact, separate assignment and outcome counts from manifests", () => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "parallel-state-test-"));
    const artifactRoot = path.join(root, "artifacts");
    const artifact = path.join(artifactRoot, "parallel-experiment-2-entry-1-agent");
    fs.mkdirSync(artifact, { recursive: true });
    const admission = {
      entries: [
        { id: "entry-1", experiment: "style", variant: "concise", admitted: true },
        { id: "entry-2", experiment: "style", variant: "detailed", admitted: false },
      ],
    };
    fs.writeFileSync(
      path.join(artifact, "parallel.json"),
      JSON.stringify({
        version: 1,
        identity: { run_id: "100", run_attempt: "2", job: "parallel_experiments", matrix_id: "entry-1" },
        configured: { id: "entry-1", experiment: "style", variant: "concise" },
        admission,
        state: "completed",
        admitted: true,
        executed: true,
        completed: true,
        failed: false,
        skipped: false,
        finalized_at: "2026-11-28T10:00:00.000Z",
        evidence: { prompt: "must not be copied" },
      })
    );

    const state = collectParallelExperimentState(artifactRoot, "100", "2");

    expect(state).toMatchObject({
      version: 1,
      total_runs: 1,
      counts: {
        style: {
          concise: { configured: 1, admitted: 1, executed: 1, completed: 1, failed: 0, skipped: 0 },
          detailed: { configured: 1, admitted: 0, executed: 0, completed: 0, failed: 0, skipped: 1 },
        },
      },
      runs: [
        {
          run_id: "100",
          run_attempt: "2",
          entries: [
            { id: "entry-1", experiment: "style", variant: "concise", state: "completed" },
            { id: "entry-2", experiment: "style", variant: "detailed", state: "skipped" },
          ],
        },
      ],
    });
    expect(JSON.stringify(state)).not.toContain("must not be copied");
  });

  it("writes parallel.json only when a valid run summary is available", () => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "parallel-state-test-"));
    const artifacts = path.join(root, "artifacts");
    fs.mkdirSync(artifacts);
    const stateDir = path.join(root, "state");
    expect(main({ env: { GH_AW_PARALLEL_ARTIFACTS_DIR: artifacts, GH_AW_EXPERIMENT_STATE_DIR: stateDir, GITHUB_RUN_ID: "100", GITHUB_RUN_ATTEMPT: "1" } })).toBeNull();
    expect(fs.existsSync(path.join(stateDir, "parallel.json"))).toBe(false);
  });

  it("does not follow a dangling symlink when writing the compact state", () => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "parallel-state-test-"));
    const artifacts = path.join(root, "artifacts");
    const artifact = path.join(artifacts, "parallel-experiment-1-entry-1-agent");
    const stateDir = path.join(root, "state");
    fs.mkdirSync(artifact, { recursive: true });
    fs.mkdirSync(stateDir);
    fs.writeFileSync(
      path.join(artifact, "parallel.json"),
      JSON.stringify({
        version: 1,
        identity: { run_id: "100", run_attempt: "1", job: "parallel_experiments", matrix_id: "entry-1" },
        configured: { id: "entry-1", experiment: "style", variant: "concise", admitted: true },
      })
    );
    fs.symlinkSync(path.join(root, "missing"), path.join(stateDir, "parallel.json"));

    expect(() =>
      main({
        env: {
          GH_AW_PARALLEL_ARTIFACTS_DIR: artifacts,
          GH_AW_EXPERIMENT_STATE_DIR: stateDir,
          GITHUB_RUN_ID: "100",
          GITHUB_RUN_ATTEMPT: "1",
        },
      })
    ).toThrow("must not follow symlinks");
  });
});
