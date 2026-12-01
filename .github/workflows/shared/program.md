---
engine:
  id: program
  display-name: Program
  description: Deterministic TypeScript or JavaScript program run in the agent sandbox without a model (experimental)
  experimental: true
  detection-engine: copilot
  mcp: false
  behaviors:
    capabilities:
      program: true
      auto-mcp-cli: true
    execution:
      command-name: node
      step-name: Run program
    harness-script: |
      require("./program_runner.cjs").run();
---

<!--
# Program engine (experimental)

Runs the workflow's `program:` file instead of prompting a model:

```yaml
engine:
  id: program
imports:
  - shared/program.md
program: programs/dispatcher.ts
```

`program:` is a TypeScript or JavaScript file relative to the workflow
directory. The compiler forwards it, repository-relative, as GH_AW_PROGRAM.

The program runs inside the agent sandbox (AWF) with the agent's security
model: the read-only job token, no secrets, no model credentials and the
workflow's `network:` allowlist. It produces effects only through the CLIs on
PATH, and the unchanged `safe_outputs` job commits them:

- `safeoutputs <tool> '<json>'` stages safe outputs; add `--json` to print the
  raw JSON-RPC response body.
- `work-queue <tool> '<json>'` stages work-queue intents (`tools.work-queue`).
- `gh` reads GitHub through the read-only gh-proxy.

A program must end with `safeoutputs noop` or a real safe output, unless it
stages work-queue intents as a queue-scoped dispatcher. A program that emits
nothing is reported like an agent that emits nothing.

TypeScript runs through Node.js type stripping: erasable syntax only, no
`enum`, `namespace` or constructor parameter properties.

The program file is repository code read from the checked-out ref and is
trusted exactly as much as code an agent would run from that checkout.
Threat detection stays on through `detection-engine: copilot`; set
`safe-outputs.threat-detection: false` to run without any model.

See https://github.github.com/gh-aw/reference/programs/.
-->
