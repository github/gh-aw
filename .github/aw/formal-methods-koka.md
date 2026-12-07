---
description: Build typed functional Koka models with algebraic effects and handlers using the checksum-pinned compiler.
---

# Koka

Read the shared rules in `.github/aw/formal-methods.md` first.

Use [Koka](https://koka-lang.github.io/koka/doc/index.html) for typed functional
models with algebraic effects/handlers, not as a substitute for model checking.

## Tooling

Reuse repository setup/checks; otherwise pin the compiler and verify trusted
artifact checksums. Agentic workflows can import `shared/koka.md`; the TLA+
import does not install Koka. Before installing or updating Koka, read
**Install Koka in GitHub Actions** after the prefix marker.

## Establish the model

Read the `.kk` modules, effect declarations, handlers, and associated tests.

## Run checks

Read **Run Koka checks** after the prefix marker. Type/effect checks are not
temporal proofs; failed/unfinished runs never pass. Run from the model directory
to resolve generated modules and imports. Retain failing inputs and handler
traces without weakening effect declarations or assertions to make checks pass.

<!-- instruction-prefix-end -->

## Run Koka checks

Compile the relevant `.kk` modules and run the repository's model tests or
verification harness under explicit time and memory limits. Record compiler
versions, source hashes, inferred or declared types and effects, exact commands,
exit statuses, and complete logs. Distinguish successful type/effect checking
from tested behavioral properties; compilation or passing tests alone do not
prove temporal properties or exhaust all executions. A missing compiler,
compile error, timeout, or unfinished run is never a pass.

Run from the model directory so Koka can resolve its generated main module
and local imports; an absolute source path from an unrelated directory can fail
during main-module generation.


## Install Koka in GitHub Actions

Use an `ubuntu-24.04` x64 runner for this recipe. Add the following entry to an
ordinary job's `steps`, or to an agentic workflow's frontmatter `steps`. Install
before the agent starts, not through the agent's restricted shell. Custom jobs
need their own installation; they do not inherit agent setup.
Agentic workflows can instead import `shared/koka.md`, which installs the same
pinned bundle and sets `KOKA_BIN`; the consuming workflow still declares tools,
network access, and safe outputs.

```yaml
- name: Install Koka 3.2.9 (Linux x64)
  shell: bash
  run: |
    set -euo pipefail
    test "$(uname -s)" = Linux
    test "$(uname -m)" = x86_64
    sudo apt-get update -qq
    sudo apt-get install -y --no-install-recommends \
      build-essential ca-certificates curl libgmp-dev
    tools=/tmp/gh-aw/agent/koka
    mkdir -p "$tools"
    curl --fail --location --silent --show-error \
      --retry 2 --connect-timeout 10 --max-time 180 \
      --output "$tools/koka.tar.gz" \
      'https://github.com/koka-lang/koka/releases/download/v3.2.9/koka-v3.2.9-linux-x64.tar.gz'
    printf '%s  %s\n' \
      310459831a7c6fa6a0cd8e0e02d6b5b3b36441d5e7ce24168bda016cd2e95eee \
      "$tools/koka.tar.gz" | sha256sum --check --strict
    tar -xzf "$tools/koka.tar.gz" --no-same-owner -C "$tools"
    printf '%s\n' "$tools/bin" >> "$GITHUB_PATH"
    "$tools/bin/koka" --version
```

The SHA-256 pin is the digest published for the
[Koka v3.2.9 Linux x64 release asset](https://github.com/koka-lang/koka/releases/tag/v3.2.9).
Review the asset digest independently when changing versions; do not fetch a
checksum alongside an untrusted download and treat that as an independent pin.
This extracts the compiler, bundled standard library, and runtime together:
keep `bin/`, `lib/koka/v3.2.9/`, and `share/koka/v3.2.9/` under the same prefix.
Copying only `bin/koka` is insufficient.

Koka generates C by default, so a working C compiler and development headers
are needed even though the Koka compiler itself is prebuilt. `build-essential`
provides GCC, Make, and libc headers; `libgmp-dev` supplies GMP headers/libraries.
Projects using additional native libraries may need further dependencies.
The example does not run the upstream installer, install VS Code integration,
or build Koka from source.

`GITHUB_PATH` applies to subsequent Actions steps, not the current step. Use
`/tmp/gh-aw/agent/koka/bin/koka` explicitly inside the agent sandbox, and confirm
the sandbox has a C compiler and required headers too: host package installation
does not install packages in a separate container. The `/tmp/gh-aw/agent` prefix
keeps Koka's files on the sandbox-visible mount. Downloads occur in setup;
the agent's network/tool declarations remain separate.

Do not reuse the x64 archive or checksum on ARM64, macOS, or Windows. Select the
matching asset and verify its own digest; this example does not validate those
platforms.
