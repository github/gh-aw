// @ts-check
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { afterEach, describe, expect, it } from "vitest";

const { stagePullRequestArtifactImages, rehydratePullRequestArtifactImages, readManifest, clearRawPullRequestOutput } = require("./pull_request_artifact_image_staging.cjs");

const dirs = [];

afterEach(() => {
  for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

function testDir() {
  const dir = path.join(process.cwd(), `.test-pr-artifact-images-${crypto.randomUUID()}`);
  fs.mkdirSync(dir);
  dirs.push(dir);
  return dir;
}

describe("PR artifact image staging", () => {
  it("stages only PR image bytes and keeps report and issue artifact text in safe outputs", () => {
    const root = testDir();
    const staging = path.join(root, "images-artifact");
    const raw = path.join(root, "safeoutputs.jsonl");
    const png = Buffer.from("89504e470d0a1a0a", "hex").toString("base64");
    const items = [
      { type: "create_issue_artifact", name: "Issue notes", body: "ISSUE-ARTIFACT-TEXT" },
      {
        type: "create_pull_request_artifact",
        name: "Build report",
        content: "PR-REPORT-TEXT ![Screenshot](screenshot.png)",
        attachments: [{ name: "screenshot.png", data: png }],
      },
    ];
    fs.writeFileSync(raw, items.map(item => JSON.stringify(item)).join("\n") + "\n");

    expect(stagePullRequestArtifactImages(items, staging, raw)).toBe(true);

    const safeOutputs = fs.readFileSync(raw, "utf8");
    expect(safeOutputs).toContain("ISSUE-ARTIFACT-TEXT");
    expect(safeOutputs).toContain("PR-REPORT-TEXT");
    expect(safeOutputs).toContain("_issue_pr_image_sha256");
    expect(safeOutputs).not.toContain(png);
    expect(fs.readdirSync(path.join(staging, "images"))).toEqual([`${crypto.createHash("sha256").update(Buffer.from(png, "base64")).digest("hex")}.png`]);

    const collected = JSON.parse(safeOutputs.trim().split("\n")[1]);
    const restored = rehydratePullRequestArtifactImages([collected], staging);
    expect(restored[0].content).toBe("PR-REPORT-TEXT ![Screenshot](screenshot.png)");
    expect(restored[0].attachments[0].data).toBe(png);
    expect(JSON.stringify(readManifest(staging))).not.toContain("PR-REPORT-TEXT");
    expect(JSON.stringify(readManifest(staging))).not.toContain("ISSUE-ARTIFACT-TEXT");
  });

  it("accepts a combined image payload of 512 KiB and rejects one byte over", () => {
    const maxDir = path.join(testDir(), "max");
    const overflowDir = path.join(testDir(), "overflow");
    const bytes = Buffer.concat([Buffer.from("89504e470d0a1a0a", "hex"), Buffer.alloc(512 * 1024 - 8)]);
    const atLimit = { type: "create_pull_request_artifact", attachments: [{ name: "max.png", data: bytes.toString("base64") }] };

    expect(stagePullRequestArtifactImages([atLimit], maxDir)).toBe(true);
    expect(readManifest(maxDir)).toMatchObject({
      [atLimit.attachments[0]._issue_pr_image_ref]: { bytes: 512 * 1024 },
    });

    const overLimit = {
      type: "create_pull_request_artifact",
      attachments: [{ name: "large.png", data: Buffer.concat([bytes, Buffer.from([0])]).toString("base64") }],
    };
    expect(() => stagePullRequestArtifactImages([overLimit], overflowDir)).toThrow(/combined limit/);
  });

  it("stages more than three PNG attachments when their combined size is within the byte limit", () => {
    const staging = path.join(testDir(), "many-images");
    const data = Buffer.from("89504e470d0a1a0a", "hex").toString("base64");
    const item = {
      type: "create_pull_request_artifact",
      attachments: ["a.png", "b.png", "c.png", "d.png"].map(name => ({ name, data })),
    };

    expect(stagePullRequestArtifactImages([item], staging)).toBe(true);
    expect(item.attachments).toHaveLength(4);
    expect(item.attachments.every(attachment => typeof attachment._issue_pr_image_ref === "string")).toBe(true);
  });

  it("removes rejected raw image records even when no valid images were staged", () => {
    const root = testDir();
    const raw = path.join(root, "safeoutputs.jsonl");
    const accepted = [{ type: "noop", message: "No valid report" }];
    fs.writeFileSync(raw, '{"type":"create_pull_request_artifact","attachments":[{"data":"REJECTED-IMAGE"}]}\n');

    expect(stagePullRequestArtifactImages(accepted, path.join(root, "stage"), raw)).toBe(false);
    expect(fs.readFileSync(raw, "utf8")).toBe(JSON.stringify(accepted[0]) + "\n");
  });

  it("fails closed when a staged image is missing or changed", () => {
    const root = testDir();
    const staging = path.join(root, "images-artifact");
    const bytes = Buffer.from("89504e470d0a1a0a", "hex");
    const item = { type: "create_pull_request_artifact", attachments: [{ name: "x.png", data: bytes.toString("base64") }] };
    stagePullRequestArtifactImages([item], staging);
    const descriptor = structuredClone(item);
    const imagePath = path.join(staging, "images", `${descriptor.attachments[0]._issue_pr_image_sha256}.png`);

    fs.unlinkSync(imagePath);
    expect(() => rehydratePullRequestArtifactImages([descriptor], staging)).toThrow();

    fs.writeFileSync(imagePath, Buffer.from("89504e470d0a1a0b"));
    expect(() => rehydratePullRequestArtifactImages([descriptor], staging)).toThrow(/does not match/);
  });

  it("clears payload-bearing raw output after a staging failure", () => {
    const root = testDir();
    const raw = path.join(root, "safeoutputs.jsonl");
    fs.writeFileSync(raw, '{"type":"create_pull_request_artifact","content":"report"}\n');

    clearRawPullRequestOutput(raw);

    expect(fs.readFileSync(raw, "utf8")).toBe("");
  });
});
