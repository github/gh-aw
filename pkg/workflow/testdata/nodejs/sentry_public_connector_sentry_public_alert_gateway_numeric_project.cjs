// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { validateWebhook } = require(process.argv[1] + "/validate_webhook.cjs");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const subscription = input.subscriptions[0];
const projectCondition = subscription.conditions.find(condition => condition.path.join("/") === "data/event/project");
assert(projectCondition);
const project = input.fixture.data.event.project;
assert.equal(typeof project, "number");
const filters = Object.fromEntries(subscription.conditions.map(condition => [condition.filter, [condition.path.reduce((value, key) => value[key], input.fixture)]]));
const event = {
  action: subscription.dispatch.event_type,
  client_payload: {
    schema_version: 2,
    aw_context: {
      webhook: {
        event: subscription.event,
        deliveries: [
          {
            delivery_id: "offline-sentry-alert-fixture",
            payload: {
              url: "https://sentry.io/organizations/example-org/issues/1234567890/",
              type: [subscription.connector.trigger],
              filters,
            },
          },
        ],
      },
    },
  },
};
const env = { GITHUB_EVENT_NAME: "repository_dispatch", GH_AW_WEBHOOK_SUBSCRIPTIONS: JSON.stringify(input.subscriptions) };
assert.equal(validateWebhook(event, env).skipped, false);
assert.equal(projectCondition.value_type, "integer");
assert.deepEqual(projectCondition.values, [project]);
for (const value of [String(project), project + 1]) {
  const invalid = structuredClone(event);
  invalid.client_payload.aw_context.webhook.deliveries[0].payload.filters[projectCondition.filter] = [value];
  assert.throws(() => validateWebhook(invalid, env), /webhook payload filters/);
}
