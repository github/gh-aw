# ADR-89381: Export Adoption Spans over OTLP behind an Opt-in Flag

**Date**: 2026-12-17
**Status**: Draft
**Deciders**: Unknown (automated draft from PR #89381 — review and finalize)

---

### Context

`gh aw logs --adoption` and `--retained` already compute safe-output delivery and adoption state. Results are written as JSON and local files, with a bounded, incremental lifecycle ledger (`lifecycle.jsonl`), but they never reach an OTLP backend. Teams that already receive `gh-aw` run and cost telemetry over OTLP (linked issue #89380 names Azure Monitor and Grafana) cannot query adoption next to runs and cost without writing their own converter.

The change must leave the adoption report and ledger unchanged on export failure, must not send actor identities or raw evidence to collectors, and must follow the `OTEL_EXPORTER_OTLP_*` conventions already present in the CLI (`pkg/cli/env_otel_probe.go`).

### Decision

We will add an opt-in `--adoption-otlp` flag to `gh aw logs`. It requires `--adoption`, also works with `--retained`, and cannot be combined with `--detector`. When set, it exports one `gh-aw.adoption` span per lifecycle record from live reports of the current collection; retained mode exports only records refreshed in that invocation. Specifically:

- **Configuration**: standard `OTEL_EXPORTER_OTLP_*` variables, where `OTEL_EXPORTER_OTLP_TRACES_*` takes precedence. The endpoint is validated by the existing `parseOTELTracesURL` logic. The protocol is `http/json` (default) or `http/protobuf`.
- **Span content**: correlation attributes (server, repository, run ID and attempt, workflow path, delivery ID, safe-output type) plus adoption and survival states. Actor logins, target URLs, and raw evidence are omitted.
- **Transport**: payloads are encoded in the CLI and sent in batches of up to 256 spans, each with a 10-second timeout subject to the command context. Redirects are not followed. The first failing batch stops the remaining batches and the warning reports confirmed exports.
- **Failure behavior**: export is best-effort. Errors print a warning to stderr and never change the report or the lifecycle ledger.

### Alternatives Considered

#### Alternative 1: Keep adoption in JSON and files; teams write their own converter

This is the status quo that issue #89380 asks to replace. It adds no CLI code, but every adopting team must maintain a converter from JSON or JSONL to OTLP, and the converter must re-implement the field mapping.

#### Alternative 2: Export on every collection by default

Unconditional export would avoid a flag. It would, however, send telemetry from users who have not configured a collector, add network calls and latency to every `logs` run, and change existing behavior. An opt-in flag avoids all three.

#### Alternative 3: Emit adoption as OTLP logs or metrics

Logs or metrics would need a separate query model and pipeline. The diff models each adoption item as one span whose start and end times equal its observation time, so adoption can sit in the same trace backend as run telemetry. This choice is inferred from the diff; the PR does not record that it was evaluated.

### Consequences

#### Positive
- Adoption can be queried in the same OTLP backend as run and cost telemetry, without a converter.
- Reuses existing endpoint validation and `OTEL_EXPORTER_OTLP_*` conventions, so operators configure one set of variables.
- Export failures cannot change the report or the ledger, so the flag is safe to add to existing collection jobs.
- Attributes exclude actor logins, target URLs, and raw evidence, which limits what reaches collectors.

#### Negative
- Repeated collections can export the same snapshot again. Deterministic IDs include the observation timestamp and exported attributes, but collector deduplication behavior varies.
- The OTLP encoding is hand-written for both JSON and protobuf. It must track the OTLP specification and has no retry or backoff. A failed batch aborts the rest of that collection's export, with only a warning.
- Under network restrictions, collector hosts must be added to the firewall allowlist manually. The flag adds egress.
- Spans include repository, workflow path, and run identifiers. Anyone with access to the collector can see them.

#### Neutral
- The PR does not modify `go.mod`. Protobuf encoding uses `google.golang.org/protobuf/encoding/protowire`, which is assumed to already be in the module graph; this is not verified from the diff alone.
- Only live reports are exported. Cached reports are skipped.

---

*ADR drafted from PR #89381 evidence. Review and finalize before changing status from Draft to Accepted.*
