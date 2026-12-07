"use strict";

const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");
const { readDocumentMetadata } = require("./markdown_metadata_test_adapter.cjs");

const root = path.join(__dirname, "..");

test("Update Astro enables system CA trust without disabling TLS verification", () => {
  for (const filename of ["update-astro.md", "update-astro.lock.yml"]) {
    const source = fs.readFileSync(path.join(root, ".github/workflows", filename), "utf8");
    const content = filename.endsWith(".md") ? source.match(/^---\r?\n([\s\S]*?)\r?\n---/)[1] : source;
    const workflow = readDocumentMetadata(content).value;
    assert.equal(workflow.env.NODE_USE_SYSTEM_CA, "1", filename);
    assert.doesNotMatch(source, /NODE_TLS_REJECT_UNAUTHORIZED:\s*["']?0|strict-ssl\s*=\s*false/);
    if (filename.endsWith(".lock.yml")) {
      const execution = workflow.jobs.agent.steps.find(step => step.id === "agentic_execution");
      assert.match(execution.run, /--env-all\b/);
      assert.doesNotMatch(execution.run, /--exclude-env NODE_USE_SYSTEM_CA\b/);
      assert.notEqual(execution.env?.NODE_USE_SYSTEM_CA, "");
    }
  }
});

test("Update Astro allows approved npm feed tarball redirects", () => {
  const source = fs.readFileSync(path.join(root, ".github/workflows/update-astro.md"), "utf8");
  const workflow = readDocumentMetadata(source.match(/^---\r?\n([\s\S]*?)\r?\n---/)[1]).value;
  const lock = fs.readFileSync(path.join(root, ".github/workflows/update-astro.lock.yml"), "utf8");
  const compiled = readDocumentMetadata(lock).value;
  const agentStep = compiled.jobs.agent.steps.find(step => step.env?.GH_AW_ALLOWED_DOMAINS);
  const allowed = agentStep.env.GH_AW_ALLOWED_DOMAINS.split(",");
  for (const hostname of ["ms-feed-25.pkgs.visualstudio.com", "*.vsblob.vsassets.io"]) {
    assert.ok(workflow.network.allowed.includes(hostname), hostname);
    assert.ok(allowed.includes(hostname), `compiled ${hostname}`);
  }
  assert.match(source, /Keep TLS verification and the configured npm registry enabled/);
  assert.match(source, /report the failing hostname and error with `report_incomplete`/);
});

test("Update Astro fails the preliminary check when npm-check-updates fails", () => {
  const source = fs.readFileSync(path.join(root, ".github/workflows/update-astro.md"), "utf8");
  const [, frontmatter] = source.match(/^---\r?\n([\s\S]*?)\r?\n---/);
  const workflow = readDocumentMetadata(frontmatter).value;
  const script = workflow.jobs.check_updates.steps.find(step => step.id === "check").run;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "update-astro-test-"));
  try {
    const npx = path.join(dir, "npx");
    const output = path.join(dir, "output");
    fs.writeFileSync(npx, '#!/bin/sh\nprintf \'%s\' "$NCU_OUTPUT"\nexit "$NCU_EXIT"\n');
    fs.chmodSync(npx, 0o755);
    for (const [status, result, expected, expectedOutput] of [
      ["0", "{}", 0, "has_updates=false\n"],
      ["0", '{"astro":"7.4.13"}', 0, "has_updates=true\nupdates_summary=astro: 7.4.13\n"],
      ["0", "", 1, ""],
      ["0", " \n", 1, ""],
      ["1", "", 1, ""],
    ]) {
      fs.writeFileSync(output, "");
      const run = spawnSync("bash", ["-e", "-o", "pipefail", "-c", script], {
        cwd: dir,
        env: { ...process.env, PATH: `${dir}:${process.env.PATH}`, GITHUB_OUTPUT: output, NCU_EXIT: status, NCU_OUTPUT: result },
      });
      assert.equal(run.status, expected);
      assert.equal(fs.readFileSync(output, "utf8"), expectedOutput);
    }
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("Update Astro reports failed checks without activating the agent", () => {
  const lock = fs.readFileSync(path.join(root, ".github/workflows/update-astro.lock.yml"), "utf8");
  const workflow = readDocumentMetadata(lock).value;
  const report = workflow.jobs.report_check_failure;
  assert.ok(report.needs.includes("check_updates"));
  assert.match(report.if, /always\(\)/);
  assert.match(report.if, /!cancelled\(\)/);
  const reporter = report.steps.find(step => step.with?.script?.includes("report_failed_jobs.cjs"));
  assert.ok(reporter);
  const reportingSteps = report.steps.filter(step => ["Checkout actions", "Setup Scripts", "Report failed update check"].includes(step.name));
  assert.equal(reportingSteps.length, 3);
  for (const step of reportingSteps) {
    assert.match(step.if, /success\(\) && needs\.check_updates\.result == 'failure'/);
  }
  assert.ok(workflow.jobs.agent.needs.includes("report_check_failure"));
  assert.doesNotMatch(report.if, /needs\.check_updates\.result == 'failure'/);
  assert.deepEqual(JSON.parse(reporter.env.GH_AW_JOB_RESULTS), { check_updates: { result: "failure" } });
  assert.equal(report.permissions.actions, "read");
  assert.equal(report.permissions.issues, "write");
  assert.match(workflow.jobs.activation.if, /needs\.check_updates\.outputs\.has_updates == 'true'/);
  assert.doesNotMatch(workflow.jobs.activation.if, /!cancelled\(\)|always\(\)/);
});
