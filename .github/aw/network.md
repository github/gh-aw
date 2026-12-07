---
description: Network access configuration reference for gh-aw workflows — valid ecosystem identifiers, domain patterns, and common mistakes to avoid.
---

# Network Access Configuration

The `network` frontmatter controls which domains an AI engine can reach. Enforced by the Agent Workflow Firewall (AWF).

## Quick Reference

```yaml
# Shorthand — use default infrastructure domains only
network: defaults

# Custom — allow defaults plus package registries for a Node.js project
network:
  allowed:
    - defaults
    - node

# Custom — allow specific external APIs
network:
  allowed:
    - defaults
    - api.example.com
    - "*.trusted-partner.com"

# No network access
network:
  allowed: []
```

## Valid Values for `network.allowed`

| Type | Examples | Notes |
|---|---|---|
| **Ecosystem identifier** | `defaults`, `node`, `python` | Expands to a curated list of domains |
| **Exact domain** | `api.example.com`, `registry.npmjs.org` | Must be a fully-qualified domain (FQDN) |
| **Wildcard subdomain** | `*.example.com` | Matches `sub.example.com`, `deep.nested.example.com`, and `example.com` itself |

> ⚠️ **Bare shorthands like `npm`, `pypi`, `localhost` are NOT valid** unless listed below. Unrecognised single-word entries cause a **compile-time error**. Use ecosystem identifiers (`node`, `python`) or explicit FQDNs (`registry.npmjs.org`, `pypi.org`) instead.

## Ecosystem Identifiers

Keywords expanding to curated domain lists:

| Identifier | Runtime / Tool | Key Domains Enabled |
|---|---|---|
| `defaults` | Basic infrastructure (implicit when `network:` is omitted) | Certificate CRL/OCSP hosts, JSON schema, stock Ubuntu archive/keyserver only — no GitHub, engine, or package-registry hosts |
| `github` | GitHub domains | `*.githubusercontent.com`, `codeload.github.com`, `docs.github.com` |
| `github-actions` | GitHub Actions artifacts | Azure Blob storage for action caches and artifacts |
| `node` | npm / yarn / pnpm | `registry.npmjs.org`, `npmjs.com`, `yarnpkg.com` |
| `python` | pip / PyPI / conda | `pypi.org`, `files.pythonhosted.org`, `pip.pypa.io` |
| `go` | Go modules | `proxy.golang.org`, `sum.golang.org`, `go.dev` |
| `dotnet` | NuGet / .NET | `api.nuget.org`, `nuget.org`, `dotnet.microsoft.com` |
| `java` | Maven / Gradle | `repo1.maven.org`, `plugins.gradle.org`, `jdk.java.net` |
| `ruby` | Bundler / RubyGems | `rubygems.org`, `api.rubygems.org` |
| `rust` | Cargo | `crates.io`, `index.crates.io`, `static.crates.io`, `sh.rustup.rs` |
| `swift` | Swift Package Manager | `swift.org`, `cocoapods.org` |
| `php` | Composer / Packagist | `packagist.org`, `repo.packagist.org`, `getcomposer.org` |
| `dart` | pub.dev | `pub.dev`, `pub.dartlang.org` |
| `haskell` | Hackage / GHCup | `*.hackage.haskell.org`, `get-ghcup.haskell.org` |
| `perl` | CPAN | `cpan.org`, `metacpan.org` |
| `containers` | Docker / GHCR | `ghcr.io`, `registry.hub.docker.com`, `*.docker.io` |
| `playwright` | Playwright browsers | `playwright.download.prss.microsoft.com`, `cdn.playwright.dev` |
| `linux-distros` | apt / yum / apk | Debian, Fedora, CentOS, Alpine, Arch, openSUSE mirrors, and third-party apt sources (`ppa.launchpad.net`, `packagecloud.io`, `api.snapcraft.io`, `packages.microsoft.com`, `packages.cloud.google.com`) |
| `terraform` | HashiCorp | `releases.hashicorp.com`, `registry.terraform.io` |
| `local` | Loopback addresses | `127.0.0.1`, `::1`, `localhost` |
| `bazel` | Bazel build | `releases.bazel.build`, `bcr.bazel.build` |
| `clojure` | Clojure / Clojars | `clojars.org`, `repo.clojars.org` |
| `deno` | Deno / JSR | `deno.land`, `jsr.io` |
| `elixir` | Hex.pm | `hex.pm`, `repo.hex.pm` |
| `fonts` | Google Fonts | `fonts.googleapis.com`, `fonts.gstatic.com` |
| `julia` | Julia packages | `pkg.julialang.org`, `julialang.org` |
| `kotlin` | Kotlin / JetBrains | `packages.jetbrains.team` |
| `lua` | LuaRocks | `luarocks.org` |
| `node-cdns` | JS CDNs | `cdn.jsdelivr.net`, `code.jquery.com`, `unpkg.com` |
| `ocaml` | OPAM | `opam.ocaml.org`, `ocaml.org` |
| `powershell` | PowerShell Gallery | `powershellgallery.com` |
| `r` | CRAN | `cran.r-project.org`, `cloud.r-project.org` |
| `scala` | sbt / Scala | `repo.scala-sbt.org`, `repo1.maven.org` |
| `zig` | Zig packages | `ziglang.org` |
| `dev-tools` | CI/CD tools | Renovate, Codecov, shields.io, and other dev tooling |
| `chrome` | Chrome / Chromium | `accounts.google.com`, `android.clients.google.com`, `www.google.com`, `content-autofill.googleapis.com`, `safebrowsing.googleapis.com`, `optimizationguide-pa.googleapis.com`, `update.googleapis.com`, `*.gvt1.com` |
| `latex` | LaTeX / TeX | `ctan.org`, `mirror.ctan.org`, `miktex.org`, `tug.org` |
| `lean` | Lean theorem prover | `lean-lang.org`, `elan.lean-lang.org`, `reservoir.lean-lang.org` |
| `python-native` | Python native build deps | Native toolchain mirrors for building Python packages from source |
| `copilot-vendor` | Direct Copilot API / telemetry (explicit opt-in) | `api.business.githubcopilot.com`, `api.enterprise.githubcopilot.com`, `api.githubcopilot.com`, `api.individual.githubcopilot.com`, `telemetry.enterprise.githubcopilot.com` |
| `codex-vendor` | Direct OpenAI API and optional authentication / telemetry (explicit opt-in) | `api.openai.com`, `auth.openai.com`, `ab.chatgpt.com` |
| `gemini-vendor` | Direct Gemini API (explicit opt-in) | `generativelanguage.googleapis.com` |
| `copilot` | Copilot gateway/GitHub transport | GitHub API/web, `host.docker.internal`, `raw.githubusercontent.com` |
| `claude` | Claude gateway/GitHub transport | `api.github.com`, `github.com`, `host.docker.internal`, `raw.githubusercontent.com` |
| `codex` | Codex gateway/GitHub transport | `172.30.0.1`, `api.github.com`, `github.com`, `host.docker.internal` |
| `gemini` | Gemini gateway/GitHub transport (deprecated, prefer `agy`) | GitHub web, `host.docker.internal`, `raw.githubusercontent.com` |
| `agy` | Agy (Antigravity CLI) engine transport (experimental) | `github.com`, `api.github.com`, `objects.githubusercontent.com`, `release-assets.githubusercontent.com`, `host.docker.internal` |
| `pi` | Pi gateway/GitHub transport | GitHub web, `host.docker.internal`, `raw.githubusercontent.com` |
| `pi-base` | Pi provider-independent baseline | `github.com`, `host.docker.internal`, `raw.githubusercontent.com` |
| `threat-detection` | Copilot detector transport baseline; main-agent compatibility alias | `api.github.com`, `github.com`, `host.docker.internal` |

The `chrome` allow-list no longer grants `*.google.com` or `*.googleapis.com`; `blocked: [chrome]` retains both wildcard blocks. Add `gemini-vendor` for direct Gemini API access, the appropriate package ecosystem (such as `node`, `go`, `dart`, `java`, or `linux-distros`), or explicit hosts and recompile. Puppeteer's Chrome for Testing needs `googlechromelabs.github.io` and `storage.googleapis.com`, both included in `node`.

Load the sections below only when needed: engine domain sets, invalid shorthands, domain pattern rules, hosted web policy (`network.hosted-web`), inferring ecosystems from repository files, and common patterns. Keep `network.allowed` minimal; never widen it to bypass a firewall block without evidence.

<!-- instruction-prefix-end -->

## Engine Domain Sets

Engine domain sets are named allow-list bundles for gateway and GitHub transport.
They are not globally added automatically: behavior-defined engines may include
their shared transport baseline, and inline Copilot detection applies its own
set. Other sets must be listed in `network.allowed`. Agent inference normally
runs through the AWF API proxy; direct provider access requires a separate opt-in.

| Engine set | Included domains |
|---|---|
| `copilot` | `api.github.com`, `api.githubcopilot.com`, `github.com`, `host.docker.internal`, `raw.githubusercontent.com` |
| `claude` | `api.github.com`, `github.com`, `host.docker.internal`, `raw.githubusercontent.com`; `api.anthropic.com` is added only for the default Anthropic target |
| `codex` | `172.30.0.1`, `api.github.com`, `api.openai.com`, `github.com`, `host.docker.internal` |
| `codex-vendor` | Optional authentication/telemetry: `auth.openai.com`, `ab.chatgpt.com` |
| `gemini` | `generativelanguage.googleapis.com`, `github.com`, `host.docker.internal`, `raw.githubusercontent.com` |
| `pi` | `api.githubcopilot.com`, `github.com`, `host.docker.internal`, `raw.githubusercontent.com`; provider-scoped models replace the API host with the selected provider endpoint |
| `pi-base` | `github.com`, `host.docker.internal`, `raw.githubusercontent.com`; applied as the provider-independent baseline before a provider prefix is resolved |
| `threat-detection` | Copilot detector transport baseline: `api.github.com`, `github.com`, and `host.docker.internal`. Also available as a main-agent compatibility alias; no direct provider API hosts. |
| `gh-aw-native-engine` | Shared behavior-defined engine transport: `api.github.com`, `github.com`, `host.docker.internal`, `objects.githubusercontent.com`, `raw.githubusercontent.com` |

Both inline and bundled detector sandboxes use fixed transport policies. They do not inherit main-workflow `network.allowed` entries, vendor sets, tool domains, or runtime ecosystems. Custom inference endpoints remain configured on the AWF API proxy; the compiler does not add them to detector allow-lists. AWF v0.29.24 independently adds custom API targets to its runtime allow-list, so complete custom-target isolation requires a firewall update. Main-workflow `network.blocked` rules remain enforced. Inline detection no longer receives direct npm registry access; use the bundled detector with `safe-outputs.threat-detection.npm-lockfile-packages` for offline lockfile comparison. The separate trusted runner metadata step still requires an explicit `node` or `registry.npmjs.org` allowance and respects blocking rules; it does not expand the model sandbox policy.

The `copilot`, `codex`, and `gemini` sets exclude direct provider API hosts. Add the matching `*-vendor` identifier for intentional direct access; any other required vendor host needs its own explicit domain. Codex detection uses the API proxy without direct provider API access. The `gemini` set excludes `*.googleapis.com`; package downloads such as `storage.googleapis.com` require an ecosystem opt-in such as `dart`, or an explicit domain.

Pi provider endpoint metadata remains model-aware, but the selectable `pi` bundle grants only gateway/GitHub transport. Add the matching vendor bundle for intentional direct provider access.

The `claude` set does not grant direct access to the default Anthropic API target, which uses the AWF API proxy. Add `api.anthropic.com` explicitly for intentional direct access. `engine.api-target` and `ANTHROPIC_BASE_URL` retain their configured-target behavior. The set also excludes certificate/OCSP services, package metadata, telemetry, and Playwright downloads; add the required domain or ecosystem explicitly, and note that configuring the Playwright tool enables its download domains.

**GitHub Packages exception:** Some behavior-defined engines automatically allow `github.com` even with empty `network.allowed`, as do inline Copilot and bundled Codex threat detection. AWF treats bare domains as suffix rules, not exact-host rules, so this permits `*.pkg.github.com` without an ecosystem opt-in. Add `pkg.github.com` to `network.blocked` alongside the existing allowlist to exclude those hosts while preserving repository access; if `network` was omitted, retain its implicit baseline with `allowed: [defaults]`. Blocks take precedence even over explicit package ecosystem opt-ins and apply to the agent firewall, not trusted services outside it. GitHub Container Registry uses `ghcr.io`, which requires a separate block when allowed, for example by `containers`.

## Invalid Shorthands

Services started inside the agent's AWF sandbox are reachable at `localhost` and
`127.0.0.1` without `local`: those addresses are on the default proxy bypass
list. Add `local` only when a workflow needs the firewall allowlist to represent
loopback access explicitly, such as a different runtime topology.

These look like ecosystem identifiers but are **not recognised** — using them causes a **compile-time error**:

| Invalid value | What you probably meant | Correct value |
|---|---|---|
| `npm` | npm registry | `node` |
| `pypi` | Python Package Index | `python` |
| `pip` | pip package manager | `python` |
| `cargo` | Rust crate registry | `rust` |
| `gem` or `gems` | RubyGems | `ruby` |
| `nuget` | NuGet package registry | `dotnet` |
| `maven` | Maven Central | `java` |
| `gradle` | Gradle plugins | `java` |
| `composer` | PHP Composer | `php` |
| `docker` | Docker Hub / GHCR | `containers` |
| `localhost` | Loopback interface | `local` |

## Domain Pattern Rules

- **Wildcard `*` requires a dot prefix**: `*.example.com` valid; bare `*` blocked (rejected outright in strict mode).
- **No protocol prefix**: `https://api.example.com` is invalid — write `api.example.com`.
- **Subdomains must be explicit**: `github.com` does not cover `api.github.com`; use `*.github.com` or both.

## Hosted Web Policy (`network.hosted-web`)

Claude and Codex expose provider-hosted web search/fetch tools that run on provider infrastructure, outside the AWF sandbox — `network.allowed` does not constrain their destinations. Configure a separate policy to control them:

```yaml
network:
  allowed:
    - defaults
  hosted-web:
    allowed:
      - docs.github.com
    max-uses: 5
```

- `allowed` and `blocked` are mutually exclusive; each is a non-empty list of lowercase DNS hostnames (no wildcards).
- `max-uses` optionally caps the number of hosted web tool invocations.
- `hosted-web: false` disables hosted web tools for that workflow.
- **Deny-by-default**: if a Claude or Codex workflow sets `network` explicitly without a `hosted-web` policy, hosted web tools compile to disabled for that engine.
- Setting `hosted-web` on any engine other than Claude or Codex is a compile error.
- On import merge, allowed/blocked lists from imported files combine with the main workflow's, but only when both policies are enabled; the main workflow's scalar settings (such as `max-uses`) and an explicit `hosted-web: false` on either side win — see [syntax-tools-imports.md](syntax-tools-imports.md).
- Copilot has no `hosted-web` policy. Its native web tools are unavailable in offline BYOK mode, so `tools.web-search` and CLI-mode `tools.web-fetch` are compile errors regardless of network restrictions. Use a web MCP server, a supported engine, or SDK mode for custom proxy-aware `web-fetch`.
- GitHub Copilot inference (for example `model: copilot/...` or `engine.model-provider: github`) runs offline too: Claude's native `tools.web-fetch`/`tools.web-search` and Codex's `network.hosted-web` are compile errors on that provider, even for allowlisted domains. Switch to native Anthropic/OpenAI inference or use an MCP fetch/search server.

## Inferring Ecosystem From Repository Files

For workflows that build, test, or install packages, add the matching ecosystem alongside `defaults`:

| File indicators | Ecosystem to add | Enables |
|---|---|---|
| `package.json`, `yarn.lock`, `pnpm-lock.yaml`, `.nvmrc` | `node` | `registry.npmjs.org` |
| `requirements.txt`, `pyproject.toml`, `uv.lock`, `Pipfile` | `python` | `pypi.org`, `files.pythonhosted.org` |
| `go.mod`, `go.sum` | `go` | `proxy.golang.org`, `sum.golang.org` |
| `*.csproj`, `*.sln`, `*.slnx` | `dotnet` | `api.nuget.org` |
| `pom.xml`, `build.gradle` | `java` | `repo1.maven.org` |
| `Gemfile`, `*.gemspec` | `ruby` | `rubygems.org` |
| `Cargo.toml` | `rust` | `crates.io` |
| `Package.swift` | `swift` | `swift.org` |
| `composer.json` | `php` | `packagist.org` |
| `pubspec.yaml` | `dart` | `pub.dev` |

> ⚠️ **`network: defaults` alone is never sufficient for code workflows** — `defaults` covers basic infrastructure (CAs, Ubuntu verification) but not package registries. Always add the language ecosystem.

For artifact-first workflows, include `github-actions` when downloading Actions artifacts. If a missing artifact triggers recomputation, also infer the ecosystem from the manifests needed by the fallback build or tests and allow it alongside `defaults`. Artifact storage and package-registry access are separate needs.

## Common Patterns

Reads GitHub data only:

```yaml
network:
  allowed:
    - defaults
    - github
```

Multi-language project:

```yaml
network:
  allowed:
    - defaults
    - node
    - python
```

Single ecosystem, external APIs, and no-network forms are in [Quick Reference](#quick-reference).
