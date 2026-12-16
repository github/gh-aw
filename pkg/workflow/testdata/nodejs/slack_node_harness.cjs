// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
let calls = 0;
const env = input.staged
  ? new Proxy(
      {},
      {
        get() {
          throw new Error("staging resolved credentials");
        },
      }
    )
  : {
      GH_AW_CONNECTOR_SECRET_SLACK_READ_TOKEN: "fixture-reader",
      GH_AW_CONNECTOR_SECRET_SLACK_WRITE_TOKEN: "fixture-writer",
    };
const fetchImpl = async (url, init) => {
  calls++;
  assert.equal(input.staged, false);
  const parsed = new URL(url);
  assert.equal(parsed.origin, "https://slack.com");
  assert.equal(init.redirect, "manual");
  assert.equal(init.credentials, "omit");
  if (input.capability === "mcp") {
    assert.equal(init.headers.Authorization, "Bearer fixture-reader");
    assert.equal(init.method, "GET");
    assert.equal(parsed.pathname, "/api/conversations.replies");
    assert.deepEqual(Object.fromEntries(parsed.searchParams), {
      channel: "C123ABC456",
      ts: "1515449522.000016",
      limit: "15",
    });
  } else {
    assert.equal(init.headers.Authorization, "Bearer fixture-writer");
    assert.equal(init.method, "POST");
    assert.equal(parsed.pathname, "/api/chat.postMessage");
    assert.equal(parsed.search, "");
    assert.deepEqual(JSON.parse(init.body), {
      channel: "C123ABC456",
      thread_ts: "1515449522.000016",
      text: input.arguments.text,
      reply_broadcast: false,
      unfurl_links: false,
      unfurl_media: false,
      mrkdwn: false,
      parse: "none",
    });
  }
  return new Response(input.response, { status: input.status, headers: { "content-type": "application/json" } });
};
executeConnector(input.plan, input.capability, input.operation, input.arguments, { env, fetchImpl, staged: input.staged })
  .then(result => process.stdout.write(JSON.stringify({ result, calls })))
  .catch(error => {
    process.stdout.write(JSON.stringify({ error: error.message, calls }));
    process.exitCode = 1;
  });
