// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { validateWebhook } = require(process.argv[1] + "/validate_webhook.cjs");
const subscriptions = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const source = subscriptions[0];
const filters = Object.fromEntries(source.conditions.map(condition => [condition.filter, [condition.values[0]]]));
const delivery = { delivery_id: "signed-source-delivery", payload: { url: "https://api.example.com/issues/ISSUE-1", type: [source.connector.trigger], filters } };
const event = { action: source.dispatch.event_type, client_payload: { schema_version: 2, aw_context: { webhook: { event: source.event, deliveries: [delivery] } } } };
const env = { GITHUB_EVENT_NAME: "repository_dispatch", GH_AW_WEBHOOK_SUBSCRIPTIONS: JSON.stringify(subscriptions) };
assert.equal(validateWebhook(event, env).skipped, false);
for (const mutate of [
  value => (value.client_payload.aw_context.webhook.deliveries[0].payload.url = "https://evil.example/issues/ISSUE-1"),
  value => (value.client_payload.aw_context.webhook.deliveries[0].payload.filters.connector_scope_0 = ["OTHER"]),
  value => (value.client_payload.aw_context.webhook.deliveries[0].payload.type = ["other-trigger"]),
  value => (value.client_payload.aw_context.webhook.deliveries[0].payload.body = "unfiltered source content"),
]) {
  const invalid = structuredClone(event);
  mutate(invalid);
  assert.throws(() => validateWebhook(invalid, env));
}
