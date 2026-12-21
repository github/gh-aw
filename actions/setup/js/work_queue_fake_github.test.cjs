// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "module";
import { createHash } from "crypto";
import { gzipSync } from "zlib";

const req = createRequire(import.meta.url);
const { createFakeGitHub } = req("./work_queue_fake_github.test_helpers.cjs");
const { runScenario, stepOptions, parseCommandFile } = req("./work_queue_scenario.test_helpers.cjs");
const { expectGolden, goldenLine, resultLine } = req("./work_queue_golden.test_helpers.cjs");
const { getErrorStatus } = req("./error_helpers.cjs");
const { openQueue } = req("./work_queue.cjs");
const { errorCode } = req("./work_queue_codec.cjs");

const sha1 = (/** @type {string} */ text) => createHash("sha1").update(text).digest("hex");

describe("createFakeGitHub", () => {
  it("serves REST reads with canned data merged over the defaults", async () => {
    const fake = createFakeGitHub({ data: { repository: { default_branch: "trunk", visibility: "private" } } });
    const { status, data, headers } = await fake.client.request("GET /repos/{owner}/{repo}", { owner: "owner", repo: "repo" });
    expect(status).toBe(200);
    expect(data).toEqual({ id: 1, node_id: "R_1", full_name: "owner/repo", default_branch: "trunk", size: 1, visibility: "private" });
    expect(headers["x-github-request-id"]).toBe("0001:0002:0003:0004:0005");
    expect(fake.writes).toEqual([]);
  });

  it("records writes with the canonical query and JSON body, but not ledger traffic", async () => {
    const fake = createFakeGitHub({ scope: "claims" });
    await fake.client.request({ method: "POST", url: "/repos/owner/repo/check-runs", data: { name: "check", head_sha: "c".repeat(40) } });
    await fake.client.request({ method: "POST", url: "/repos/owner/repo/git/blobs", data: { content: "x", encoding: "utf-8" } });
    await fake.client.request({ method: "PUT", url: "/repos/owner/repo/code-coverage/report", data: { coverage_report: gzipSync("lcov").toString("base64"), ref: "refs/heads/x" } });
    await fake.client.request({ method: "PATCH", url: "/repos/owner/repo/issues/comments/31?b=2&a=x y" });
    expect(fake.writes).toEqual([
      { method: "POST", route: "/repos/owner/repo/check-runs", params: { name: "check", head_sha: "c".repeat(40) } },
      { method: "PUT", route: "/repos/owner/repo/code-coverage/report", params: { coverage_report: { gunzipped: "lcov" }, ref: "refs/heads/x" } },
      { method: "PATCH", route: "/repos/owner/repo/issues/comments/31?a=x+y&b=2", params: null },
    ]);
  });

  it("rejects failed requests with the HTTP status and consumes injected failures in order", async () => {
    const route = "/repos/owner/repo/check-runs";
    const fake = createFakeGitHub({ scope: "claims", data: { fail: [{ method: "POST", route, status: 503, times: 1 }] } });
    const missing = await fake.client.request("GET /repos/owner/repo/actions/runs/999").catch(/** @param {any} error */ error => error);
    expect(getErrorStatus(missing)).toBe(404);
    expect(missing.message).toBe("Not Found");
    const injected = await fake.client.request({ method: "POST", url: route, data: {} }).catch(/** @param {any} error */ error => error);
    expect(injected.status).toBe(503);
    expect(injected.response.data).toEqual({ message: "injected failure" });
    expect((await fake.client.request({ method: "POST", url: route, data: {} })).data).toEqual({ id: 600 });
    expect(fake.writes.map(write => write.route)).toEqual([route, route]);
  });

  it("paginates list routes through link headers and unwraps counted lists", async () => {
    /** @type {Record<string, any>} */
    const issues = {};
    for (const number of [1, 2, 3, 4, 5]) {
      issues[number] = { number, state: number === 3 ? "closed" : "open", labels: ["wq"] };
    }
    const fake = createFakeGitHub({ scope: "issues", data: { issues } });
    const items = await fake.client.paginate("GET /repos/{owner}/{repo}/issues", { owner: "owner", repo: "repo", labels: "wq", state: "open", per_page: 2 });
    expect(items.map(/** @param {any} item */ item => item.number)).toEqual([5, 4, 2, 1]);
    expect(items[0].comments).toBe(0);

    const control = createFakeGitHub({ scope: "control", data: { workflow_runs: { "w.yml": [{ id: 1 }, { id: 2 }] } } });
    expect(await control.client.paginate({ method: "GET", url: "/repos/owner/repo/actions/workflows/w.yml/runs", per_page: 100 })).toEqual([{ id: 1 }, { id: 2 }]);
  });

  it("serves a scope's routes only to fakes of that scope", async () => {
    const dispatch = { method: "POST", url: "/repos/owner/repo/actions/workflows/worker.lock.yml/dispatches", data: { ref: "main" } };
    const shared = createFakeGitHub();
    expect(await shared.client.request(dispatch).catch(/** @param {any} error */ error => error.status)).toBe(404);
    expect(shared.writes).toEqual([]);

    const control = createFakeGitHub({ scope: "control", data: { launches: [{ event: "push" }] } });
    const { data } = await control.client.request(dispatch);
    expect(data.workflow_run_id).toBe(200);
    expect(control.object("runs")["200"]).toMatchObject({ id: 200, event: "push", path: ".github/workflows/worker.lock.yml", status: "queued" });
    expect(control.nextRunID()).toBe("201");

    const issues = createFakeGitHub({ scope: "issues", data: { viewer: 7 } });
    expect(await issues.client.graphql("query { viewer { databaseId } }")).toEqual({ viewer: { databaseId: 7 } });
    await expect(issues.client.graphql("query { other }")).rejects.toThrow("unsupported fake query");
    expect(issues.writes).toEqual([]);
    expect(await issues.getOctokit("other-token").auth()).toMatchObject({ token: "other-token" });
    expect(issues.getOctokit()).toBe(issues.client);
  });

  it("publishes and reads the ledger through store() with the Go fake's commit identities", async () => {
    const fake = createFakeGitHub({ ledger: "" });
    const actor = { role: "administrator", repository: "owner/repo" };
    const queue = openQueue({ store: fake.store(), repository: "owner/repo", actor, now: () => 2000 });
    const publication = await queue.submitWork({ payload: { task: "one" }, node_key: "root", pool: "default", priority: 3, worker_profile: "worker" });
    expect(publication.committed).toBe(true);
    // blob-1, tree-2, commit-3 of the fake's serial.
    expect(publication.head).toBe(sha1("commit-3"));
    expect(fake.ledger().split("\n")).toHaveLength(2);
    const { state } = await queue.read();
    expect(Object.keys(state.works)).toEqual(publication.work_ids);

    const store = fake.store();
    const head = await store.head();
    const { data, tree } = await store.read(head);
    expect(data.toString("utf8")).toBe(fake.ledger());
    expect(tree).toBe(sha1("tree-2"));
    expect(await store.write("0".repeat(40), tree, Buffer.from("x\n"), "m").catch(errorCode)).toBe("publication_conflict");
  });

  it("loses a compare-and-swap to a racing ledger and deletes leased refs as recorded writes", async () => {
    const fake = createFakeGitHub({ ledger: "a\n", data: { race: ["b\n"], refs: { "heads/feature/claims/x": "f".repeat(40) } } });
    const store = fake.store();
    const head = await store.head();
    expect(await store.write(head, "", Buffer.from("c\n"), "m").catch(errorCode)).toBe("publication_conflict");
    expect(fake.ledger()).toBe("b\n");
    expect(await store.write(await store.head(), "", Buffer.from("c\n"), "m")).toBe(sha1("commit-9"));

    expect(await store.advertisedRef("refs/heads/feature/claims/x")).toBe("f".repeat(40));
    expect(await store.deleteRef("refs/heads/feature/claims/x", "e".repeat(40)).catch(getErrorStatus)).toBe(422);
    await store.deleteRef("refs/heads/feature/claims/x", "f".repeat(40));
    expect(await store.advertisedRef("refs/heads/feature/claims/x")).toBe("");
    expect(fake.writes.map(write => write.route)).toEqual([`/repos/owner/repo/git/refs/heads/feature/claims/x?sha=${"e".repeat(40)}`, `/repos/owner/repo/git/refs/heads/feature/claims/x?sha=${"f".repeat(40)}`]);
  });
});

describe("scenario helpers", () => {
  it("reproduces the operator scenario S1 byte for byte", async () => {
    const fixture = req("../../../specs/work-queue/fixtures/scenarios/S1.json");
    expectGolden("scenario", "S1", await runScenario(fixture));
  });

  it("parses Go step flags and command files", () => {
    expect(stepOptions(["--require-assignment", "--snapshot", "a.json", "--visible-work-ids-file=b"])).toEqual({ requireAssignment: true, snapshot: "a.json", visibleWorkIdsFile: "b" });
    expect(stepOptions(["--project-issues=false"])).toEqual({ projectIssues: false });
    expect(parseCommandFile("a<<D\nx\ny\nD\nb=1\n")).toEqual({ a: "x\ny", b: "1" });
  });

  it("stores long golden lines as their digest", () => {
    const line = resultLine("x".repeat(3000));
    expect(goldenLine(line)).toBe(`{"bytes":${line.length},"sha256":"${createHash("sha256").update(line).digest("hex")}"}`);
    expect(resultLine(undefined)).toBe('{"ok":true,"value":null}');
  });
});
