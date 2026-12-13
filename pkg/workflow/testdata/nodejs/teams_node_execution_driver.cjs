// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const plain = value => JSON.parse(JSON.stringify(value));
const response = (body, status = 200) => new Response(typeof body === "string" ? body : JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
const denied = new Proxy(
  {},
  {
    get() {
      throw new Error("Unexpected credential access");
    },
  }
);
const noFetch = async () => {
  throw new Error("Unexpected network access");
};
const readerEnv = { GH_AW_CONNECTOR_SECRET_TEAMS_GRAPH_READ_ACCESS_TOKEN: "fixture-graph-token" };
const writerEnv = { GH_AW_CONNECTOR_SECRET_TEAMS_BOT_ACCESS_TOKEN: "fixture-bot-token" };
const read = (operation, args, fetchImpl, env = readerEnv) => executeConnector(fixture.reader, "mcp", operation, args, { env, fetchImpl });
const write = (operation, args, options = {}) => executeConnector(fixture.writer, "safe-output", operation, args, { env: writerEnv, fetchImpl: noFetch, ...options });
async function main() {
  let calls = 0;
  const root = await read("get-channel-message", fixture.readArgs, async (url, init) => {
    calls++;
    const target = new URL(url);
    assert.equal(target.origin, "https://graph.microsoft.com");
    assert.equal(decodeURIComponent(target.pathname), "/v1.0/teams/" + fixture.readArgs.team + "/channels/" + fixture.readArgs.channel + "/messages/" + fixture.readArgs.thread);
    assert.equal(target.search, "");
    assert.equal(init.method, "GET");
    assert.equal(init.headers.Authorization, "Bearer fixture-graph-token");
    assert.equal(init.body, undefined);
    assert.equal(init.redirect, "manual");
    return response(fixture.message);
  });
  assert.equal(root.untrusted, true);
  assert.equal(root.data.id, fixture.readArgs.thread);
  assert.equal(root.data.author, fixture.message.from.user.id);
  assert.equal(JSON.stringify(root).includes("displayName"), false);
  assert.equal(calls, 1);
  await assert.rejects(
    read("get-channel-message", fixture.readArgs, async () => response({ ...fixture.message, id: "1730000000999" })),
    /request input/
  );
  await assert.rejects(read("get-channel-message", fixture.readArgs, async () => response({ ...fixture.message, id: 1730000000000 })));
  await assert.rejects(read("get-channel-message", fixture.readArgs, async () => response({ ...fixture.message, body: { content: 1, contentType: "text" } })));
  calls = 0;
  const rawReply = { id: "fixture-reply", from: { user: { displayName: "Fixture participant" } } };
  const replies = await read("list-channel-replies", fixture.readArgs, async (url, init) => {
    calls++;
    const target = new URL(url);
    assert.equal(target.origin, "https://graph.microsoft.com");
    assert.equal(target.searchParams.get("$top"), "20");
    assert.equal(target.searchParams.size, 1);
    assert.equal(init.method, "GET");
    assert.equal(init.headers.Authorization, "Bearer fixture-graph-token");
    return response({ value: [rawReply], "@odata.nextLink": "https://untrusted.example/next" });
  });
  assert.deepEqual(plain(replies.data), { replies: [rawReply] });
  assert.equal(calls, 1);
  for (const length of [65536, 65537]) {
    const body = '{"value":[]}' + " ".repeat(length - '{"value":[]}'.length);
    const result = read("list-channel-replies", fixture.readArgs, async () => response(body));
    if (length === 65536) await result;
    else await assert.rejects(result, /byte bound/);
  }
  const prepared = await write("reply-to-activity", fixture.writeArgs, { staged: true, env: denied });
  assert.deepEqual(plain(prepared), fixture.staged);
  for (const operation of ["reply-to-activity", "reply-with-review-card"]) {
    calls = 0;
    const result = await write(operation, fixture.writeArgs, {
      fetchImpl: async (url, init) => {
        calls++;
        const target = new URL(url);
        assert.equal(target.origin, "https://smba.trafficmanager.net");
        assert.equal(decodeURIComponent(target.pathname), "/teams/v3/conversations/" + fixture.writeArgs.conversation + "/activities/" + fixture.writeArgs.activity);
        assert.equal(target.search, "");
        assert.equal(init.method, "POST");
        assert.equal(init.headers.Authorization, "Bearer fixture-bot-token");
        const body = JSON.parse(init.body);
        assert.equal(body.type, "message");
        assert.equal(body.replyToId, fixture.writeArgs.activity);
        assert.equal(body.text, fixture.writeArgs.text);
        assert.equal(!!body.attachments, operation === "reply-with-review-card");
        if (body.attachments)
          assert.deepEqual(body.attachments, [
            {
              contentType: "application/vnd.microsoft.card.adaptive",
              content: { $schema: "http://adaptivecards.io/schemas/adaptive-card.json", type: "AdaptiveCard", version: "1.2", body: [{ type: "TextBlock", text: "Agentic workflow review", wrap: true }] },
            },
          ]);
        return response({ id: "fixture-sent-activity", extra: "omit" }, 201);
      },
    });
    assert.deepEqual(plain(result.data), { id: "fixture-sent-activity" });
    assert.equal(calls, 1);
    for (const text of ["", " \n", "x".repeat(4001)]) {
      await assert.rejects(write(operation, { ...fixture.writeArgs, text }, { env: denied }));
    }
    await write(operation, { ...fixture.writeArgs, text: "x".repeat(4000) }, { staged: true, env: denied });
    await write(operation, { ...fixture.writeArgs, text: "\u00e9".repeat(4000) }, { staged: true, env: denied });
    await write(operation, { ...fixture.writeArgs, text: "\u{1f600}".repeat(4000) }, { staged: true, env: denied });
    await assert.rejects(write(operation, { ...fixture.writeArgs, text: "\u00e9".repeat(4001) }, { staged: true, env: denied }));
    for (const id of ["", null, 123]) {
      await assert.rejects(write(operation, fixture.writeArgs, { fetchImpl: async () => response({ id }) }));
    }
    for (const length of [16384, 16385]) {
      const body = '{"id":"fixture-sent-activity"}' + " ".repeat(length - '{"id":"fixture-sent-activity"}'.length);
      const result = write(operation, fixture.writeArgs, { fetchImpl: async () => response(body) });
      if (length === 16384) await result;
      else await assert.rejects(result, /byte bound/);
    }
    calls = 0;
    await assert.rejects(
      write(operation, fixture.writeArgs, {
        fetchImpl: async () => {
          calls++;
          return response({}, 429);
        },
      }),
      /non-success/
    );
    assert.equal(calls, 1);
  }
  for (const field of ["conversation", "activity", "service-url"]) {
    await assert.rejects(write("reply-to-activity", { ...fixture.writeArgs, [field]: "unapproved" }, { env: denied }));
  }
  for (const field of ["team", "channel", "thread"]) {
    await assert.rejects(read("get-channel-message", { ...fixture.readArgs, [field]: "unapproved" }, noFetch, denied));
  }
  await assert.rejects(executeConnector(fixture.reader, "safe-output", "reply-to-activity", fixture.writeArgs, { env: denied, fetchImpl: noFetch }));
  await assert.rejects(executeConnector(fixture.writer, "mcp", "get-channel-message", fixture.readArgs, { env: denied, fetchImpl: noFetch }));
  process.stdout.write("Teams Node reads, replies, boundaries, and staging verified\n");
}
main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
