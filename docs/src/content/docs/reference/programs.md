---
title: Programs
description: Run a deterministic TypeScript or JavaScript program in the agent sandbox with the experimental program engine.
---

> [!WARNING]
> The `program` engine is experimental. Its definition, harness and CLI contract may change without notice.

The `program` engine runs a deterministic TypeScript or JavaScript file instead of prompting a model. Import its definition, select it with `engine.id`, and name the file with the top-level `program:` field:

```aw wrap title=".github/workflows/smoke-program.md"
---
on: workflow_dispatch
permissions:
  contents: read
  copilot-requests: write # threat detection
engine:
  id: program
imports:
  - shared/program.md
program: programs/smoke-program.mts
safe-outputs:
  noop:
---

Record that the program ran.
```

Use programs for workflow components that need no model, such as work-queue dispatchers and producers.

## Execution and security model

A program runs in the `agent` job, inside the agent sandbox ([AWF](/gh-aw/reference/sandbox/)), with exactly the security model of an agent:

- the job's read-only permissions, no secrets, no model credentials, and the workflow's [`network:`](/gh-aw/reference/network/) allowlist;
- effects only through [safe outputs](/gh-aw/reference/safe-outputs/) and [work-queue](/gh-aw/reference/work-queue/) intents, staged in the sandbox and committed by the trusted `safe_outputs` job;
- the standard threat detection and conclusion pipeline. The definition sets `detection-engine: copilot`, so threat detection needs Copilot authentication (`copilot-requests: write`) unless the workflow sets `safe-outputs.threat-detection: false`.

The compiler adds no program-specific jobs, permissions or credentials. The markdown body is compiled into the prompt file as usual, but the program does not read it.

## Program file

`program:` is a path relative to the workflow's directory, at most 256 bytes, with plain segments (no `..` or hidden directories), ending in `.ts`, `.mts`, `.cts`, `.js`, `.mjs` or `.cjs`. The file must exist at compile time; the compiler passes its repository-relative path to the harness as `GH_AW_PROGRAM`. At run time the harness reads the file from the checked-out repository, so edits take effect without recompiling, and refuses a path that resolves outside the workspace, including through symlinks.

The program is repository code at the checked-out ref. It is trusted exactly as much as code an agent would run from that checkout.

The harness runs the file with Node.js 24 and preserves its exit code: a non-zero exit fails the agent job, which is reported like an agent failure. TypeScript runs through Node.js type stripping, so only erasable syntax is supported: no `enum`, `namespace` or constructor parameter properties. Use `.mts`/`.mjs` for ES modules and `.cts`/`.cjs` for CommonJS.

## Program API

There is no SDK. A program uses the same command-line tools an agent uses, all on `PATH`:

| Command | Purpose |
| --- | --- |
| `safeoutputs <tool> '<json>'` | Stage a safe output enabled under `safe-outputs`, for example `safeoutputs noop '{"message":"done"}'`. `safeoutputs --help` lists the tools. |
| `work-queue <tool> '<json>'` | Read the queue snapshot and stage work-queue intents (`tools.work-queue`). |
| `gh` | Read GitHub through the read-only proxy. |

Add `--json` to a `safeoutputs` or `work-queue` call to print the raw JSON-RPC response body. Tool results are in `result.content[0].text`; a failed call sets `error` or `result.isError`. A small helper covers most programs:

```ts
import { execFileSync } from "node:child_process";

function call(cli: string, tool: string, args: object): any {
  const body = JSON.parse(execFileSync(cli, [tool, JSON.stringify(args), "--json"], { encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] }));
  if (body.error || body.result?.isError) throw new Error(`${cli} ${tool} failed: ${JSON.stringify(body)}`);
  const text = body.result?.content?.[0]?.text;
  return text ? JSON.parse(text) : undefined;
}
```

A program must end with `safeoutputs noop` or another safe output. A program that emits nothing is reported exactly like an agent that emits nothing. Dispatcher programs that stage work-queue intents are queue-scoped and, like agentic dispatchers, need no `noop`.

## Work-queue dispatcher

A dispatcher program reads the activation snapshot, submits Work, and requests worker dispatches. The `safe_outputs` job commits the staged intents exactly as for an agentic dispatcher.

```aw wrap title=".github/workflows/queue-dispatcher.md"
---
on:
  schedule: every 6 hours
permissions:
  contents: read
engine:
  id: program
imports:
  - shared/program.md
program: programs/queue-dispatcher.mts
tools:
  work-queue: true
safe-outputs:
  threat-detection: false
  dispatch-workflow:
    workflows: [queue-worker]
    max: 3
---

Keep the default pool stocked and start up to three workers.
```

```ts title=".github/workflows/programs/queue-dispatcher.mts"
import { execFileSync } from "node:child_process";

function call(cli: string, tool: string, args: object): any {
  const body = JSON.parse(execFileSync(cli, [tool, JSON.stringify(args), "--json"], { encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] }));
  if (body.error || body.result?.isError) throw new Error(`${cli} ${tool} failed: ${JSON.stringify(body)}`);
  return JSON.parse(body.result.content[0].text);
}

const pool = "default";
const state = call("work-queue", "work_queue_read", { pool, limit: 8 });
if ((state.counts.available ?? 0) === 0) {
  call("work-queue", "work_queue_submit", { nodes: [{ pool, payload: { task: "refresh", day: new Date().toISOString().slice(0, 10) } }] });
}
call("work-queue", "work_queue_dispatch_next", { pool, max_claims: 3, max_dispatches: 3 });
```

See [Work queue](/gh-aw/reference/work-queue/) for pools, payloads, worker profiles and dispatch limits.
