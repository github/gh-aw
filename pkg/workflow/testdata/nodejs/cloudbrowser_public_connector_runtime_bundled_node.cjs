const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[2]);
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const args = { "browser-id": input.requested };
let secretCalls = 0;
let requests = 0;
const noSecrets = new Proxy(
  {},
  {
    get() {
      secretCalls++;
      throw new Error("invalid arguments accessed credentials");
    },
  }
);
const noNetwork = async () => {
  requests++;
  throw new Error("invalid arguments sent HTTP");
};
const env = { GH_AW_CONNECTOR_SECRET_CLOUDBROWSER_READ_TOKEN: "synthetic-reader" };

(async () => {
  for (const id of ["br_not-a-browser-id", "br_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"]) {
    await assert.rejects(executeConnector(input.plan, "mcp", "get-browser-status", { "browser-id": id }, { env: noSecrets, fetchImpl: noNetwork }));
    assert.equal(secretCalls, 0);
    assert.equal(requests, 0);
  }

  const body = { id: input.requested, status: "running", debug: "must-not-project", metadata: { private: "fixture" } };
  const result = await executeConnector(input.plan, "mcp", "get-browser-status", args, {
    env,
    fetchImpl: async (url, init) => {
      requests++;
      assert.equal(url, "https://cloudbrowser.tv/api/v1/browsers/" + input.requested);
      assert.equal(init.method, "GET");
      assert.equal(new Headers(init.headers).get("Authorization"), ["Bearer", env.GH_AW_CONNECTOR_SECRET_CLOUDBROWSER_READ_TOKEN].join(" "));
      return new Response(JSON.stringify(body), { status: 200 });
    },
  });
  assert.equal(result.untrusted, true);
  assert.deepEqual(JSON.parse(JSON.stringify(result.data)), { "browser-id": input.requested, status: "running" });
  assert.equal(requests, 1);

  for (const [response, status] of [
    [{ id: input.other, status: "running" }, 200],
    [{ id: input.requested }, 200],
    [{ id: input.requested, status: 42 }, 200],
    [{ error: "private provider response" }, 401],
  ]) {
    let calls = 0;
    await assert.rejects(
      executeConnector(input.plan, "mcp", "get-browser-status", args, {
        env,
        fetchImpl: async () => {
          calls++;
          return new Response(JSON.stringify(response), { status });
        },
      }),
      error => !error.message.includes("private provider response")
    );
    assert.equal(calls, 1);
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
