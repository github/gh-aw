# ADR-86942: Validate Connector Trigger Configuration with Connector-Declared Schemas

**Date**: 2026-12-11
**Status**: Draft
**Deciders**: pelikhan (PR author)
**Related**: [PR #86942](https://github.com/github/gh-aw/pull/86942); Connector Specification v1.6.0, section 8.1 (`docs/src/content/docs/specs/connector-specification.md`); `.github/aw/connectors.md`

## Context

A connector declares triggers under `connectors.<alias>.triggers`. A consumer workflow selects them under `on:`, either as a bare name, a list, or a mapping. Before this change, the compiler checked the trigger name and the shape of mapping selections against the trigger's declared `filters`. Any other option key failed as unknown. A connector had no way to require trigger configuration, such as a project key, without adding connector-specific rules to the compiler's built-in workflow schema.

Forces:

- Configuration errors must fail at compile time, with the YAML location and the JSON Pointer path, and must not write a lock file.
- Diagnostics must never echo configuration values. Values may be sensitive.
- Failure IDs must stay stable across values and across qualified and gateway syntax, so recurring failures can be counted across compile attempts.
- Agents need a concise repair prompt. The compiler must treat that prompt as data and never execute or interpret it.
- Schemas must be bounded in size and must resolve only locally. Remote `$ref` must not cause the compiler to fetch external content.
- Downstream tooling (CAO) needs parsed trigger configuration in the generated manifest, but not the schema or the prompt.

Unknown from the PR evidence: no real provider connector in this PR declares `configSchema`. The specification example is synthetic. The PR does not show CAO consuming `connector_configs`, and it contains no benchmark for per-compile schema compilation.

## Decision

1. **Optional `configSchema`.** A trigger MAY declare a JSON Schema (draft 2020-12). It validates the entire YAML subtree under the selected trigger name. Its serialized size is at most 16 KiB. Only local `#` references are allowed; a remote `$ref` fails. Null selections (bare, list, or null-valued) validate as `null`. Mapping selections validate the complete mapping, including filter keys.
2. **Optional `remediation`.** A trigger MAY declare a literal repair prompt of at most 4 KiB. It requires `configSchema` and MUST NOT contain `${{`.
3. **Compile-time diagnostics.** A violation reports its YAML line and column, JSON Pointer path, violated keyword, and schema path. Messages derive only from schema constraints and never echo values. Each trigger reports at most 32 violations. Each violation carries a stable ID, `GHAW-CTC-` plus 12 hex characters, derived from connector ID, trigger, violation path, and schema path. The compiler prints the remediation prompt once per connector trigger, without executing it. The compile fails, with no lock file and no failure manifest. The structured payload appears as `connector_remediation` in `gh aw compile --json`.
4. **Compiler-owned config.** On success, non-filter options are frozen into the compiler-owned `config` field of the trigger in the `ConnectorSpec`. Authors MUST NOT declare `config`. The parsed values are also written to `connector_configs` in the `gh-aw-manifest`, keyed by alias and trigger. The schema and the prompt are not written there.
5. **Built-in schema stays generic.** The main workflow schema gains only the `configSchema` and `remediation` keys on connector triggers. It gains no connector-specific option rules. The specification moves to version 1.6.0.

## Alternatives Considered

1. **Hard-code connector options in the compiler's built-in workflow schema.** Each connector would need a compiler change to add its options. This was rejected because the PR keeps the built-in schema generic and moves validation into connector-declared data.
2. **Validate configuration only at runtime.** The runtime change in `actions/setup/js/connector_runtime.cjs` only bounds the new fields and does not validate configuration values. Runtime-only validation would let an invalid trigger configuration produce a compiled workflow, which the PR avoids by failing compilation with no lock file.
3. **Allow remote `$ref` to shared schemas.** The compiler would fetch external content during compilation, and the schema would stop being reviewed with its connector. This was rejected: remote `$ref` fails, and only local references are allowed.
4. **Let the compiler or an agent execute remediation automatically.** Executing repair instructions would turn connector-declared text into an action. This was rejected: the compiler MUST NOT execute or interpret the prompt, which is printed and recorded as data.

## Consequences

**Positive**

- A connector can require and constrain trigger configuration without compiler changes. An author receives all located, value-free violations in one compile pass, together with a repair prompt.
- Stable `GHAW-CTC-*` IDs and the structured `connector_remediation` JSON let tooling count recurring configuration failures across attempts without parsing rendered messages.
- Parsed trigger configuration is recorded in `connector_configs`, which gives CAO a discovery source that excludes schemas and prompts.

**Negative**

- Schema authors must list every filter key a consumer may use. With `additionalProperties: false`, a missing key rejects a valid selection. The specification places this obligation on the author.
- Three new public contracts must be maintained: the spec 1.6.0 fields, the `connector_configs` manifest field that CAO will consume, and the `connector_remediation` JSON shape.
- The schema is compiled again on each validation call. The PR contains no measurement of this cost. The 16 KiB bound limits the worst case but does not remove it.
- Remediation text is connector-declared content that agents may read. It is not executed, but it is still trusted input from the connector declaration.
