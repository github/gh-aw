---
env:
  TYPESPEC_VERSION: "1.17.0"
  TYPESPEC_HOME: /tmp/gh-aw/agent/typespec
runtimes:
  node:
    version: "24"
steps:
  - name: Install TypeSpec from npm
    shell: bash
    run: |
      set -euo pipefail
      mkdir -p "$TYPESPEC_HOME"
      cd "$TYPESPEC_HOME"
      printf '{"private":true}\n' > package.json
      npm install --registry=https://registry.npmjs.org/ \
        --ignore-scripts --no-audit --no-fund --save-exact \
        "@typespec/compiler@${TYPESPEC_VERSION}" \
        "@typespec/http@${TYPESPEC_VERSION}" \
        "@typespec/openapi@${TYPESPEC_VERSION}" \
        "@typespec/openapi3@${TYPESPEC_VERSION}" \
        "@typespec/json-schema@${TYPESPEC_VERSION}"
      printf '%s\n' "$TYPESPEC_HOME/node_modules/.bin" >> "$GITHUB_PATH"
      # TypeSpec resolves imports and emitters by walking up from each .tsp
      # file, so expose the toolchain at the checkout root without committing it.
      cd "$GITHUB_WORKSPACE"
      if [ ! -e node_modules ]; then
        ln -s "$TYPESPEC_HOME/node_modules" node_modules
        printf '/node_modules\n' >> .git/info/exclude
      elif [ ! -e node_modules/@typespec/compiler ]; then
        ln -s "$TYPESPEC_HOME/node_modules/@typespec" node_modules/@typespec
      fi
      "$TYPESPEC_HOME/node_modules/.bin/tsp" --version
---

<!--
Installs TypeSpec TYPESPEC_VERSION from public npm; assumes nothing preinstalled.
Packages: @typespec/compiler, http, openapi, openapi3, json-schema.
Install: /tmp/gh-aw/agent/typespec, --ignore-scripts, `tsp` on PATH.
Resolution: root /node_modules symlink (git-excluded) so any .tsp under the
checkout resolves imports and emitters. Existing root node_modules is kept;
only a missing @typespec scope is linked in.
Compile: `tsp compile <file>.tsp --emit @typespec/openapi3 --output-dir /tmp/gh-aw/agent/typespec/out`
(use @typespec/json-schema for data-only namespaces).
Consumer must allow `tsp` in tools.bash. Grants no network or safe outputs.
Custom jobs do not inherit these steps.
-->

{{#import .github/aw/typespec.md}}