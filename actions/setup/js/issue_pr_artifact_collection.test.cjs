// @ts-check
import { afterEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { executionEnv } from "./test_execution_provenance.js";

const root = path.join(process.cwd(), `.test-pr-artifact-collection-${crypto.randomUUID()}`);
fs.mkdirSync(root);
const constants = require("./constants.cjs");
const originalRoot = constants.TMP_GH_AW_PATH;
constants.TMP_GH_AW_PATH = root;
const { main: collect } = require("./collect_ndjson_output.cjs");
constants.TMP_GH_AW_PATH = originalRoot;
const { prepareAssessment } = require("./threat_assessment.cjs");

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  fs.rmSync(root, { recursive: true, force: true });
});

it("keeps report text in safe outputs, stages only image bytes, and resolves the image URL when publishing", async () => {
  const stage = path.join(root, "pr-artifact-images");
  const raw = path.join(root, "source.jsonl");
  const config = path.join(root, "config.json");
  const validation = path.join(root, "validation.json");
  const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";
  const report = "PR-REPORT-TEXT ![Screenshot](screenshot.png)";
  const issueItem = {
    type: "create_issue_artifact",
    issue_number: 7,
    artifact: { name: "Issue notes", body: "ISSUE-ARTIFACT-TEXT" },
  };
  const message = {
    type: "create_pull_request_artifact",
    name: "Build report",
    content: report,
    attachments: [{ name: "screenshot.png", data: Buffer.from(png, "base64") }],
  };
  fs.writeFileSync(config, JSON.stringify({ create_issue_artifact: { max: 1 }, create_pull_request_artifact: { max: 1 } }));
  fs.writeFileSync(
    validation,
    JSON.stringify({
      create_issue_artifact: {
        defaultMax: 1,
        fields: {
          issue_number: { required: true, issueNumberOrTemporaryId: true },
          artifact: { required: true, type: "object" },
        },
      },
      create_pull_request_artifact: {
        defaultMax: 1,
        customValidation: "requiresOneOf:content,file",
        fields: {
          name: { required: true, type: "string" },
          content: { type: "string" },
          attachments: { type: "array" },
        },
      },
    })
  );
  require("./pull_request_artifact_image_staging.cjs").stagePullRequestArtifactImages([message], stage);
  fs.writeFileSync(raw, [issueItem, message].map(item => JSON.stringify(item)).join("\n") + "\n");
  for (const [key, value] of Object.entries({
    ...executionEnv,
    GH_AW_SAFE_OUTPUTS: raw,
    GH_AW_SAFE_OUTPUTS_CONFIG_PATH: config,
    GH_AW_VALIDATION_CONFIG_PATH: validation,
    GH_AW_PR_ARTIFACT_IMAGES_DIR: stage,
    GH_AW_DETECTION_REQUIRE_AGENT_OUTPUT: "true",
  }))
    vi.stubEnv(key, value);

  const setOutput = vi.fn();
  vi.stubGlobal("core", {
    info: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
    debug: vi.fn(),
    setOutput,
    exportVariable: vi.fn(),
    setFailed: vi.fn(),
    setSecret: vi.fn(),
    summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue() },
  });
  vi.stubGlobal("context", { eventName: "pull_request", actor: "actor", repo: { owner: "owner", repo: "repo" }, payload: {} });
  vi.stubGlobal("github", {});

  await collect([issueItem.type, message.type]);

  const output = JSON.parse(fs.readFileSync(path.join(root, "agent_output.json"), "utf8"));
  const collectedItem = output.items[1];
  const rawOutput = fs.readFileSync(raw, "utf8");
  expect(output.errors).toEqual([]);
  expect(output.items[0].artifact.body).toBe("ISSUE-ARTIFACT-TEXT");
  expect(rawOutput).toContain("ISSUE-ARTIFACT-TEXT");
  expect(collectedItem.content).toBe(report);
  expect(rawOutput).toContain(report);
  expect(rawOutput).toContain("_issue_pr_image_sha256");
  expect(rawOutput).not.toContain(png);
  expect(setOutput).toHaveBeenCalledWith("pr_artifact_images_requested", "true");

  fs.mkdirSync(path.join(root, "aw-prompts"));
  for (const filename of ["prompt.txt", "prompt-template.txt", "prompt-import-tree.json"]) {
    fs.writeFileSync(path.join(root, "aw-prompts", filename), filename.endsWith(".json") ? "{}" : "Static content");
  }
  const detectionRoot = path.join(root, "detection");
  const detectionImages = path.join(detectionRoot, "pr-artifact-images");
  expect(() => require("./stage_detection_images.cjs").stageDetectionImages(path.join(root, "agent_output.json"), path.join(root, "missing"), detectionImages)).toThrow();
  require("./stage_detection_images.cjs").stageDetectionImages(path.join(root, "agent_output.json"), stage, detectionImages);
  fs.cpSync(path.join(root, "aw-prompts"), path.join(detectionRoot, "aw-prompts"), { recursive: true });
  fs.copyFileSync(path.join(root, "agent_output.json"), path.join(detectionRoot, "agent_output.json"));
  const assessment = prepareAssessment({ artifactsDir: detectionRoot });
  expect(assessment.prompt).toContain(report);
  expect(assessment.prompt).not.toContain(png);
  const evidence = JSON.parse(assessment.prompt.split("\n").at(-1)).AGENT_OUTPUT.items;
  expect(evidence[0].artifact.body).toBe("ISSUE-ARTIFACT-TEXT");
  expect(evidence[1].attachments[0].data).toEqual({
    bytes: Buffer.from(png, "base64").length,
    sha256: crypto.createHash("sha256").update(Buffer.from(png, "base64")).digest("hex"),
  });
  expect(assessment.images).toHaveLength(1);
  expect(fs.readFileSync(assessment.images[0])).toEqual(Buffer.from(png, "base64"));
  fs.writeFileSync(assessment.images[0], Buffer.from("tampered"));
  expect(() => prepareAssessment({ artifactsDir: detectionRoot })).toThrow(/Artifact publication requires readable, complete agent output/);

  process.env.GH_AW_AGENT_OUTPUT = path.join(root, "agent_output.json");
  const loaded = require("./load_agent_output.cjs").loadAgentOutput();
  expect(loaded.success).toBe(true);
  expect(loaded.items[0].artifact.body).toBe("ISSUE-ARTIFACT-TEXT");
  expect(loaded.items[1].content).toBe(report);
  expect(loaded.items[1].attachments[0]._issue_pr_image_sha256).toBe(crypto.createHash("sha256").update(Buffer.from(png, "base64")).digest("hex"));

  const sha = "a".repeat(40);
  const pr = { number: 9, head: { sha, repo: { full_name: "owner/repo" } }, base: { repo: { id: 17, full_name: "owner/repo" } } };
  const uploadedUrl = "https://github.com/user-attachments/assets/abcdef-1234";
  const request = vi.fn(async (route, params) => {
    if (route.startsWith("POST /repositories/")) return { data: { upload_token: "grant" } };
    if (route.startsWith("POST https://uploads.github.com/")) return { data: { url: uploadedUrl } };
    return {
      status: 201,
      data: { number: 1, type: params.type, name: params.identifier, commit_oid: params.commit_oid },
    };
  });
  global.context = {
    eventName: "pull_request",
    repo: { owner: "owner", repo: "repo" },
    payload: { pull_request: pr },
    sha,
  };
  global.github = { rest: { pulls: { get: vi.fn().mockResolvedValue({ data: pr }) } }, request };
  vi.stubEnv("GITHUB_REPOSITORY", "owner/repo");
  vi.stubEnv("GITHUB_SERVER_URL", "https://github.com");
  const publish = await require("./create_pull_request_artifact.cjs").main({ max_attachments_size: 512 * 1024 });
  expect(await publish(loaded.items[1])).toMatchObject({ success: true });
  expect(request.mock.calls[1][1].data).toEqual(Buffer.from(png, "base64"));
  expect(request.mock.calls[2][1].body).toContain(`![Screenshot](${uploadedUrl})`);
  expect(request.mock.calls[2][1].body).toContain("PR-REPORT-TEXT");
});

it("collects and stages a full 1 MiB image budget without placing image bytes in safe outputs", async () => {
  fs.mkdirSync(root, { recursive: true });
  const stage = path.join(root, "pr-artifact-images");
  const raw = path.join(root, "source.jsonl");
  const config = path.join(root, "config.json");
  const validation = path.join(root, "validation.json");
  const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=", "base64");
  const first = Buffer.concat([png, Buffer.alloc(512 * 1024 - png.length)]);
  const second = Buffer.from(first);
  second[second.length - 1] = 1;
  const item = {
    type: "create_pull_request_artifact",
    name: "Report",
    content: "![first](first.png) ![second](second.png)",
    attachments: [
      { name: "first.png", data: first },
      { name: "second.png", data: second },
    ],
  };
  fs.writeFileSync(config, JSON.stringify({ create_pull_request_artifact: { max: 1, max_attachments_size: 1024 * 1024 } }));
  fs.writeFileSync(validation, JSON.stringify({ create_pull_request_artifact: { defaultMax: 1, fields: { name: { required: true, type: "string" }, content: { type: "string" }, attachments: { type: "array" } } } }));
  require("./pull_request_artifact_image_staging.cjs").stagePullRequestArtifactImages([item], stage);
  const stagedAttachments = structuredClone(item.attachments);
  expect(require("./pull_request_artifact_limits.cjs").projectArtifactImages([item])[0].attachments).toEqual(stagedAttachments);
  require("./safe_outputs_append.cjs").createAppendFunction(raw)(item);
  for (const [key, value] of Object.entries({
    ...executionEnv,
    GH_AW_SAFE_OUTPUTS: raw,
    GH_AW_SAFE_OUTPUTS_CONFIG_PATH: config,
    GH_AW_VALIDATION_CONFIG_PATH: validation,
    GH_AW_PR_ARTIFACT_IMAGES_DIR: stage,
  }))
    vi.stubEnv(key, value);
  const setOutput = vi.fn();
  vi.stubGlobal("core", {
    info: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
    debug: vi.fn(),
    setOutput,
    exportVariable: vi.fn(),
    setFailed: vi.fn(),
    setSecret: vi.fn(),
    summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue() },
  });
  vi.stubGlobal("context", { eventName: "pull_request", actor: "actor", repo: { owner: "owner", repo: "repo" }, payload: {} });
  vi.stubGlobal("github", {});
  await collect([item.type]);
  const outputPath = path.join(root, "agent_output.json");
  const output = JSON.parse(fs.readFileSync(outputPath, "utf8"));
  expect(output.errors).toEqual([]);
  expect(output.items[0].content).toBe(item.content);
  expect(output.items[0].attachments).toHaveLength(2);
  expect(fs.statSync(outputPath).size).toBeLessThan(4096);
  expect(fs.readFileSync(raw, "utf8")).not.toContain(first.toString("base64"));
  expect(setOutput).toHaveBeenCalledWith("pr_artifact_images_requested", "true");
  const detectionImages = path.join(root, "detection", "pr-artifact-images");
  require("./stage_detection_images.cjs").stageDetectionImages(outputPath, stage, detectionImages);
  expect(fs.readdirSync(path.join(detectionImages, "images"))).toHaveLength(2);
  expect(
    require("./pull_request_artifact_image_staging.cjs")
      .verifiedPullRequestArtifactImages(output.items, detectionImages)
      .map(image => image.bytes.length)
  ).toEqual([512 * 1024, 512 * 1024]);
});
