import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

function readWorkflow(id) {
  const source = readFileSync(resolve(import.meta.dirname, `../../../.github/workflows/${id}.md`), "utf8");
  const match = source.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n([\s\S]*)$/);
  if (!match) throw new Error(`Could not find YAML frontmatter in ${id}.md`);
  return { frontmatter: match[1], prompt: match[2] };
}

describe("Scooby Doo work-queue contract", () => {
  const { frontmatter, prompt } = readWorkflow("scooby-doo-dispatcher");

  it("admits scooby-snack issues hourly to the work queue instead of assigning directly", () => {
    expect(frontmatter).toContain("schedule: every 1h");
    expect(frontmatter).toContain("workflows: [scooby-doo-worker]");
    expect(frontmatter).toContain("work-queue: true");
    expect(frontmatter).toContain("searchCandidateIssues(github, core, context.repo)");
    expect(frontmatter).not.toContain("assign-to-agent");
    expect(prompt).not.toContain("assign_to_agent(");
  });

  it("keeps the Issue Monster gates in the queue producer", () => {
    expect(frontmatter).toContain("cancel-in-progress: false");
    expect(frontmatter).toContain("max: 5");
    expect(frontmatter).toContain('query: "is:pr is:open author:app/copilot-swe-agent -label:broccoli"');
    expect(frontmatter).toContain("- build\n      - test\n      - lint-go\n      - lint-js");
    expect(frontmatter).toContain("if (rateLimitDetected)");
  });

  it("assigns Copilot to one scooby-snack issue per worker Claim", () => {
    const worker = readWorkflow("scooby-doo-worker");
    expect(worker.frontmatter).toContain("worker: true");
    expect(worker.frontmatter).toContain("require-assignment: true");
    expect(worker.frontmatter).toContain("required-labels: [scooby-snack]");
    expect(worker.frontmatter).toContain("allowed: [copilot]");
    expect(worker.prompt).toContain("work_queue_claim_finish");
  });

  it("configures a three-wide, single-attempt, five-minute project-mode pool", () => {
    const aw = JSON.parse(readFileSync(resolve(import.meta.dirname, "../../../.github/workflows/aw.json"), "utf8"));
    expect(aw.work_queue.pools["scooby-doo"]).toEqual({ concurrency: 3, retry: { max_attempts: 1 }, frequency: "every 5m", mode: "project" });
  });

  it("receives domains-audit findings as scooby-snack queue items", () => {
    const { frontmatter } = readWorkflow("weekly-network-domains-audit");
    expect(frontmatter).toContain('labels: [scooby-snack, security, "backlog:security"]');

    const lock = readFileSync(resolve(import.meta.dirname, "../../../.github/workflows/weekly-network-domains-audit.lock.yml"), "utf8");
    const configLine = lock.match(/^\s+GH_AW_SAFE_OUTPUTS_CONFIG:\s+("(?:\\.|[^"])*")$/m);
    expect(configLine).not.toBeNull();
    const safeOutputs = JSON.parse(JSON.parse(configLine[1]));
    expect(safeOutputs.create_issue.labels).toEqual(["scooby-snack", "security", "backlog:security"]);
  });
});
