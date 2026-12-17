const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { executeConnector } = require(process.argv[2]);
const { plan, entity } = JSON.parse(readFileSync(0, "utf8"));
const args = { namespace: "default", component: "payments" };

async function main() {
  const noAccess = new Proxy({}, { get: () => assert.fail("invalid inputs must not access credentials") });
  for (const invalid of [{ ...args, namespace: "other" }, { ...args, component: "other" }, { ...args, component: "../payments" }, { ...args, component: 123 }, { namespace: "default" }, { ...args, url: "https://evil.invalid" }]) {
    await assert.rejects(
      executeConnector(plan, "mcp", "get-component", invalid, {
        env: noAccess,
        fetchImpl: () => assert.fail("invalid inputs must not contact the provider"),
      })
    );
  }
  let body = entity;
  const options = {
    env: { GH_AW_CONNECTOR_SECRET_BACKSTAGE_CATALOG_READ_TOKEN: "fixture-token" },
    fetchImpl: async (url, init) => {
      assert.equal(url, "https://backstage.example.com/api/catalog/entities/by-name/component/default/payments");
      assert.equal(init.method, "GET");
      assert.equal(new Headers(init.headers).get("authorization"), "Bearer fixture-token");
      return new Response(body, { status: 200 });
    },
  };
  const result = await executeConnector(plan, "mcp", "get-component", args, options);
  assert.equal(result.untrusted, true);
  assert.deepEqual({ ...result.data }, { namespace: "default", component: "payments", type: "service", lifecycle: "production", owner: "group:default/payments" });
  for (const invalid of [
    entity.replace('"name":"payments"', '"name":"other"'),
    entity.replace('"namespace":"default"', '"namespace":"other"'),
    entity.replace('"kind":"Component"', '"kind":"Resource"'),
    entity.replace('"type":"service"', '"type":"website"'),
    entity.replace('"owner":"group:default/payments"', '"owner":42'),
    entity.replace('"owner":"group:default/payments"', '"owner":null'),
    "{",
    "x".repeat(65537),
  ]) {
    body = invalid;
    await assert.rejects(executeConnector(plan, "mcp", "get-component", args, options));
  }
  console.log("backstage parity passed");
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
