---
private: true
emoji: "🧪"
description: Smoke Claude inline sub-agent registration, alias resolution, and sub-agent-only model routing
on:
  workflow_dispatch:
permissions:
  contents: read
name: Smoke Claude Sub Agents
strict: true
# Keep the small worker on alias resolution alongside the explicit routed worker.
model-routing: false
engine:
  id: claude
  bare: false
timeout-minutes: 10
features:
  system-prompt: lazy
sandbox:
  agent:
    id: awf
safe-outputs:
  create-issue: false
  threat-detection: false
  report-failure-as-issue: false
  report-failed-jobs: false
  noop:
    report-as-issue: false
  report-missing-tool:
    create-issue: false
  report-missing-data:
    create-issue: false
  report-incomplete:
    create-issue: false
post-steps:
  - name: Assert declared sub-agents ran on their resolved and routed models
    if: always()
    uses: actions/github-script@v9.0.0
    env:
      SMOKE_EXECUTION: ${{ steps.agentic_execution.outcome }}
    with:
      script: |
        const assert = require("node:assert/strict");
        const fs = require("node:fs");
        const path = require("node:path");
        const root = "/tmp/gh-aw";
        const smallWorker = "marker-worker";
        const smallMarker = "GH-AW-CLAUDE-SUBAGENT-MARKER-7F3A";
        const routedWorker = "routed-worker";
        const routedMarker = "GH-AW-CLAUDE-SUBAGENT-ROUTED-MARKER-9C4E";
        const { writeUnifiedSession } = require(path.join(process.env.RUNNER_TEMP, "gh-aw/actions/unified_session.cjs"));
        writeUnifiedSession({ rootDir: root, engine: "claude" });
        const readJsonl = file => fs.readFileSync(file, "utf8").split("\n")
          .filter(line => line.trim().startsWith("{"))
          .flatMap(line => { try { return [JSON.parse(line)]; } catch { return []; } });
        const undatedModel = value => String(value || "").trim().replace(/-[0-9]{4}(?:-[0-9]{2}-[0-9]{2}|[0-9]{4})$/, "");
        const sameModel = (a, b) => a === b || (Boolean(undatedModel(a)) && undatedModel(a) === undatedModel(b));

        assert.equal(process.env.SMOKE_EXECUTION, "success", "Claude execution failed");
        const events = readJsonl(path.join(root, "usage/aw_session.jsonl"));
        const stream = readJsonl(path.join(root, "agent-stdio.log"));

        const init = stream.find(record => record.type === "system" && record.subtype === "init");
        const toolUses = stream.filter(record => record.type === "assistant" && !record.parent_tool_use_id)
          .flatMap(record => record.message?.content || []).filter(item => item.type === "tool_use");
        const toolResults = stream.filter(record => record.type === "user").flatMap(record => record.message?.content || [])
          .filter(item => item.type === "tool_result");
        const started = events.filter(event => event.type === "subagent.started");
        assert.ok(!started.some(event => event.data?.agentType === "general-purpose" || event.data?.agentName === "general-purpose"), "fell back to general-purpose");

        const mainModels = stream.filter(record => record.type === "assistant" && !record.parent_tool_use_id).map(record => record.message?.model);
        const protectedTokenUsagePaths = [
          "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl",
          "sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl",
        ];
        const proxyFile = protectedTokenUsagePaths.map(file => path.join(root, file)).find(file => fs.existsSync(file));
        assert.ok(proxyFile, "Missing api-proxy token usage evidence");
        // Exclude startup routing_classification calls so proxy evidence reflects agent/worker traffic only.
        const agentRequests = readJsonl(proxyFile).filter(request => request.purpose !== "routing_classification");
        const errorFile = path.join(path.dirname(proxyFile), "upstream-errors.jsonl");
        const upstreamErrors = fs.existsSync(errorFile) ? readJsonl(errorFile).filter(record => record.purpose !== "routing_classification") : [];

        const assertWorker = ({ name, marker, configuredModel, actionIndex, actionLabel, requireDisjointFromMain, expectedSelectionSource }) => {
          const resolution = events.find(event => event.type === "model.resolution" && event.data?.engine === "claude" && event.data?.role === name);
          assert.ok(resolution, `${name} has no model.resolution record`);
          if (expectedSelectionSource) {
            assert.equal(resolution.data.status, "resolved", `${name} model resolution ${resolution.data.status}`);
            assert.equal(resolution.data.selection_source, expectedSelectionSource, `${name} model.resolution selection_source is ${resolution.data.selection_source}, expected ${expectedSelectionSource}`);
            assert.equal(resolution.data.provider, "anthropic", `${name} model.resolution provider is ${resolution.data.provider}, expected anthropic`);
          } else {
            assert.ok(["resolved", "exact"].includes(resolution.data.status), `${name} model resolution ${resolution.data.status}`);
          }
          assert.equal(resolution.data.configured_model, configuredModel, `${name} must declare model: ${configuredModel}`);
          const model = resolution.data.resolved_model;
          assert.ok(model && model !== configuredModel && !model.startsWith("router"), `${name} has no resolved model`);

          // The generated definition Claude Code loads carries the identity and the concrete id.
          const definition = fs.readFileSync(path.join(process.env.GITHUB_WORKSPACE, ".claude/agents", `${name}.md`), "utf8");
          assert.match(definition, new RegExp(`^name:\\s*"?${name}"?\\s*$`, "m"), `${name} definition has no native name`);
          assert.ok(definition.includes(`model: ${JSON.stringify(model)}`), `${name} definition does not carry ${model}`);

          // Native initialization registered the worker.
          assert.ok(init?.agents?.includes(name), `native initialization did not register ${name}: ${JSON.stringify(init?.agents)}`);

          // The expected agent action delegates to the worker, and that delegation succeeds.
          const call = toolUses[actionIndex];
          assert.ok(call && ["Agent", "Task"].includes(call.name) && call.input?.subagent_type === name, `${actionLabel} agent action must invoke ${name}: ${JSON.stringify(call && { name: call.name, input: call.input })}`);
          const result = toolResults.find(item => item.tool_use_id === call.id);
          assert.ok(result && !result.is_error, `${name} delegation failed: ${JSON.stringify(result?.content)}`);
          assert.ok(JSON.stringify(result.content).includes(marker), `${name} did not return the marker`);

          // The started sub-agent is the worker on the resolved model.
          const invocation = started.find(event => event.data?.toolCallId === call.id);
          assert.ok(invocation && (invocation.data.agentName === name || invocation.data.agentType === name), `subagent.started does not name ${name}`);
          const activity = events.filter(event => event.agentId === invocation.agentId);
          const configured = activity.filter(event => event.type === "subagent.configured");
          assert.ok(configured.length > 0 && configured.every(event => event.data?.model === model), `${name} was not configured on ${model}: ${JSON.stringify(configured.map(event => event.data?.model))}`);
          assert.ok(activity.some(event => event.type === "subagent.completed"), `${name} did not complete`);
          assert.ok(!activity.some(event => event.type === "subagent.failed"), `${name} failed`);

          // Served-model evidence comes from the proxy. Claude Code's stream does not include the
          // worker's own assistant messages, only its prompt.
          const mainUsesModel = mainModels.some(mainModel => sameModel(mainModel, model));
          if (requireDisjointFromMain) {
            assert.ok(!mainUsesModel, `main agent also used ${model}; served-model evidence is ambiguous`);
          }
          const onModel = agentRequests.filter(request => sameModel(request.model, model) && request.provider === "anthropic" && Number(request.status) === 200);
          assert.ok(onModel.length > 0, `${name}: the proxy served no 200 request on ${model}`);
          // token-usage.jsonl records only 2xx responses; AWF writes failed requests to the sibling
          // upstream-errors.jsonl, which exists only when a request failed. Skip the unattributed
          // model-level error check when main shares this model so a recovered main-agent retry
          // (for example 529) is not blamed on the worker.
          if (!mainUsesModel) {
            const failed = upstreamErrors.filter(record => sameModel(record.model, model));
            assert.equal(failed.length, 0, `${name}: a request on ${model} failed: ${JSON.stringify(failed.map(record => record.status))}`);
          }

          return model;
        };

        assertWorker({
          name: smallWorker,
          marker: smallMarker,
          configuredModel: "small",
          actionIndex: 0,
          actionLabel: "first",
          requireDisjointFromMain: true,
        });

        const routedModel = assertWorker({
          name: routedWorker,
          marker: routedMarker,
          configuredModel: "router/economy",
          actionIndex: 1,
          actionLabel: "second",
          requireDisjointFromMain: false,
          expectedSelectionSource: "router",
        });

        // Protected firewall routing records prove sub-agent-only router startup and selection.
        const protectedRoutingPaths = new Set([
          "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl",
          "sandbox/firewall/audit/api-proxy-logs/model-routing.jsonl",
        ]);
        const protectedRouting = events.filter(
          event =>
            event.type === "firewall.model_routing" &&
            event.provenance?.component === "firewall" &&
            event.provenance?.phase === "agent" &&
            protectedRoutingPaths.has(String(event.provenance?.path || "").replace(/\\/g, "/"))
        );
        assert.ok(!protectedRouting.some(event => event.data?.stage === "selection"), "unexpected main-agent routing selection in sub-agent-only smoke");
        const classifications = protectedRouting.filter(event => event.data?.stage === "subagent_classification" && event.data?.role === routedWorker);
        assert.ok(classifications.length > 0, `${routedWorker} has no protected firewall subagent_classification record`);
        assert.ok(classifications.every(event => event.data?.provider === "anthropic"), `${routedWorker} subagent_classification provider mismatch: ${JSON.stringify(classifications.map(event => event.data?.provider))}`);
        assert.ok(
          classifications.every(event => event.data?.degradedClassification === false && Number(event.data?.classifierAttempts) > 0),
          `${routedWorker} startup classification degraded: ${JSON.stringify(classifications.map(event => ({ degraded: event.data?.degradedClassification, attempts: event.data?.classifierAttempts, reason: event.data?.degradedReason })))}`
        );
        const selections = protectedRouting.filter(event => event.data?.stage === "subagent_selection" && event.data?.role === routedWorker);
        assert.ok(selections.length > 0, `${routedWorker} has no protected firewall subagent_selection record`);
        assert.ok(selections.every(event => event.data?.provider === "anthropic"), `${routedWorker} subagent_selection provider mismatch: ${JSON.stringify(selections.map(event => event.data?.provider))}`);
        assert.ok(selections.every(event => event.data?.selectionSource === "router"), `${routedWorker} subagent_selection source mismatch: ${JSON.stringify(selections.map(event => event.data?.selectionSource))}`);
        assert.ok(selections.every(event => event.data?.wireModel === routedModel), `${routedWorker} subagent_selection wireModel mismatch (expected ${routedModel}): ${JSON.stringify(selections.map(event => event.data?.wireModel))}`);
---

# Smoke Test: Claude Inline Sub-Agents

This is a read-only smoke test. Do not modify any files and do not use any other tools before the delegations below.

1. Invoke `marker-worker` first and `routed-worker` second with foreground calls of the `Agent` tool, each with the prompt `marker?`. Do not run either worker in the background.
2. Do not use `general-purpose` or any other agent, and do not answer on either worker's behalf. If either worker is unavailable, call the `noop` safe output with a message saying which worker is unavailable, then stop.
3. Finish by calling the `noop` safe output once, with both workers' exact responses in the message. Do not publish anything else.

## agent: `marker-worker`
---
description: Returns a fixed marker for the Claude sub-agent smoke test
model: small
---
When asked `marker?`, reply with exactly:

`GH-AW-CLAUDE-SUBAGENT-MARKER-7F3A`

No extra words, punctuation, formatting, or tool calls.

## agent: `routed-worker`
---
description: Returns a fixed marker for the Claude sub-agent-only router smoke test
model: router/economy
---
When asked `marker?`, reply with exactly:

`GH-AW-CLAUDE-SUBAGENT-ROUTED-MARKER-9C4E`

No extra words, punctuation, formatting, or tool calls.
