// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createHash } from "node:crypto";
import { crc32 } from "node:zlib";
const { main } = require("./create_pull_request_artifact.cjs");
const { loadHandlers, processMessages } = require("./safe_output_handler_manager.cjs");

const sha = "a".repeat(40);
const pr = { number: 7, head: { sha, repo: { full_name: "org/project" } }, base: { repo: { id: 17, full_name: "org/project" } } };
const message = { type: "create_pull_request_artifact", name: "Build report", content: "## Verified" };
const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";
const visual = { ...message, content: "![After](after.png)", attachments: [{ name: "after.png", data: Buffer.from(png, "base64") }] };
const get = vi.fn();
const request = vi.fn();
const info = vi.fn();

beforeEach(() => {
  vi.stubEnv("GITHUB_SERVER_URL", "https://github.com");
  vi.stubEnv("GITHUB_REPOSITORY", "org/project");
  vi.stubGlobal("context", { eventName: "pull_request", repo: { owner: "org", repo: "project" }, payload: { pull_request: pr }, sha: "b".repeat(40) });
  vi.stubGlobal("core", { info, warning: info, setSecret: vi.fn(), debug: vi.fn(), error: vi.fn() });
  vi.stubGlobal("github", { rest: { pulls: { get } }, request });
  get.mockResolvedValue({ data: pr });
  request.mockImplementation(async (_, params) => ({
    status: request.mock.calls.length === 1 ? 201 : 200,
    data: { number: 12, type: params.type, name: params.identifier, commit_oid: params.commit_oid },
  }));
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  vi.resetAllMocks();
});

describe("PR artifacts", () => {
  it.each(["warning", "failure", "skipped", ""])("blocks attachment uploads and HTML publication without a clean verdict (%j)", async conclusion => {
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", conclusion);
    const handlers = await loadHandlers({ [message.type]: { target: "triggering", max: 2 } });
    const { results } = await processMessages(handlers, [visual, { ...message, artifact_type: "embedded_html", content: "<p>Verified</p>" }]);
    expect(results.map(result => result.success)).toEqual([false, false]);
    expect(get).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
  });

  it.each(["success", "warning", "failure", "skipped", ""])("publishes through the manager only on successful detection (%j)", async conclusion => {
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", conclusion);
    const handlers = await loadHandlers({ [message.type]: { target: "triggering", allowed_types: ["generic"] } });
    const { results } = await processMessages(handlers, [message]);
    expect(results[0].success).toBe(conclusion === "success");
    expect(request).toHaveBeenCalledTimes(conclusion === "success" ? 1 : 0);
    expect(JSON.stringify(results)).not.toContain(message.content);
  });

  it("uses the event head, not the merge SHA, and versions by caller-owned name", async () => {
    const publish = await main({ max: 2 });
    const result = await publish(message);
    expect(result).toMatchObject({
      success: true,
      url: "https://github.com/org/project/pull/7/artifacts/12",
      artifact: { identifier: 12, outcome: "created", size_bytes: 11, sha256: createHash("sha256").update(message.content).digest("hex") },
    });
    expect(await publish({ ...message, content: "Updated" })).toMatchObject({ artifact: { outcome: "versioned" } });
    expect(await publish(message)).toMatchObject({ success: false, artifact: { error_class: "limit" } });
    expect(request).toHaveBeenCalledTimes(2);
    for (const [route, args] of request.mock.calls) {
      expect(route).toBe("PUT /repos/{owner}/{repo}/pulls/{pull_number}/artifacts/{identifier}");
      expect(args).toMatchObject({ owner: "org", repo: "project", pull_number: 7, identifier: message.name, type: "generic", commit_oid: sha, headers: { "X-GitHub-Api-Version": "2026-03-10" } });
    }
    expect(JSON.stringify([info.mock.calls, result])).not.toContain(message.content);
  });

  it.each(["*", "7"])("publishes interactive HTML to an explicit target %s", async target => {
    global.context.payload = {};
    global.context.eventName = "workflow_dispatch";
    const publish = await main({ target, allowed_types: ["embedded_html"] });
    const content = "<details><summary>Tests</summary><p>Passed</p></details>";
    expect(await publish({ ...message, artifact_type: "embedded_html", content, head_sha: sha, ...(target === "*" ? { pull_request_number: 7 } : {}) })).toMatchObject({ success: true });
    expect(request.mock.calls[0][1]).toMatchObject({ body: content, type: "embedded_html", commit_oid: sha });
  });

  it("preserves escaped text without turning it into HTML or bypassing mention sanitization", async () => {
    const content = "<p>1 &lt; 2 &amp;lt; 3 &#60;script&#x3e; @someone</p>";
    expect(await (await main())({ ...message, artifact_type: "embedded_html", content })).toMatchObject({ success: true });
    const body = request.mock.calls[0][1].body;
    expect(body).toContain("1 &lt; 2 &amp;lt; 3 &#60;script&#x3e;");
    expect(body).not.toContain("<script>");
    expect(body).toContain("`@someone`");
  });

  it("skips a triggering target outside PR context in live and preview modes", async () => {
    global.context.payload = {};
    global.context.eventName = "workflow_dispatch";
    const handler = await main({ max: 2 });
    for (const result of [await handler(message), await handler.validatePreview(message)]) {
      expect(result).toMatchObject({ success: false, skipped: true, artifact: { outcome: "skipped" } });
    }
    expect(get).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
  });

  it("reports the non-PR triggering target as skipped through the manager", async () => {
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
    global.context.payload = {};
    global.context.eventName = "workflow_dispatch";
    const handlers = await loadHandlers({ [message.type]: { target: "triggering" } });
    const { results } = await processMessages(handlers, [message]);
    expect(results[0]).toMatchObject({ skipped: true });
    expect(get).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
  });

  it.each([
    [{ name: "12" }],
    [{ name: "../file" }],
    [{ name: "a".repeat(232) }],
    [{ content: "" }],
    [{ content: "é".repeat(16385) }],
    [{ content: "password=private-value" }],
    [{ file: "/etc/passwd" }],
    [{ repo: "other/project" }],
    [{ pull_request_number: 8 }],
    [{ pull_request_number: "7x" }],
    [{ pull_request_number: -7 }],
    [{ head_sha: "b".repeat(40) }],
    [{ artifact_type: "plan" }],
    [{ artifact_type: "embedded_html", content: "<script>alert(1)</script>" }],
    [{ artifact_type: "embedded_html", content: '<img src="https://example.org">' }],
    [{ artifact_type: "embedded_html", content: "<p onclick='alert(1)'>Click</p>" }],
    [{ ...visual, artifact_type: "embedded_html" }],
    [{ attachments: [{ name: "../after.png", data: Buffer.from(png, "base64") }] }],
    [{ ...visual, attachments: [{ name: "after.png", data: "abcd" }] }],
    [{ artifact_type: "embedded_html" }, { allowed_types: ["generic"] }],
    [{}, { target: "*" }],
    [{}, { max: 0 }],
  ])("rejects invalid input before any API calls: %j", async (fields, config) => {
    expect(await (await main(config))({ ...message, ...fields })).toMatchObject({ success: false });
    expect(get).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
  });

  it("fails closed when the live PR head or base repository is missing", async () => {
    for (const data of [
      { ...pr, head: null },
      { ...pr, base: { repo: null } },
    ]) {
      get.mockResolvedValueOnce({ data });
      expect(await (await main())(message)).toMatchObject({ success: false });
    }
    expect(request).not.toHaveBeenCalled();
  });

  it("never infers a historical evaluation from a live API read", async () => {
    global.context.payload = {};
    expect(await (await main({ target: "*" }))({ ...message, pull_request_number: 7 })).toMatchObject({ artifact: { error_class: "invalid_commit" } });
    get.mockResolvedValue({ data: { ...pr, head: { sha: "c".repeat(40) } } });
    expect(await (await main({ target: "7" }))({ ...message, head_sha: sha })).toMatchObject({ artifact: { error_class: "stale_head" } });
    expect(request).not.toHaveBeenCalled();
  });

  it("rejects a forwarded event from a different repository", async () => {
    global.context.eventRepo = { owner: "elsewhere", repo: "project" };
    expect(await (await main())(message)).toMatchObject({ artifact: { error_class: "invalid_target" } });
    expect(get).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
  });

  it.each([
    ["fork", { full_name: "fork/project" }],
    ["missing repository", null],
    ["missing repository name", {}],
  ])("rejects a %s head before any publication or upload", async (_label, headRepo) => {
    get.mockResolvedValue({ data: { ...pr, head: { sha, repo: headRepo } } });
    for (const report of [message, visual]) {
      expect(await (await main())(report)).toMatchObject({ artifact: { error_class: "invalid_target" } });
    }
    expect(request).not.toHaveBeenCalled();
  });

  it("rechecks the head repository after uploading before publication", async () => {
    request.mockResolvedValueOnce({ data: { upload_token: "grant" } }).mockResolvedValueOnce({ data: { url: "https://github.com/user-attachments/assets/abc" } });
    get.mockResolvedValueOnce({ data: pr }).mockResolvedValueOnce({ data: { ...pr, head: { sha, repo: { full_name: "fork/project" } } } });
    expect(await (await main())(visual)).toMatchObject({ artifact: { error_class: "invalid_target" } });
    expect(request).toHaveBeenCalledTimes(2);
  });

  it("validates staged and protected previews without uploads or reads", async () => {
    const handler = await main({ staged: true });
    expect(await handler(visual)).toMatchObject({ success: true, staged: true });
    expect(await (await main()).validatePreview({ ...message, name: "123" })).toMatchObject({ success: false });
    expect(get).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
    expect(JSON.stringify(info.mock.calls)).not.toContain(png);
  });

  it.each(["`![After](after.png)`", "```\n![After](after.png)\n```", "[Not an image](after.png)"])("does not upload a screenshot referenced only by %s", async content => {
    expect(await (await main())({ ...visual, content })).toMatchObject({ artifact: { error_class: "invalid_attachment" } });
    expect(request).not.toHaveBeenCalled();
  });

  it.each([{ allowed_extensions: [".md"] }, { max_attachments_size: Buffer.from(png, "base64").length - 1 }])("rechecks attachment policy before API calls: %j", async policy => {
    expect(await (await main(policy))(visual)).toMatchObject({ artifact: { error_class: "invalid_attachment" } });
    expect(get).not.toHaveBeenCalled();
    expect(request).not.toHaveBeenCalled();
  });

  it("enforces per-report UTF-8 bytes in preview and publication", async () => {
    const report = { ...message, content: "éé" };
    expect(await (await main({ max_size: 4 })).validatePreview(report)).toMatchObject({ success: true });
    expect(await (await main({ max_size: 3 }))(report)).toMatchObject({ artifact: { error_class: "invalid_content" } });
    expect(await (await main({ max_size: 32769 }))(report)).toMatchObject({ artifact: { error_class: "limit" } });
    expect(get).not.toHaveBeenCalled();
  });

  it("does not publish when replacing a PNG reference exceeds max-size", async () => {
    request.mockResolvedValueOnce({ data: { upload_token: "grant" } }).mockResolvedValueOnce({ data: { url: "https://github.com/user-attachments/assets/abc" } });
    expect(await (await main({ max_size: 32 }))(visual)).toMatchObject({ artifact: { error_class: "invalid_content" } });
    expect(request).toHaveBeenCalledTimes(2);
  });

  it("reserves a PNG, uploads bytes, and binds the rewritten Markdown to the same head", async () => {
    const url = "https://github.com/user-attachments/assets/abcdef-1234";
    request.mockResolvedValueOnce({ data: { upload_token: "grant" } }).mockResolvedValueOnce({ data: { url } });
    const example = "`![After](after.png)`";
    expect(await (await main())({ ...visual, content: `${visual.content}\n${example}` })).toMatchObject({ success: true });
    expect(request.mock.calls[0][1]).toMatchObject({ repository_id: 17, pull_number: 7, content_type: "image/png", name: "after.png" });
    expect(request.mock.calls[1][0]).toMatch(/^POST https:\/\/uploads\.github\.com\/user-attachments\/assets\?.*upload_token=grant$/);
    expect(request.mock.calls[1][1].data).toEqual(Buffer.from(png, "base64"));
    expect(request.mock.calls[2][1].body).toBe(`![After](${url})\n${example}`);
    expect(get).toHaveBeenCalledTimes(2);
  });

  it("publishes a 512 KiB PNG and rewrites its image URL", async () => {
    const original = Buffer.from(png, "base64");
    const chunk = Buffer.alloc(512 * 1024 - original.length);
    chunk.writeUInt32BE(chunk.length - 12);
    chunk.write("tEXt", 4);
    chunk.writeUInt32BE(crc32(chunk.subarray(4, -4)), chunk.length - 4);
    const large = Buffer.concat([original.subarray(0, 33), chunk, original.subarray(33)]);
    expect(await (await main({ max_attachments_size: 32 * 1024 }))({ ...visual, attachments: [{ name: "after.png", data: large }] })).toMatchObject({ success: false });
    expect(request).not.toHaveBeenCalled();
    const url = "https://github.com/user-attachments/assets/abcdef-1234";
    request.mockResolvedValueOnce({ data: { upload_token: "grant" } }).mockResolvedValueOnce({ data: { url } });
    const result = await (await main({ max_attachments_size: 512 * 1024 }))({ ...visual, attachments: [{ name: "after.png", data: large }] });
    expect(result).toMatchObject({ success: true });
    expect(request.mock.calls[1][1].data).toEqual(original);
    expect(request.mock.calls[2][1].body).toBe(`![After](${url})`);
  });

  it("accepts uppercase PNG screenshot extensions", async () => {
    const url = "https://github.com/user-attachments/assets/abc";
    request.mockResolvedValueOnce({ data: { upload_token: "grant" } }).mockResolvedValueOnce({ data: { url } });
    const report = { ...visual, content: "![After](after.PNG)", attachments: [{ name: "after.PNG", data: Buffer.from(png, "base64") }] };
    expect(await (await main({ allowed_extensions: [".png"] }))(report)).toMatchObject({ success: true });
    expect(request.mock.calls[0][1].name).toBe("after.PNG");
    expect(request.mock.calls[2][1].body).toBe(`![After](${url})`);
  });

  it("does not publish when the PR changes during upload", async () => {
    request.mockResolvedValueOnce({ data: { upload_token: "grant" } }).mockResolvedValueOnce({ data: { url: "https://github.com/user-attachments/assets/abc" } });
    get.mockResolvedValueOnce({ data: pr }).mockResolvedValueOnce({ data: { head: { sha: "b".repeat(40) } } });
    expect(await (await main())(visual)).toMatchObject({ artifact: { error_class: "stale_head" } });
    expect(request).toHaveBeenCalledTimes(2);
  });

  it("never follows an unexpected upload URL or relays the grant", async () => {
    request.mockResolvedValueOnce({ data: { upload_token: "private-grant" } }).mockResolvedValueOnce({ data: { url: "https://example.org/asset" } });
    const result = await (await main())(visual);
    expect(result).toMatchObject({ success: false, artifact: { error_class: "upload_failed" } });
    expect(request).toHaveBeenCalledTimes(2);
    expect(JSON.stringify([result, info.mock.calls])).not.toContain("private-grant");
  });

  it("refuses unsupported hosts and treats a mismatched commit response as indeterminate", async () => {
    vi.stubEnv("GITHUB_SERVER_URL", "https://enterprise.example");
    expect(await (await main())(message)).toMatchObject({ artifact: { error_class: "unsupported_host" } });
    expect(get).not.toHaveBeenCalled();
    vi.stubEnv("GITHUB_SERVER_URL", "https://github.com");
    request.mockResolvedValueOnce({ status: 201, data: { number: 12, name: message.name, type: "generic", commit_oid: null } });
    expect(await (await main())(message)).toMatchObject({ success: false, operation_outcome: "indeterminate" });
  });

  it.each([
    [401, "unauthorized"],
    [403, "unauthorized"],
    [404, "not_found_or_preview_unavailable"],
    [409, "conflict"],
    [422, "rejected"],
    [429, "rate_limited"],
    [503, "api_unavailable"],
  ])("classifies HTTP %i without echoing or retrying", async (status, error_class) => {
    request.mockRejectedValue({ status, message: "private response" });
    const result = await (await main())(message);
    expect(result).toMatchObject({ success: false, artifact: { error_class } });
    expect(request).toHaveBeenCalledTimes(1);
    expect(JSON.stringify([result, info.mock.calls])).not.toContain("private response");
  });
});

describe("create_pull_request artifacts", () => {
  const { publishCreatedPullRequestArtifacts } = require("./create_pull_request.cjs");
  const created = { ...pr, number: 21 };
  const target = { client: { rest: { pulls: { get } }, request }, pullNumber: 21, headSha: sha, itemRepo: "org/project", temporaryId: "aw_pr1" };

  beforeEach(() => {
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
    global.context.payload = {};
    global.context.eventName = "issues";
    get.mockResolvedValue({ data: created });
  });

  it("publishes on the created pull request head and resolves temporary IDs", async () => {
    const results = await publishCreatedPullRequestArtifacts([{ name: "Summary", content: "See #aw_issue1 and #aw_pr1" }], { ...target, resolvedTemporaryIds: { aw_issue1: { repo: "org/project", number: 5 } } });
    expect(results).toEqual([{ name: "Summary", success: true, url: "https://github.com/org/project/pull/21/artifacts/12", number: 12 }]);
    expect(request).toHaveBeenCalledTimes(1);
    expect(request.mock.calls[0][1]).toMatchObject({ pull_number: 21, identifier: "Summary", type: "generic", commit_oid: sha, body: "See #5 and #21" });
  });

  it("uploads referenced PNG attachments before publishing Markdown", async () => {
    request.mockImplementation(async (route, params) => {
      if (route.includes("attachment-uploads")) return { data: { upload_token: "token" } };
      if (route.startsWith("POST https://uploads.github.com")) return { data: { url: "https://github.com/user-attachments/assets/0123abcd-0000-4000-8000-000000000000" } };
      return { status: 201, data: { number: 12, type: params.type, name: params.identifier, commit_oid: params.commit_oid } };
    });
    const [result] = await publishCreatedPullRequestArtifacts([{ name: "Visual", content: "![After](after.png)", attachments: [{ name: "after.png", data: Buffer.from(png, "base64") }] }], target);
    expect(result).toMatchObject({ success: true });
    expect(request.mock.calls.at(-1)?.[1].body).toBe("![After](https://github.com/user-attachments/assets/0123abcd-0000-4000-8000-000000000000)");
  });

  it.each([
    ["detection did not succeed", { env: "warning" }],
    ["another repository", { itemRepo: "org/other" }],
    ["the head SHA is unavailable", { headSha: undefined }],
  ])("skips every artifact when %s, without failing the pull request", async (_, options) => {
    const { env } = options;
    if (env) vi.stubEnv("GH_AW_DETECTION_CONCLUSION", env);
    const results = await publishCreatedPullRequestArtifacts(
      [
        { name: "A", content: "x" },
        { name: "B", content: "y" },
      ],
      { ...target, ...options }
    );
    expect(results.map(result => result.success)).toEqual([false, false]);
    expect(request).not.toHaveBeenCalled();
  });

  it("reports per-artifact failures and continues", async () => {
    const results = await publishCreatedPullRequestArtifacts(
      [
        { name: "1234", content: "x" },
        { name: "Ok", content: "y" },
      ],
      target
    );
    expect(results.map(result => result.success)).toEqual([false, true]);
    expect(results[0].error).toContain("invalid_name");
  });

  it("isolates malformed names and continues publishing", async () => {
    const results = await publishCreatedPullRequestArtifacts(
      [
        { name: { toString: null }, content: "x" },
        { name: "Ok", content: "y" },
      ],
      target
    );
    expect(results[0]).toMatchObject({ name: "", success: false });
    expect(results[1]).toMatchObject({ name: "Ok", success: true });
  });

  it("does not publish an artifact with unresolved temporary IDs", async () => {
    const results = await publishCreatedPullRequestArtifacts([{ name: "Report", content: "See #aw_missing" }], target);
    expect(results).toEqual([{ name: "Report", success: false, error: "artifact contains unresolved temporary ID references" }]);
    expect(request).not.toHaveBeenCalled();
  });
});
