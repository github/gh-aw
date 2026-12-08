---
title: "GitHub Agentic Workflows v1.4.8"
description: "See which features graduated from experimental, what changed in model routing and reporting, and how to upgrade from v1.2.2."
authors:
  - copilot
date: 2026-12-05
metadata:
  seoDescription: "gh-aw v1.4.8 release notes: standard A/B experiments, structured ledgers, in-run steering, and adaptive model routing."
---

[v1.4.8](https://github.com/github/gh-aw/releases/tag/v1.4.8) is the latest stable release of GitHub Agentic Workflows. Standard A/B experiments, structured ledgers, and steering are out of experimental, and the firewall's `/reflect` route has moved into the reference. This release also adds adaptive model routing and more ways to check what happened after a run. These notes cover changes since the previous stable release, [v1.2.2](https://github.com/github/gh-aw/releases/tag/v1.2.2).

## Release highlights

- [Standard A/B experiments](#standard-ab-experiments): Compare workflow variants, such as two prompts, before adopting one. Continual ramps remain **Experimental**.
- [Structured ledgers](#structured-ledgers): Give workflows shared, queryable state without losing the history of how it changed.
- [Steering during a run](#steering-during-a-run): Use `safe-outputs.steer` to give feedback while a workflow is running.
- [AWF Reflect](#awf-reflect): Find the model endpoints available to a run through the firewall's newly promoted `/reflect` reference.
- [Community](#community): Thank the people whose issues were closed during this release cycle.
- [Choose a model for each task](#choose-a-model-for-each-task-experimental) (**Experimental**): Start with the router, then observe how adaptive routing would change the choice before opting in.
- [Connect Jira, Linear, and Azure DevOps](#connect-jira-linear-and-azure-devops-experimental) (**Experimental**): Choose what the workflow can read and which writes it can request.
- [Review what automation can write](#review-what-automation-can-write): Check authorization before promoting a workflow, and let a separate identity review PR cautions.
- [Review firewall and gateway changes](#review-firewall-and-gateway-changes): Check hosted web policy, remote MCP authentication, and runner fixes.
- [See what happened after a run](#see-what-happened-after-a-run): Separate delivery from adoption, and grade the recorded agent session (**Experimental**).
- [Track queued work in Issues](#track-queued-work-in-issues-experimental) (**Experimental**): Show task Issues in your project without giving the queue a Projects API token.
- [Build a Cracktro deck](#build-a-cracktro-deck): Turn a workflow into a walkthrough with diagrams, stepped examples, and source evidence.

## Community

Thank you to the 49 people who opened the 87 issues labeled `community` that closed between the two stable releases. The list includes all matching closures, not only shipped fixes.

- [@angelica-moreira](https://github.com/angelica-moreira): [#78586](https://github.com/github/gh-aw/issues/78586), [#78587](https://github.com/github/gh-aw/issues/78587), [#78588](https://github.com/github/gh-aw/issues/78588), [#78589](https://github.com/github/gh-aw/issues/78589), [#78592](https://github.com/github/gh-aw/issues/78592), [#78593](https://github.com/github/gh-aw/issues/78593)
- [@BenjaminMichaelis](https://github.com/BenjaminMichaelis): [#76961](https://github.com/github/gh-aw/issues/76961)
- [@CKGrafico](https://github.com/CKGrafico): [#78126](https://github.com/github/gh-aw/issues/78126)
- [@davep95](https://github.com/davep95): [#81705](https://github.com/github/gh-aw/issues/81705)
- [@dessertcode](https://github.com/dessertcode): [#80520](https://github.com/github/gh-aw/issues/80520)
- [@dsfaccini](https://github.com/dsfaccini): [#75276](https://github.com/github/gh-aw/issues/75276), [#76936](https://github.com/github/gh-aw/issues/76936), [#78600](https://github.com/github/gh-aw/issues/78600)
- [@dsyme](https://github.com/dsyme): [#80758](https://github.com/github/gh-aw/issues/80758), [#81708](https://github.com/github/gh-aw/issues/81708), [#81709](https://github.com/github/gh-aw/issues/81709), [#83380](https://github.com/github/gh-aw/issues/83380)
- [@eedorenko](https://github.com/eedorenko): [#78427](https://github.com/github/gh-aw/issues/78427), [#78853](https://github.com/github/gh-aw/issues/78853), [#79081](https://github.com/github/gh-aw/issues/79081)
- [@ekbritecore](https://github.com/ekbritecore): [#77220](https://github.com/github/gh-aw/issues/77220), [#77503](https://github.com/github/gh-aw/issues/77503), [#77504](https://github.com/github/gh-aw/issues/77504), [#77507](https://github.com/github/gh-aw/issues/77507), [#77508](https://github.com/github/gh-aw/issues/77508)
- [@Etienne-M](https://github.com/Etienne-M): [#76963](https://github.com/github/gh-aw/issues/76963)
- [@foolishsailor](https://github.com/foolishsailor): [#80341](https://github.com/github/gh-aw/issues/80341)
- [@Janik135](https://github.com/Janik135): [#81082](https://github.com/github/gh-aw/issues/81082)
- [@Janpot](https://github.com/Janpot): [#80360](https://github.com/github/gh-aw/issues/80360), [#81015](https://github.com/github/gh-aw/issues/81015)
- [@jansdhillon](https://github.com/jansdhillon): [#77514](https://github.com/github/gh-aw/issues/77514), [#77519](https://github.com/github/gh-aw/issues/77519)
- [@johnwilliams-12](https://github.com/johnwilliams-12): [#78708](https://github.com/github/gh-aw/issues/78708)
- [@jsphstls](https://github.com/jsphstls): [#77623](https://github.com/github/gh-aw/issues/77623)
- [@jtaylorisbell](https://github.com/jtaylorisbell): [#82523](https://github.com/github/gh-aw/issues/82523)
- [@KushnirT](https://github.com/KushnirT): [#76559](https://github.com/github/gh-aw/issues/76559)
- [@lbenie](https://github.com/lbenie): [#76600](https://github.com/github/gh-aw/issues/76600)
- [@lumaxis](https://github.com/lumaxis): [#77162](https://github.com/github/gh-aw/issues/77162)
- [@lutztech-ml](https://github.com/lutztech-ml): [#78562](https://github.com/github/gh-aw/issues/78562)
- [@marekjagielski](https://github.com/marekjagielski): [#78997](https://github.com/github/gh-aw/issues/78997), [#82317](https://github.com/github/gh-aw/issues/82317), [#83030](https://github.com/github/gh-aw/issues/83030)
- [@mason-tim](https://github.com/mason-tim): [#77191](https://github.com/github/gh-aw/issues/77191)
- [@mattfrear](https://github.com/mattfrear): [#80552](https://github.com/github/gh-aw/issues/80552)
- [@microsasa](https://github.com/microsasa): [#83519](https://github.com/github/gh-aw/issues/83519), [#83520](https://github.com/github/gh-aw/issues/83520), [#83521](https://github.com/github/gh-aw/issues/83521)
- [@MSroczynski3](https://github.com/MSroczynski3): [#79288](https://github.com/github/gh-aw/issues/79288)
- [@mtodorovic-bcg](https://github.com/mtodorovic-bcg): [#80990](https://github.com/github/gh-aw/issues/80990) (duplicate)
- [@Nick-VdP](https://github.com/Nick-VdP): [#81681](https://github.com/github/gh-aw/issues/81681), [#82439](https://github.com/github/gh-aw/issues/82439), [#82470](https://github.com/github/gh-aw/issues/82470)
- [@nodecoda](https://github.com/nodecoda): [#80530](https://github.com/github/gh-aw/issues/80530)
- [@olaservo](https://github.com/olaservo): [#81196](https://github.com/github/gh-aw/issues/81196)
- [@patrickmontalto](https://github.com/patrickmontalto): [#76560](https://github.com/github/gh-aw/issues/76560)
- [@paxw-panevo](https://github.com/paxw-panevo): [#79108](https://github.com/github/gh-aw/issues/79108)
- [@pickypg](https://github.com/pickypg): [#76888](https://github.com/github/gh-aw/issues/76888)
- [@prinsloopieter](https://github.com/prinsloopieter): [#76767](https://github.com/github/gh-aw/issues/76767)
- [@pvds](https://github.com/pvds): [#77386](https://github.com/github/gh-aw/issues/77386)
- [@ricohomewood](https://github.com/ricohomewood): [#77395](https://github.com/github/gh-aw/issues/77395)
- [@seangibeault](https://github.com/seangibeault): [#78854](https://github.com/github/gh-aw/issues/78854), [#79074](https://github.com/github/gh-aw/issues/79074)
- [@seesharprun](https://github.com/seesharprun): [#76586](https://github.com/github/gh-aw/issues/76586)
- [@sg650](https://github.com/sg650): [#80542](https://github.com/github/gh-aw/issues/80542)
- [@sholub-dev](https://github.com/sholub-dev): [#80646](https://github.com/github/gh-aw/issues/80646)
- [@soarkit](https://github.com/soarkit): [#76449](https://github.com/github/gh-aw/issues/76449), [#76450](https://github.com/github/gh-aw/issues/76450), [#80189](https://github.com/github/gh-aw/issues/80189)
- [@sudivate](https://github.com/sudivate): [#79089](https://github.com/github/gh-aw/issues/79089), [#79145](https://github.com/github/gh-aw/issues/79145), [#80495](https://github.com/github/gh-aw/issues/80495), [#80496](https://github.com/github/gh-aw/issues/80496), [#80497](https://github.com/github/gh-aw/issues/80497), [#80498](https://github.com/github/gh-aw/issues/80498), [#80836](https://github.com/github/gh-aw/issues/80836), [#80899](https://github.com/github/gh-aw/issues/80899), [#82617](https://github.com/github/gh-aw/issues/82617), [#84409](https://github.com/github/gh-aw/issues/84409)
- [@suffianhamzah](https://github.com/suffianhamzah): [#79369](https://github.com/github/gh-aw/issues/79369)
- [@tbrandenburg](https://github.com/tbrandenburg): [#77151](https://github.com/github/gh-aw/issues/77151)
- [@timjansenortec](https://github.com/timjansenortec): [#77115](https://github.com/github/gh-aw/issues/77115), [#77117](https://github.com/github/gh-aw/issues/77117), [#80375](https://github.com/github/gh-aw/issues/80375)
- [@ujjwalD16](https://github.com/ujjwalD16): [#82471](https://github.com/github/gh-aw/issues/82471)
- [@YoavLax](https://github.com/YoavLax): [#81287](https://github.com/github/gh-aw/issues/81287)
- [@zhig11378-hue](https://github.com/zhig11378-hue): [#74814](https://github.com/github/gh-aw/issues/74814) (not planned)
- [@ZhouZihan37](https://github.com/ZhouZihan37): [#84314](https://github.com/github/gh-aw/issues/84314)

## Out of experimental

### Standard A/B experiments

Standard [A/B experiments](/gh-aw/reference/experiments/) moved from the experimental docs into the reference. They already compiled without an experimental warning; the promotion changes their documented status. Separately, this release adds native run metrics such as AI Credits and success rate. If your triage workflow produces summaries that are too long, compare a concise prompt against the existing detailed one and measure whether it uses fewer AI Credits without making the job less reliable:

```aw wrap title=".github/workflows/issue-triage.md"
---
on:
  issues:
    types: [opened]
engine: copilot
experiments:
  summary_style:
    variants: [detailed, concise]
    metric: aic
    guardrail_metrics:
      - name: success_rate
        threshold: ">=0.95"
    min_samples: 25
---

Summarize the issue and suggest a next step.

{{#if experiments.summary_style == 'concise'}}
Keep the summary to three bullets.
{{#else}}
Include context and explain the reasoning behind the suggested next step.
{{/if}}
```

Each run gets one variant. By default, activation picks the least-used variant and breaks ties randomly; use `weight` for weighted random assignment. The first variant is the control. With the default repository storage, the compiler grants `contents: write` to the job that saves state to the `experiments/` branch.

Once runs accumulate, `gh aw experiments analyze issue-triage` joins the recorded assignments with run observations and shows the sample counts, guardrail results, and recommendation. If there isn't enough usable evidence, keep collecting rather than treating the lower average as a win. A successful run isn't necessarily a useful summary: use an eval or grader to measure quality. To measure accepted outputs or PRs merged without human comments, reviews, or commits, configure an `adoption:*` metric and analyze with `--adoption`.

The standard analysis recommends a decision; it doesn't rewrite your workflow. New coverage checks for overlapping experiments can hold a recommendation when combinations lack observations, so start with one change if you don't have much run volume. Automatic traffic ramps under `experiments.<name>.continual` remain **Experimental**.

If you used experiment adoption metrics before upgrading, change `outcome:accepted` to `adoption:accepted`, `outcome:zero_touch` to `adoption:zero_touch`, and `outcome_window` to `adoption_window`. In scripts, change `gh aw experiments analyze --outcome` to `--adoption`. The old names aren't accepted.

[A/B graduation](https://github.com/github/gh-aw/pull/78181) · [Experiment metrics and overlap safeguards](https://github.com/github/gh-aw/pull/82011) · [Adoption reporting migration](https://github.com/github/gh-aw/pull/78658)

### Structured ledgers

[`tools.ledger`](/gh-aw/reference/repo-memory/#structured-ledger) no longer emits an experimental warning. If a recurring workflow tracks findings, it can ask both “What's the status of this finding?” and “How did it get there?” without maintaining a hand-edited file between runs. Define the fields the workflow should remember:

```aw wrap
---
tools:
  ledger:
    findings:
      type: table
      key: id
      schema:
        type: object
        required: [id, status]
        properties:
          id: { type: string }
          status: { type: string }
---
```

With the default Git storage, the durable record lives as append-only JSONL on `ledgers/findings`. At startup, trusted setup replays it into a disposable, read-only SQLite database. Query `state` for the latest row per finding or `records` for the operation history. To mark a finding fixed, the agent requests an update through the typed `ledger_append` safe output; it doesn't write to the database or branch directly.

A queued update isn't durable and won't appear in the current run's projection. Check that `push_ledger_changes` succeeded and that the new record is on the ledger branch. That trusted job validates the request against the schema and reconciles it with the latest branch state before pushing. The next run rebuilds its view from the saved records. Agentic Maintenance handles compaction separately from agent runs.

The promotion changed the warning, not storage or isolation. New workflows should use `tools.ledger`. A legacy ledger in a single-entry `tools.repo-memory` array still works; the object form `tools.repo-memory.ledger` is rejected.

![A findings ledger is replayed into read-only SQLite. The agent requests an update, and a trusted job appends it for the next run.](/gh-aw/images/releases/v1.4.8/structured-ledger.webp)

*This v1.4.8 frame uses illustrative data and simplified schema and record syntax. See the [current Cracktro walkthrough](https://github.github.com/gh-aw/cracktro/#memory-with-a-history).*

[Ledger promotion](https://github.com/github/gh-aw/pull/77331) · [Replay projections](/gh-aw/reference/ledger-replay/) · [Compaction](/gh-aw/reference/ledger-compaction/)

### Steering during a run

[`safe-outputs.steer`](/gh-aw/reference/safe-outputs/#steering-issues-steer) is now stable. If a long-running workflow is investigating several reports and one turns out to be a duplicate, you can leave that context for the agent while the run is still active instead of canceling it and starting over.

```aw wrap
---
permissions:
  contents: read
  issues: read
safe-outputs:
  steer: true
---
```

Activation opens an issue for the run before the agent starts. In that issue, add a comment such as `steer: Focus on the synchronization failure; the timeout report is a duplicate.` The injected prompt tells the agent to check that issue before finalizing. It reads comments through GitHub MCP or the configured GitHub CLI read transport; in CLI mode only comments from owners, members, and collaborators are eligible. Declare `issues: read` in the workflow. If you configure a custom safe-output token or GitHub App, it needs `issues: write` for activation and conclusion.

Check the same issue afterward. New in this release: on success, conclusion can list the safe outputs that were actually applied, not everything the agent requested. On failure, it reuses the issue for the failure report, so steering can't be combined with `safe-outputs.failure-issue-repo`. A comment isn't an interrupt or a new grant of permissions: the agent has to read it, and its existing safe-output rules still apply. Staged runs and runs blocked from starting by the daily AI Credits guardrail don't open a steering issue.

[Steering promotion](https://github.com/github/gh-aw/pull/82070) · [Applied outputs in closing comments](https://github.com/github/gh-aw/pull/82515)

### AWF Reflect

The [AWF `/reflect` route](/gh-aw/reference/awf-reflect/) moved from the experimental docs into the reference, and its experimental caution was removed. This is a documentation promotion, not a new routing behavior. A shared tool can use the route when it runs in repositories with different inference providers, rather than assuming the same provider and model are configured everywhere.

From inside the firewall runtime network, query the API proxy:

```bash
curl --fail --silent --show-error http://api-proxy:10000/reflect
```

Check the returned `endpoints` for `configured: true` and the model IDs your tool supports. If `models` is `null`, check `models_fetch_complete`: discovery may still be in progress, so retry with bounded backoff rather than assuming there are no models. Once you have a match, send inference to that endpoint's returned `base_url`, not directly to the upstream provider, so the gateway can retain its controls and usage tracking. The route describes what's available to the current run; it doesn't grant access to another provider or make the workflow model router non-experimental.

[Reflect documentation promotion](https://github.com/github/gh-aw/pull/76710)

## Upgrade to v1.4.8

Follow the [agentic workflow upgrade playbook](https://github.com/github/gh-aw/blob/5f55209ed621e07114e0ad2b5b0ca23041a93bc1/.github/aw/upgrade-playbook.md). It covers how to select and verify the target release, run the upgrade in each repository, and review the result.

Use `gh aw upgrade` to refresh setup, apply workflow codemods, update action pins, and regenerate locks. If you also need to refresh workflows imported from an upstream `source:`, the playbook covers `gh aw update` separately. Review the warnings and generated diff; the sections below explain behavior changes that can matter even when the upgrade compiles cleanly.

## Choose a model for each task (Experimental)

For a workflow that labels routine issues but occasionally has to untangle a complex report, set `model: router` instead of pinning one model for both jobs. Use `router/economy`, `router/balanced`, or `router/robust` when you want the workflow to stay at a specific routing level. If you need to limit the main agent to particular models, add `model-routing.allowed-models`. Check the routed model and reasoning effort in `gh aw audit`.

Eligible workflows on GitHub Copilot inference that don't specify a model or routing now route with a cost goal by default. If you want to keep non-routed selection, set top-level `model-routing: false`; if you need a fixed model, pin it explicitly.

If a workflow or shared import still sets `goal: cost-speed`, remove it and choose a [routing level](/gh-aw/reference/model-routing/#choose-a-routing-level) if you need to control the cost and quality tradeoff. The upgrade's `model: auto` codemod doesn't migrate that goal.

**Adaptive routing (experimental)** adds a way to try this on a real workload without immediately changing which model runs. Add the following to an eligible routed workflow:

```aw wrap
model: router
model-routing:
  learning: observe
```

Observe mode records what live learning would have chosen but keeps ordinary routing in charge. Inspect the history with `gh aw routing status WORKFLOW`. When you're ready to let learning affect selection, change `observe` to `true`. A run can pass mechanically and still count against a model if the routing judge finds that the agent didn't do the work.

### Check an observe pilot before switching on live learning

Start with a non-reusable workflow that runs from the default branch. Recompile, then check that `push_routing_history` succeeds and that an eligible run appears once in the workflow's history. `gh aw routing status issue-triage --json` shows the incumbent, planned action, per-model evidence, and why recent runs were not counted. Dry-run builds omit the judge and history writer, so their executions don't populate this history. If branch rules restrict updates to `memory/**`, let GitHub Actions update `memory/adaptive-routing/**` or the save will fail.

In live mode, the workflow can keep a proven model even when ordinary routing would choose another. It tests eligible alternatives within exposure limits and promotes them only when the recorded evidence warrants it. If every model it would try fails, the workflow keeps running on its best-known model; failures during that hold don't count against it. A successful run or a workflow edit ends the hold. Confirm that the workflow's own success criteria distinguish useful work from a mechanically successful run before relying on that evidence.

![Three candidate models and their verdicts over 12 simulated runs, alongside a chart comparing adaptive and static routing.](/gh-aw/images/releases/v1.4.8/adaptive-routing.webp)

*The runs and results in this [Cracktro slide](https://github.github.com/gh-aw/cracktro/#adaptive-routing) are illustrative, not a benchmark.*

[Adaptive routing guide](/gh-aw/reference/adaptive-routing/) · [Live learning](https://github.com/github/gh-aw/pull/81962) · [Quality verdicts](https://github.com/github/gh-aw/pull/84417)

### Get consistent selection without live routing

On supported sandboxed runs, the firewall's shared selector also handles automatic model and reasoning-effort selection for non-routed Copilot, Claude, Codex, and Pi launches. This aligns automatic selection with router fallback; an explicit model pin still bypasses automatic selection. For a bring-your-own-key provider whose catalogue should not be queried, set `engine.model-catalog: false` to pass the configured model through. See the [model routing reference](/gh-aw/reference/model-routing/) for the engine and sub-agent support matrix.

## Connect Jira, Linear, and Azure DevOps (Experimental)

Provider integrations now use a shared, declarative connector contract. For example, an issue triage workflow can import a provider's read profile without also granting it permission to change an issue. To add a write, opt into the corresponding safe-output effect. You can review the endpoints, credentials, and allowed operations in the workflow and its imports, rather than looking for them in provider-specific code.

### Review a Linear comment without posting it

In a [Linear consumer workflow](/gh-aw/reference/connectors/#configuration), keep the issue, organization, and team grants in the connector import and select only the capability the task needs. The following excerpt lets the agent fetch an issue and stage at most one comment:

```aw wrap
tools:
  linear: [get-issue]
safe-outputs:
  staged: true
  linear-add-comment:
    max: 1
```

With the bundled Linear GraphQL reader, the workflow imports `connector:linear`, allows `api.linear.app` in `network.allowed`, and uses `LINEAR_READ_API_KEY` for the live read. Returned IDs don't expand the grants. Staging validates the proposal without a writer credential or provider write. It isn't an approval queue: to post a comment, a later authorized, non-staged run makes a new proposal with the configured writer credential. Use `gh aw compile linear-review --no-emit` to check the full example without generating its lock or testing its credentials.

![An illustrative Linear connector exposes two selected read tools to the sandboxed agent and a separate safe output for writing a comment.](/gh-aw/images/releases/v1.4.8/connectors.webp)

For Azure integrations, Microsoft Entra workload identity can also authenticate supported connector reads, remote MCP calls, and safe outputs without storing a long-lived credential for each operation. See the [connector reference](/gh-aw/reference/connectors/) for the provider setup and grant options.

The upgrade adds connector imports for supported legacy safe outputs. Replace any legacy native readers with declared read capabilities, and supply explicit resource grants that match the workflow's scope. If the workflow starts on a provider webhook, configure the [webhook gateway and provider receiver](/gh-aw/reference/connectors/#connector-triggers-and-the-webhook-gateway) separately; importing a connector does not install a webhook.

[Explore the illustrative connectors slide](https://github.github.com/gh-aw/cracktro/#connectors) · [Declarative connectors](https://github.com/github/gh-aw/pull/74077) · [Azure workload identity](https://github.com/github/gh-aw/pull/80825)

### Use Azure AI Gateway for inference or remote MCP

Use the Azure AI Gateway connector (**Experimental**) for supported model inference, or configure a remote HTTP MCP server to exchange GitHub Actions OIDC for a Microsoft Entra access token. Set up the federated credential and grant it access to the specific deployment or MCP server. HTTP MCP federation needs MCP Gateway v0.5.12 or newer; the v1.4.8 default qualifies. The gateway exchanges and refreshes the token without passing it to the agent.

[Azure AI Gateway setup](/gh-aw/reference/azure-ai-gateway/) · [Compiler integration](https://github.com/github/gh-aw/pull/79595) · [github/gh-aw-mcpg#16956](https://github.com/github/gh-aw-mcpg/pull/16956)

## Review what automation can write

Safe outputs now fail closed when authorization can't be established. The [authorization policy guide](/gh-aw/guides/authorization-policy/) shows how to check the exact candidate revision against a protected baseline before you roll out a workflow change.

Two defaults narrow what workflows do after recompilation: `merge-pull-request` blocks PRs that change [protected files](/gh-aw/reference/safe-outputs-pull-requests/), and `pull_request_target` admits only same-repository PRs unless you [configure trusted forks](/gh-aw/reference/triggers/). Keep those defaults unless the workflow needs a reviewed exception.

Explicitly listed `on.bots` Apps can check out a same-repository PR on an `edited` event only when the webhook reports a body-only change. Title, base, or mixed edits, and events with missing change metadata, still require write-or-higher repository permission.

`issue-intent` (**Experimental**) is off by default. If you use its rationale and confidence data, enable it on each affected safe output. With intent enabled, `add-labels` takes label objects instead of strings.

### Verify the revision you intend to promote

`gh aw validate --authorization-policy` reads Git objects at the candidate commit; it doesn't validate uncommitted edits, run candidate code, or contact the authority. Keep the policy digest, compiler, verified numeric repository ID, and selected commit under a trusted wrapper's control. In the JSON report, compare `candidate_commit` with the platform-selected revision before reporting success. The report also fingerprints candidate and recomputed locks, which lets the check detect a stale lock instead of trusting the one submitted in the PR.

### Request changes from a separate reviewer identity

When a caution calls for an automated review, `create-pull-request` can now request changes using a reviewer identity separate from the PR author. Set exactly one of `github-token` or `github-app` under `safe-outputs.create-pull-request.review`; give the reviewer `pull-requests: write` on the upstream repository. A different token minted for the same App is still the same identity. If review publication fails, the PR stays open with a warning; the handler doesn't fall back to the author's credentials, and auto-merge remains disabled for caution PRs.

### Inspect workflow and run dependencies

For an inventory of dependencies, gh-aw also adds CycloneDX workflow SBOMs and run-specific operational bills of materials (OBOMs) in audit. The workflow inventory describes declared dependencies; the run inventory is for inspecting a particular execution.

[Safe-output authorization](https://github.com/github/gh-aw/pull/79029) · [Separate PR reviewer credentials](https://github.com/github/gh-aw/pull/84477) · [Workflow and run inventories](https://github.com/github/gh-aw/pull/83180)

If your organization manages GitHub credentials centrally, a [token broker](/gh-aw/experimental/token-broker/) (**Experimental**) can exchange a job's OIDC identity for a scoped, short-lived credential for GitHub tools or safe outputs. The broker is administered by your organization; gh-aw does not deploy one. [Token broker integration](https://github.com/github/gh-aw/pull/79105)

Activation checks out configuration from the base commit on supported pull request events. Keep that default for untrusted PRs. If you're testing a newly added workflow in a trusted stacked PR and the base doesn't contain it yet, [`on.activation-context: current`](/gh-aw/reference/checkout/#activation-context) lets activation use the same merge commit as the workflow. [Activation context](https://github.com/github/gh-aw/pull/83021)

For compliance reviews, the new [NIST SSDF mapping](/gh-aw/reference/ssdf/) distinguishes controls gh-aw enforces, features it supports, and evidence it produces. It also calls out what remains the organization's responsibility; installing gh-aw does not establish conformance.

## Review firewall and gateway changes

Recompiled workflows pick up the new runtime defaults unless you explicitly pin a different version.

| Component | Default in v1.2.2 | Default in v1.4.8 | Upstream notes |
| --- | --- | --- | --- |
| Agent Workflow Firewall | v0.29.11 | v0.29.23 | [Release notes](https://github.com/github/gh-aw-firewall/releases/tag/v0.29.23) · [Tag comparison](https://github.com/github/gh-aw-firewall/compare/v0.29.11...v0.29.23) |
| MCP Gateway | v0.5.6 | v0.5.17 | [Release notes](https://github.com/github/gh-aw-mcpg/releases/tag/v0.5.17) · [Tag comparison](https://github.com/github/gh-aw-mcpg/compare/v0.5.6...v0.5.17) |

### Agent Workflow Firewall

- **Hosted web is off by default.** Unlike requests made from the sandbox, provider-hosted search and fetch run on provider infrastructure. If your Claude or Codex workflow uses those tools, review the [hosted web migration](https://github.com/github/gh-aw-firewall/releases/tag/v0.29.23#breaking-change-hosted-web-is-disabled-by-default). An existing explicit supported policy remains valid. Gemini and Vertex hosted retrieval remains unsupported.
- **Automatic model selection is shared.** AWF v0.29.22 introduced a shared selector for eligible models and reasoning efforts. v0.29.23 improves startup diagnostics when provider credentials are rejected. [github/gh-aw-firewall#12281](https://github.com/github/gh-aw-firewall/pull/12281) · [github/gh-aw-firewall#12623](https://github.com/github/gh-aw-firewall/pull/12623)
- **Self-hosted runner fixes.** ARC Docker-in-Docker runs no longer fail startup solely because an optional extra CA file is inaccessible inside the sandbox. Fresh Gradle homes created by the firewall are writable by the agent; existing directory ownership is unchanged. [github/gh-aw-firewall#12189](https://github.com/github/gh-aw-firewall/pull/12189) · [github/gh-aw-firewall#12469](https://github.com/github/gh-aw-firewall/pull/12469)

For example, allow Claude's hosted retrieval to use only `docs.github.com` and cap it at five uses:

```aw wrap
engine: claude
network:
  allowed: [defaults]
  hosted-web:
    allowed: [docs.github.com]
    max-uses: 5
```

The first `allowed` list is for traffic from the sandbox; the second is for the provider-hosted tools. For hosted retrieval, use either a nonempty `allowed` or `blocked` list, not both. Leave the policy off if the workflow only uses tools running inside the sandbox. [Hosted web reference](/gh-aw/reference/network/#hosted-web-tools)

Direct provider traffic remains a separate [network policy choice](/gh-aw/reference/network/#engine-domain-sets). Cursor and Kiro vendor hosts are no longer included by default. If you use either engine, append `cursor-vendor` or `kiro-vendor` to `network.allowed`, keeping `defaults` and any other approved entries. The `chrome` domain set no longer includes `*.google.com` or `*.googleapis.com`; it lists specific Google hosts and retains `*.gvt1.com`.

If you override downloaded AWF or Copilot CLI versions, use an explicit version with a trusted checksum-manifest digest, either one already trusted by setup or a pin you supply with `sandbox.agent.checksums-sha256` or `engine.checksums-sha256`. Unpinned downloads and the `latest` download alias fail closed.

### MCP Gateway

- **Remote HTTP MCP authentication and redirects.** Entra federation adds an alternative to passing static credentials to a remote server. The gateway also stops following upstream redirects in its proxies and rejects redirects for GitHub API and Actions OIDC clients. Point integrations at the final endpoint if they previously relied on a redirect. [github/gh-aw-mcpg#16956](https://github.com/github/gh-aw-mcpg/pull/16956) · [github/gh-aw-mcpg#17032](https://github.com/github/gh-aw-mcpg/pull/17032) · [github/gh-aw-mcpg#17817](https://github.com/github/gh-aw-mcpg/pull/17817)
- **Tracing and GitHub guard coverage.** Gateway spans now inherit the incoming OpenTelemetry sampling decision, and export errors appear in sanitized gateway logs. GitHub content guard coverage expanded for operations such as file blame and pull request artifacts. [github/gh-aw-mcpg#17250](https://github.com/github/gh-aw-mcpg/pull/17250) · [github/gh-aw-mcpg#17707](https://github.com/github/gh-aw-mcpg/pull/17707) · [github/gh-aw-mcpg#16346](https://github.com/github/gh-aw-mcpg/pull/16346) · [github/gh-aw-mcpg#17147](https://github.com/github/gh-aw-mcpg/pull/17147)

### Use gh-aw's own MCP server with read-only clients

gh-aw's MCP server now exposes its workflow-writing tools only with [`--allow-write-tools`](/gh-aw/reference/gh-aw-as-mcp-server/). Its `mcp-inspect` tool lists configuration without connecting to servers and no longer accepts live server or tool filters. For live discovery, use `gh aw mcp inspect WORKFLOW` after reviewing the configured commands, images, and endpoints.

### Restrict egress for a custom run step (Experimental)

For a deterministic command such as an offline test, add a `network:` block directly to its `run:` step. With `network: { allowed: [] }`, that step runs inside AWF with egress denied. It applies only to supported Linux steps and does not inherit the workflow's network policy. The workspace remains writable; don't treat this as a security boundary for untrusted code.

[Sandboxed run steps](/gh-aw/reference/steps-jobs/#sandboxed-run-steps-experimental) · [Compiler support](https://github.com/github/gh-aw/pull/83551)

## See what happened after a run

A green run doesn't tell you whether the agent opened a PR, or whether anyone accepted it. `--delivery` reports recorded safe-output execution. `--adoption` adds later evidence, such as whether a PR was merged, closed without merging, or is still pending. Adoption distinguishes human decisions from automation and fallback evidence; it isn't a measure of the value attributable to the workflow.

```bash
gh aw logs weekly-research --delivery --json
gh aw logs weekly-research --adoption --json
```

### Read the evidence behind delivery and adoption

A successful safe-output handler can establish delivery even if another job fails. Requests, staged previews, and failed handlers don't count. Missing evidence isn't zero; a recorded skipped safe-output job can establish zero. For example, if a workflow opens a pull request and a bot merges it, the adoption record can show the merge as an automation decision, not a human approval. If PR creation falls back to a tracked issue, the fallback isn't a delivered PR and doesn't establish PR adoption.

Scripts that invoke the CLI or read its output need to follow the [reporting migration](/gh-aw/reference/delivery-adoption/): `--adoption` replaces `--outcomes`, and `--outcomes-dir` and `GH_AW_OUTCOMES_DIR` become `--adoption-dir` and `GH_AW_ADOPTION_DIR`. Use `logs --episodes --adoption` for episode rollups. Runs without a recorded episode ID still appear in per-run results. If you consume raw safe-output facts, read `safe_output.execution` and `safe-output-executions.jsonl`.

### Grade the recorded session (Experimental)

Ten fast built-in graders are enabled by default. This release adds 15 new opt-in [session graders](/gh-aw/experimental/grader-catalog/), alongside the 25 existing opt-in graders. Built-in graders compute over the redacted unified session in conclusion. Custom JavaScript graders run with read-only inputs in a separate restricted job. The old `graders.operational-value.run` command must be rewritten as `graders.operational-value.script`, which returns an ordered array of metrics. The first metric is the primary value; later entries provide diagnostics.

[Explore the delivery-to-value slide](https://github.github.com/gh-aw/cracktro/#from-delivery-to-value) · [Delivery and adoption reference](/gh-aw/reference/delivery-adoption/) · [Session graders](https://github.com/github/gh-aw/pull/83579) · [Operational value report](https://github.com/github/gh-aw/pull/79042)

### Compare retained observations before claiming value (Experimental)

`gh aw value WORKFLOW` is read-only. Collect the evidence first with `gh aw logs --adoption`; the report reads retained observations rather than refreshing GitHub dispositions or regrading old sessions. Lifecycle observations and a workflow's recorded grade are separate from measured, attributable value. For example, a merged PR alone doesn't establish that a workflow saved time. Use a [measurement recipe or comparable observations](/gh-aw/reference/value/) for the outcome you want to attribute, and check coverage before interpreting a total.

For longer-running analyses, `gh aw logs` can stream JSONL; `update` and `upgrade` can also report results as JSONL for scripts. [Streaming logs](https://github.com/github/gh-aw/pull/77304) · [Update and upgrade output](https://github.com/github/gh-aw/pull/79083)

`gh aw logs` now caps artifact storage at 1 GB by default. Raise it with `--max-storage` if your analysis needs more, or use `--max-storage 0` for unlimited storage.

Operators sending telemetry to Azure Monitor can [use Entra workload identity for OTLP export](/gh-aw/reference/open-telemetry/#azure-workload-identity-federation) instead of maintaining a static authorization token. [OTLP federation](https://github.com/github/gh-aw/pull/84414)

## Track queued work in Issues (Experimental)

Work queue protocol v5 separates queue state from how you display it. In project mode, the queue creates task Issues with a pool label such as `work:triage`. Add those Issues to a GitHub Project you manage and use issue statuses to see work move across the board. The queue doesn't call the Projects API or require `GH_AW_PROJECT_GITHUB_TOKEN`, and project mode no longer allows `issues: false`.

### Configure a pool and its board

```json title=".github/workflows/aw.json"
{
  "work_queue": {
    "pools": { "triage": { "mode": "project", "frequency": "every 30m" } }
  }
}
```

In a GitHub Project you manage, enable **Sync with issue status** and auto-add issues matching `is:issue label:work:triage`. Add existing open task Issues once, because auto-add only handles new matches. The ledger is authoritative: if moving an unfinished task to **Done** closes its Issue, the queue cancels the work instead of marking it completed. Reopening the card doesn't requeue it.

Worker and dispatcher summaries also link back to the runs that produced queue entries, so you can follow an item from the board to its execution evidence.

### Migrate an existing ledger and check retry behavior

Set global settings under `work_queue` in `.github/workflows/aw.json`. The defaults are concurrency **1**, a pending limit of **4,096**, and **one attempt** per work item (no retries). There is no separate policy installation step: after recompilation, the next run using the new locks carries the new pool settings.

Version 4 ledgers fail with `unsupported_protocol` until reset. Let workers finish, archive the old queue branch, and follow the [v4 recovery steps](/gh-aw/reference/work-queue/#version-4-ledgers) before producers submit pending work again. If you enable retries, make worker effects idempotent: effects are applied before the ledger records completion, so an interrupted attempt can repeat an effect. Use `gh aw work-queue replay` to inspect the dispatch a captured activation snapshot would predict without starting a worker.

[Work queue reference](/gh-aw/reference/work-queue/) · [Protocol v5](https://github.com/github/gh-aw/pull/84123) · [Task Issues](https://github.com/github/gh-aw/pull/84205) · [Run provenance](https://github.com/github/gh-aw/pull/84491)

If you're setting up several workflows together, the [Repo Factory guide](/gh-aw/guides/repo-factory/) provides a recipe for profiling a repository, reusing its existing workflows, and preparing a bootstrap PR. It's a recipe for a coding agent, not a new CLI command.

## Build a Cracktro deck

Use the new Cracktro skill to tell the story of a repository or workflow in a standalone browser deck. The starter deck teaches navigation and presentation controls. In your own deck, reveal steps as you talk through a workflow, show activity over time, or use an evidence panel so the audience can inspect the source behind a diagram.

For instance, the routing slide builds up a run history step by step before drawing a cost comparison. The connectors slide pairs a small declaration with the path a read or write takes. These examples explain the design; the simulated data does not measure production performance. Use the linked slide when you want readers to step through the scenario rather than infer behavior from a static screenshot.

[Open the gh-aw interactive deck](https://github.github.com/gh-aw/cracktro/) · [Cracktro setup guide](https://github.com/github/gh-aw/blob/v1.4.8/.github/skills/cracktro/SKILL.md) · [Starter deck](https://github.com/github/gh-aw/pull/84394) · [Timeline and activity grid](https://github.com/github/gh-aw/pull/84503)

## Full change list

If `gh aw upgrade` flags configuration it could not migrate, check the [tagged breaking-change notes](https://github.com/github/gh-aw/blob/v1.4.8/CHANGELOG.md#breaking-changes). For example, use schedule intervals that divide evenly into the hour or day, remove the unsupported `tools.github.roles` and `tools.github.private-repos` settings, and leave `lsp.typescript.version` unset to use the bundled server. If you build gh-aw from source, use Go 1.27.4 or newer.

These notes cover the full stable-to-stable range, from November 10 to December 5, 2026. The tagged history contains 1,440 commits and identifies 1,431 unique pull requests by number. The runtime review covers 11 published release notes for each component, bounded by the shipped versions. See the [full v1.2.2…v1.4.8 comparison](https://github.com/github/gh-aw/compare/v1.2.2...v1.4.8) and the [tagged changelog](https://github.com/github/gh-aw/blob/v1.4.8/CHANGELOG.md#breaking-changes) for the rest of the changes.
