---
description: Specify web APIs and data contracts in TypeSpec and generate OpenAPI, JSON Schema, and other API surface formats from one source.
---

# TypeSpec API contracts

Read the shared rules in `.github/aw/verification.md` first.

Use [TypeSpec](https://typespec.io/) `.tsp` files as the single source of truth
for operations, routes, authentication, headers, inputs, outputs, and errors.
Generate every consumer API surface from those definitions; never hand-maintain
a parallel schema.

## When to use

- Every specification that defines a service-side web API keeps a linked `.tsp`
  file next to its Markdown source (see `docs/README.md`, "Web API
  specifications"). Update both when the wire contract changes.
- Keep requirements schemas cannot express (duplicate-key rejection, identity
  binding, idempotency, ordering) in the Markdown specification, and model
  temporal or concurrency behavior with TLA+, not TypeSpec.

## Author contracts

- Import only the libraries you use, for example `import "@typespec/http";` and
  `using TypeSpec.Http;`.
- Mark services with `@service`, declare `@useAuth` where authenticated, and model
  routes, verbs, headers, and status codes with `@route`, `@header`, and
  `@statusCode`. Namespaces without `@service` are data contracts.
- Constrain scalars (`@minLength`, `@pattern`, `@format`) and use literal unions
  for closed enumerations. Prefer spreads (`...Model`) over duplicated fields.
- Document non-obvious fields with `@doc`; keep wire names exactly as emitted.

## Generate API surfaces

Install the locked toolchain and build from the repository root:

```bash
npm ci --prefix specs/otel --ignore-scripts
make spec-build
```

Agentic workflows without that toolchain import `shared/typespec.md`: it installs
pinned TypeSpec from npm before the agent starts and puts `tsp` on PATH.
Consumers allow `tsp` in `tools.bash`. Custom jobs need their own setup.

`specs/otel/build_specs.mjs` discovers every `.tsp` file, compiles each
independently with warnings as errors, and emits into `dist/specs/<path>/`:

| Source | Emitter | Surface |
|---|---|---|
| Namespace with `@service` | `@typespec/openapi3` | OpenAPI 3 document for HTTP clients, servers, gateways, and docs |
| Data-only namespace | `@typespec/json-schema` | JSON Schema for payload validation |

Fixed wire objects are sealed (`additionalProperties: false`) in both outputs.
`dist/` is ignored; do not commit generated schemas unless a consumer requires a
checked-in copy, and then regenerate it rather than editing it.

To add another surface (for example Protobuf via `@typespec/protobuf`, or client
code via an HTTP client emitter), pin the emitter as an exact devDependency in
`specs/otel/package.json`, update `package-lock.json` with `npm install`, wire the
emitter and its options into `build_specs.mjs`, and confirm CI's "Build TypeSpec
contracts" job still passes. Never run unpinned `npx tsp` or global emitters.

## Validate

- Run `make spec-build` after every contract change; a diagnostic is a failure.
- Fix drift in `.tsp` sources or emitter configuration, never in generated files.
- Compilation checks contracts, not implementation behavior: add conformance or
  round-trip tests that validate real requests and responses against the
  emitted schemas when behavior matters.
- Record the toolchain version (`specs/otel/package.json`), emitted file paths,
  and build output as evidence.
