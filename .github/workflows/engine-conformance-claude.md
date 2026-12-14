---
name: Engine Conformance Claude
description: Run the shared configuration conformance suite with Claude Code.
on:
  workflow_dispatch:
permissions:
  contents: read
strict: true
inlined-imports: true
timeout-minutes: 10
max-turns: 30
# Include headroom for the engine's initial context and subsequent tool turns.
max-ai-credits: 50
engine:
  id: claude
  env:
    ENGINE_CONFORMANCE_SENTINEL: conformance-claude
tools:
  work-queue:
    worker: true
    require-assignment: true
imports:
  - uses: shared/engine-conformance.md
    with:
      engine-id: claude
  - shared/engine-conformance-worker.md
---

Execute the imported engine configuration conformance suite once.
