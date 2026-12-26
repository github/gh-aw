---
private: true
emoji: "🧪"
description: Smoke test to validate --allow-host-service-ports with Redis service container
on:
  schedule: every 2 days
  slash_command:
    name: smoke-service-ports
    strategy: centralized
    events: [issues, issue_comment, pull_request, pull_request_comment]
  workflow_dispatch:
  status-comment: true
permissions:
  copilot-requests: write
  contents: read
  issues: read
  pull-requests: read
name: Smoke Service Ports
engine:
  id: pi
  fallback-models:
    - copilot/gpt-5.6-luna
    - copilot/claude-haiku-5.5
model: copilot/gpt-5.3-codex
strict: true
sandbox:
  agent:
    runtime: docker-sudo-iptables
services:
  redis:
    image: redis:7@sha256:44960b3100c48159a66d28c18b0588c193492e25f7551d60e51dd464fc3eca5b
    ports:
      - 6379:6379
    options: >-
      --health-cmd "redis-cli ping"
      --health-interval 10s
      --health-timeout 5s
      --health-retries 5
network:
  allowed:
    - defaults
    - github
tools:
  bash:
    - "*"
evals:
  - id: redis_ping
    question: Does the output show a PONG response from the Redis service at host.docker.internal port 6379?
  - id: redis_roundtrip
    question: Does the output show that GET smoke_test returned the exact service-ports-ok value written by SET?
  - id: redis_info
    question: Does the output show Redis server information retrieved from the host service rather than merely claiming connectivity?
safe-outputs:
    allowed-domains: [default-safe-outputs]
    add-comment:
      hide-older-comments: true
      max: 2
    messages:
      footer: "> 🔌 *Service ports validation by [{workflow_name}]({run_url})*{ai_credits_suffix}{history_link}"
      run-started: "🔌 [{workflow_name}]({run_url}) started on this {event_type}. Testing Redis connectivity."
      run-success: "✅ [{workflow_name}]({run_url}) finished. The PASS or FAIL result for each Redis check is in its comment or run summary."
      run-failure: "❌ Service ports validation {status}. [{workflow_name}]({run_url}) could not confirm Redis connectivity. Review the run logs for the failing Redis check."
timeout-minutes: 5
imports:
  - shared/otlp.md
  - shared/token-telemetry-check.md
  - shared/reporting.md
  - uses: shared/session-artifact-check.md
    with:
      session-artifact: agent-stdio
---

# Smoke Test: Service Ports (Redis)

**Purpose:** Validate that the `--allow-host-service-ports` feature works end-to-end. This workflow uses `runtime: docker-sudo-iptables` so the compiler can configure AWF to allow traffic to the Redis service port.

**IMPORTANT:** Inside AWF's sandbox, you must connect to services via `host.docker.internal` (not `localhost`). The service containers run on the host, and AWF routes traffic through the host gateway. Since the workflow maps port 6379:6379, port 6379 should work. Keep all outputs concise.

## Required Tests

1. **Redis PING**: Run `redis-cli -h host.docker.internal -p 6379 ping` or `echo PING | nc host.docker.internal 6379` and verify the response contains `PONG`.

2. **Redis SET/GET**: Write a value to Redis and read it back:
   - `redis-cli -h host.docker.internal -p 6379 SET smoke_test "service-ports-ok"`
   - `redis-cli -h host.docker.internal -p 6379 GET smoke_test`
   - Verify the returned value is `service-ports-ok`

3. **Redis INFO**: Run `redis-cli -h host.docker.internal -p 6379 INFO server | head -5` to verify we can query Redis server info.

## Output Requirements

Report the results through the safe output appropriate for the trigger:

- For issue, pull request, issue-comment, or pull-request-comment triggers, use `add_comment` to post a concise comment on the triggering item with:
  - Each test with a pass/fail status
  - Overall status: PASS or FAIL
  - Note whether `redis-cli` was available or if `nc`/netcat was used as fallback
- For `schedule` or `workflow_dispatch` triggers, use `noop` with the same pass/fail summary in its `message`. Do not call `add_comment` for these events; there is no triggering item to target.

Example comment:
```
## Service Ports Smoke Test (Redis)

| Test | Status |
|------|--------|
| Redis PING | ✅ PONG received |
| Redis SET/GET | ✅ Value round-tripped |
| Redis INFO | ✅ Server info retrieved |

**Result:** 3/3 tests passed ✅
```

For a scheduled or manually dispatched run, include the test results and overall PASS/FAIL status in the `noop` message.