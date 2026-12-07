---
env:
  TYPESPEC_TOOLCHAIN: specs/otel
steps:
  - name: Setup Node.js for TypeSpec
    uses: actions/setup-node@v7.1.0
    with:
      node-version: "24"
  - name: Install locked TypeSpec toolchain
    shell: bash
    run: |
      set -euo pipefail
      npm ci --prefix specs/otel --ignore-scripts
      node specs/otel/node_modules/@typespec/compiler/cmd/tsp.js --version
---

<!--
Import shared/typespec.md to install the repository's locked TypeSpec toolchain
(@typespec/compiler, http, openapi, openapi3, and json-schema from
specs/otel/package-lock.json) before the agent runs, mirroring CI's
"Build TypeSpec contracts" job. Packages are installed with --ignore-scripts into
specs/otel/node_modules inside the workspace, so the agent can run
`make spec-build` (or `node specs/otel/build_specs.mjs`) to compile every .tsp
file and emit OpenAPI 3 and JSON Schema under dist/specs/.
This fragment does not grant shell tools, network access, or safe outputs;
consumers must allow the build command (for example `make spec-build`) in
tools.bash. Custom jobs do not inherit these setup steps.
-->

{{#import .github/aw/typespec.md}}
