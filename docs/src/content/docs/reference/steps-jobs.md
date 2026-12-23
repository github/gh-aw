---
title: Custom Steps and Jobs
description: "Add deterministic pre-processing steps and custom GitHub Actions jobs to agentic workflows using pre-steps:, steps:, pre-agent-steps:, post-steps:, and jobs:"
sidebar:
  order: 820
---

Custom steps and jobs let you mix deterministic computation with agentic execution. Custom steps and jobs run **outside the firewall sandbox** with standard GitHub Actions security, unless a `run:` step opts in with [step-level `network:` or `sandbox:`](#sandboxed-run-steps-experimental).

See [DeterministicOps](/gh-aw/patterns/deterministic-ops/) for patterns combining computation with AI reasoning.

## Choosing the Right Step Hook

Use these top-level step hooks in this order:

1. `pre-steps:` — runs before checkout and all later built-in agent-job setup (only compiler-injected OTLP masking steps may run earlier). Use it for short-lived token minting or anything that must precede checkout.
2. `steps:` — runs after checkout and runtime/bootstrap steps, before the final pre-agent phase. Use it for deterministic preprocessing that needs the checked-out repository.
3. `pre-agent-steps:` — runs after framework initialization (checkout cleanup, base-branch restoration) and before MCP startup and engine execution. Use it for last-moment environment preparation.
4. `post-steps:` — runs after the engine finishes. Use it for cleanup, summaries, uploads, or follow-up automation.

## Custom Pre-Checkout Steps (`pre-steps:`)

```yaml wrap
pre-steps:
  - name: Mint checkout token
    id: checkout_app
    uses: actions/create-github-app-token@v2
    with:
      app-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_PRIVATE_KEY }}
      repositories: ${{ github.repository }}
      permission-contents: read
```

Every `actions/create-github-app-token` step needs explicit `repositories` and `permission-*` inputs; otherwise the token can inherit access across the App installation. `repositories: ${{ github.repository }}` scopes the token to the current repository. If you set `owner` to a different installation owner, list that owner's repositories explicitly. The compiler warns when either input is missing and rejects the workflow in strict mode. Job-level `permissions:` does not scope the App token.

Use pre-steps when later checkout or setup must consume outputs from a step in the same job.

For compiler-managed token wiring, give the official `actions/create-github-app-token` action the reserved `id: create-token`. Only that action with that ID triggers token wiring and automatic OIDC permissions; similarly named third-party actions do not. The compiler prefers this step's output for compiler-owned default GitHub token bindings later in the same job. Authored step environments and explicit credentials are left unchanged. It also adds `id-token: write` to the minting job unless an authored permission restriction conflicts or `safe-outputs.id-token: none` disables automatic grants.

```yaml wrap
permissions:
  contents: read
  id-token: write

pre-steps:
  - name: Retrieve centrally managed GitHub credential
    id: plugin_credentials
    uses: octo-org/central-credentials-action@0123456789abcdef0123456789abcdef01234567

plugins:
  - plugin: octo-org/private-agent-plugin@0123456789abcdef0123456789abcdef01234567
    github-token: ${{ steps.plugin_credentials.outputs.github_token }}
```

`pre-steps` and Agent Plugin checkout run in the same generated `agent` job, so plugin auth can use `${{ steps.<id>.outputs.<name> }}` (or `${{ env.<name> }}` when an action exports credentials through `$GITHUB_ENV`). `${{ needs.<job>.outputs.<name> }}` crosses a job boundary and may be unsuitable for masked credentials.

## Strict mode for agent steps

Strict mode checks `pre-steps`, `steps`, `pre-agent-steps`, `post-steps`, `jobs.agent.setup-steps`, and `jobs.agent.pre-steps` in the workflow and its imports. Outside strict mode, violations produce warnings.

Pass user-defined secrets through step-level `env:` or action `with:` inputs, not directly in `run:`. Keep steps that bind secrets separate from writes to `$GITHUB_ENV`. Set `GH_TOKEN` for `gh` commands and pass `runner.tool_cache` through `env:` instead of interpolating it in a script.

For Markdown workflows, preview changes with `gh aw fix` and use `gh aw fix --write` to save the new `env:` bindings. Edit imported YAML files such as `copilot-setup-steps.yml` by hand. In either format, separate writes to `$GITHUB_ENV` manually.

## Custom Steps (`steps:`)

Add custom steps before agentic execution. If unspecified, a default checkout step is added automatically.

Ordinary custom steps support GitHub Actions' [parallel step syntax](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idstepsbackground): `background: true` starts a `run:` or `uses:` step asynchronously, `wait:` waits for one or more step IDs, bare `wait-all:` waits for all active background steps, and `cancel:` stops one background step. A `parallel:` group runs its nested steps together and waits for them before continuing. Sandboxed run steps and steps that require integrity proxy routing must remain sequential.

A step's `env:` can be a mapping or a whole expression such as `${{ fromJSON(inputs.environment) }}`. Steps that require compiler-injected environment variables, such as sandboxed run steps, require a mapping.

```yaml wrap
steps:
  - name: Install dependencies
    run: npm ci
```

Steps can also short-circuit the agent by writing a `noop` entry to `$GH_AW_SAFE_OUTPUTS` — the harness detects this at startup and exits cleanly without incurring any AI inference cost. See [Skip the Agent When It Is Not Needed](/gh-aw/reference/cost-management/#skip-the-agent-when-it-is-not-needed) for details.

See [Checkout and Host Step Order](/gh-aw/reference/checkout/#checkout-and-host-step-order) for checkout ordering, untrusted-ref warnings, and safe handling of fetched refs.

## Custom Pre-Agent Steps (`pre-agent-steps:`)

Add custom steps before MCP gateway startup in the agent job so prerequisite MCP installation/configuration can happen first.

```yaml wrap
pre-agent-steps:
  - name: Finalize Context
    run: ./scripts/prepare-agent-context.sh
```

Local and imported `jobs.agent.setup-steps` and `jobs.agent.pre-steps` follow the same checks as other agent steps. The compiler rejects prompt references to their outputs and commands that require root on `arc-dind` runners. When `tools.playwright` is enabled, it also warns if a hook installs browsers itself.

Before the agent starts, gh-aw removes credential files left by supported Google Cloud, AWS, Azure and Docker login actions and by checkout with a deploy key. This applies to local and imported `jobs.agent.setup-steps`, `jobs.agent.pre-steps`, `pre-steps`, `steps` and `pre-agent-steps`. A login in `post-steps` does not trigger this cleanup. If a post-step needs those credentials, sign in again.

## Custom Post-Execution Steps (`post-steps:`)

Add custom steps after agentic execution. Run after the AI engine completes regardless of success/failure (unless conditional expressions are used).

```yaml wrap
post-steps:
  - name: Upload Results
    if: always()
    uses: actions/upload-artifact@v4
    with:
      name: workflow-results
      path: /tmp/gh-aw/agent/
      retention-days: 7
```

Post-steps must not create issues directly, read safe-output files, or expose secrets through a step-level `env` section. Avoid uploading the entire `/tmp/gh-aw/` directory, which can contain protected safe-output files.
Use [`safe-outputs.create-issue`](/gh-aw/reference/safe-outputs/) to publish agent-generated issues instead.

## Sandboxed Run Steps (Experimental)

> [!WARNING]
> Sandboxed run steps are experimental. Their syntax and behavior may change, and the compiler emits an experimental-feature notice when they are used.

Add `network:` or `sandbox:` to a `run:` step in `pre-steps:`, `steps:`, `pre-agent-steps:`, `post-steps:`, or a custom job's `jobs.<job-id>.pre-steps:` or `jobs.<job-id>.steps:` to run its script inside AWF (the Agent Workflow Firewall). The compiler removes these keys, compiles them into an AWF config passed in the step's `env:`, and sets a [custom shell](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#custom-shell) that runs the script with `awf --config`.

```yaml wrap
steps:
  - name: Install dependencies
    run: npm ci
    network:
      allowed: [node, "*.example.org"]
      blocked: [tracker.example.org]
      firewall:
        log-level: debug
    sandbox:
      memory: 4g
  - name: Offline test
    run: npm test
    network:
      allowed: []        # deny all egress
```

Compiles to (abbreviated):

```yaml wrap
- name: Install dependencies
  run: npm ci
  env:
    GH_AW_AWF_CONFIG: '{"$schema":"...","network":{"allowDomains":["*.example.org","registry.npmjs.org",...],"blockDomains":["tracker.example.org"]},"container":{"imageTag":"...","memoryLimit":"4g"},"environment":{"envAll":false},"logging":{"logLevel":"debug"}}'
    GH_AW_AWF_MOUNTS: ""
    GH_AW_AWF_RUN: ... && cd "$GITHUB_WORKSPACE" && exec bash -e /tmp/gh-aw-sandboxed-run/step
```

The generated shell invokes a checksum-verified native AWF binary by absolute path under `$RUNNER_TEMP`, with a minimal host environment that excludes ambient endpoint and proxy settings. It stages the script and selected environment values in a private directory and mounts only those inputs read-only. The staging directory is removed when AWF exits, and AWF's exit code is kept.

| Field | Description |
|---|---|
| `network.allowed` | Domains, wildcard domains, and [ecosystem identifiers](/gh-aw/reference/network/#ecosystem-identifiers). `[]` blocks all egress. Defaults to `[defaults]` when only `sandbox:` is set. `*` is rejected. |
| `network.blocked` | Domains or ecosystems to block. |
| `network.firewall.log-level` | `debug`, `info` (default), `warn`, or `error`. |
| `sandbox.mounts` | Currently unsupported. Any non-empty list is rejected because lexical path checks cannot rule out symlink, bind-mount, or implicit Docker socket aliases. |
| `sandbox.memory` | Container memory limit, for example `4g` or `512m`. |

Behavior and limitations:

- The top-level `network:` setting is not inherited; each step declares its own policy.
- Sandboxed steps require AWF v0.29.15 or newer (the default version qualifies), because they use AWF `--home`. Compilation fails if `sandbox.agent.version` or `network.firewall.version` selects an older release. They are not supported with `runner.topology: arc-dind`.
- Only `run:` steps are supported, on Linux runners. Supported shells are the default (`bash -e`), `bash`, `sh`, `python`, and single-line custom templates such as `perl -w {0}`. Custom templates must use a literal executable and unquoted arguments. Shell operators, quoting, expansions, and expressions are not supported. `pwsh`, `powershell`, and `cmd` are rejected.
- AWF sets up the sandbox environment, including a fresh `HOME`. In addition to `GITHUB_WORKSPACE`, the script receives only values explicitly bound in the step's `env:`. To pass a workflow or job value, bind it under a step-level name, for example `REPORT_ID: ${{ env.REPORT_ID }}`. Null bindings do not pass a value. Launcher, runtime-token, OIDC, API endpoint, and proxy variables are reserved. The script runs in `$GITHUB_WORKSPACE`, or in a literal `working-directory:` relative to it. Expressions in `working-directory:` are rejected.
- The compiler installs a dedicated, checksum-verified native AWF binary under `$RUNNER_TEMP/gh-aw-sandboxed-run-awf` before the first sandboxed step. The installer and launcher use a fixed system `PATH`, and the generated shell invokes AWF by absolute path. This keeps agent-writable home tool directories out of host command lookup.
- In a custom job that contains sandboxed steps, the compiler injects the gh-aw setup action (unless `restore-memory` already added it) and the AWF install after the compiler host setup and before `pre-steps`. Sandboxed steps are rejected in `jobs.<job-id>.setup-steps`, which run before AWF is installed.
- `network:` or `sandbox:` anywhere else, such as `on.steps:` or `jobs.<built-in-job>.setup-steps:`, `pre-steps:`, or `steps:` (for example `jobs.activation.steps` or `jobs.agent.pre-steps`), is a compile error rather than being ignored, so a step that requests isolation never runs on the host.
- Sandboxed steps run sequentially. `background:` on a sandboxed step, and sandboxed steps inside a `parallel:` group, are rejected because AWF runs one sandbox at a time on a runner.
- Each sandboxed step runs AWF with `--home` set to a fresh, empty directory that is deleted after the step. AWF mounts home tool directories (such as `~/.local/bin`, `~/.cargo`, and `~/.npm`) from that directory instead of the runner's home, so tools installed there (for example by `pipx`, `rustup`, or `nvm`) are unavailable inside the sandbox. Use tools from system paths, or install them inside the step.
- The sandbox is not a disposable filesystem or credential boundary. `$GITHUB_WORKSPACE` and `/tmp/gh-aw` stay writable, so changes persist into later steps; validate files before a later host step executes them. Explicitly passed credentials remain available to sandboxed code, and sandboxing does not reduce the job's GitHub token permissions.
- The compiler currently rejects every non-empty `sandbox.mounts` list. This prevents author-supplied mounts from creating a Docker socket alias, but does not resolve possible socket exposure through AWF's implicit mounts. Do not treat this experimental feature as a security boundary or use it with untrusted code until that residual risk is resolved.
- For each executed sandboxed step in the agent job, the unified agent session records a metadata-only `execution.result` event (outcome, exit code, and duration); skipped steps have no event. It does not collect scripts, stdout/stderr, environment variables, AWF configuration, or per-request firewall activity. Custom-job sandboxed steps are not included in this session record. Actions job logs can contain output and AWF messages; the session is not a complete audit.
- GitHub Actions still evaluates expressions in `run:` before the shell starts. Pass untrusted values through `env:` and use quoted variable expansions rather than interpolating them into shell source.
- The agent step mounts runner-home tool directories read-write. Ordinary host steps after the agent may therefore see modified home files; the dedicated AWF launcher protects sandboxed run steps, not arbitrary host commands or files in the workspace.

## Custom Jobs (`jobs:`)

Define custom jobs that run before agentic execution. The agentic execution job waits for all custom jobs to complete. Custom jobs can share data with the agent through artifacts or job outputs.

Custom jobs support `container` and named `services` using the GitHub Actions image shorthand or mapping forms. Container mappings support `image`, `credentials`, `env`, `ports`, `volumes`, and `options`; service mappings also support `entrypoint` and `command`. Unknown fields are rejected. Use secret references for registry credentials; `gh aw lint` flags literal credential values.

```yaml
jobs:
  integration:
    runs-on: ubuntu-latest
    container:
      image: alpine:3
      credentials:
        username: ${{ secrets.REGISTRY_USERNAME }}
        password: ${{ secrets.REGISTRY_PASSWORD }}
    services:
      redis:
        image: redis:7
    steps:
      - run: echo "Run integration checks"
```

Container and service values cannot reference untrusted contexts such as `github.event`, `inputs`, or step outputs. Secret references remain supported for registry credentials. Ordinary custom jobs also support `defaults.run` (`shell` and `working-directory`), `snapshot` (string or `image-name` mapping), `cancel-timeout-minutes`, and `cache-mode` (`read`, `write`, `write-only`, or `none`). The `artifact-metadata` permission is accepted in workflow-level and job-level `permissions`; it is not granted unless explicitly configured. These job settings are not applied to compiler-owned built-in jobs, which reject `container`, `services`, `defaults`, `snapshot`, `cancel-timeout-minutes`, and `cache-mode`. The injected `GH_HOST` setup uses POSIX `sh` in container jobs and retains Bash on host runners.

To run a custom job after agentic execution, add `needs: [agent, detection]` (or `needs: detection` if agent outputs are not referenced directly). The compiler also recognizes transitive post-agent dependencies. When detection is enabled, every downstream custom job gets a direct detection dependency and a non-overridable success guard. Failed, cancelled, skipped, missing, or warn-mode flagged results block it, including reusable workflow calls and `if: always()` jobs. Custom jobs cannot run between agent and detection. Disabling detection removes this gate.

For notifications that must run even when detection fails or flags warn-mode findings, mark a leaf custom job `detection-gate: status-only`:

```yaml wrap
jobs:
  status:
    needs: [agent, detection, safe_outputs]
    detection-gate: status-only
    if: always()
    runs-on: ubuntu-latest
    steps:
      - run: echo "${{ needs.agent.result }} ${{ needs.detection.result }} ${{ needs.safe_outputs.outputs.created_issue_number }}"
```

The compiler adds `detection` to `needs` if needed and keeps the authored `if`. The job may read outputs from detection-gated compiler-owned jobs (such as `safe_outputs`) and from custom jobs that run before `agent` with no direct or transitive dependency on `agent` or `detection`. For example, a reporter can use a validated PR number and head SHA from pre-agent metadata even when detection fails. Declare each metadata job in `needs` and pass its outputs through `env`; never interpolate custom outputs directly into `run` or `actions/github-script` code.

The compiler rejects the opt-out if the job downloads artifacts, calls an opaque reusable workflow, reads other job outputs, or references `GH_AW_AGENT_OUTPUT` or agent/safe-output files in `env` or `run`. Other custom jobs cannot depend on a job using this option. The `detection-gate` key is compiler-only and is not emitted in the Actions workflow. See [Custom job detection gates](/gh-aw/reference/workflow-linters/#custom-job-detection-gates).

```yaml wrap
jobs:
  super_linter:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - name: Run Super-Linter
        uses: super-linter/super-linter@v7
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

### Supported Job-Level Fields

| Field | Description |
|---|---|
| `name` | Display name for the job |
| `needs` | Jobs that must complete before this job runs |
| `runs-on` | Runner label — string, array, or object form |
| `if` | Conditional expression to control job execution |
| `permissions` | GitHub token permissions for this job, including explicit `artifact-metadata` access |
| `outputs` | Values exposed to downstream jobs |
| `env` | Environment variables available to all steps |
| `timeout-minutes` | Maximum job duration (GitHub Actions default: 360) |
| `cancel-timeout-minutes` | Maximum time to wait for cancellation before forcefully terminating the job |
| `cache-mode` | Cache access mode: `read`, `write`, `write-only`, or `none` |
| `concurrency` | Concurrency group to prevent parallel runs |
| `continue-on-error` | Allow the workflow to continue if this job fails |
| `defaults.run` | Default `shell` and `working-directory` for run steps |
| `snapshot` | Custom runner image to create or update after a successful job |
| `container` | Docker container to run steps in |
| `services` | Service containers, including image, credentials, ports, entrypoint, and command |
| `setup-steps` | Run first on built-in jobs that allow them, before framework setup. Not allowed on `activation` or `pre_activation`. |
| `pre-steps` | Run after framework setup on built-in jobs that have it, including admission on `activation` when enabled. In custom jobs, run before checkout and `steps`. |
| `steps` | List of steps — supports complete GitHub Actions step specification |
| `restore-memory` | Restore configured memory stores read-only before `pre-steps`/`steps` so deterministic jobs can read prior state |
| `uses` | Reusable workflow to call |
| `with` | Input parameters for a reusable workflow |
| `secrets` | Secrets passed to a reusable workflow |

The `strategy` field (matrix builds) is not supported.

`runs-on` accepts a string, an array of runner labels, or the object form:

```yaml wrap
jobs:
  build:
    runs-on:
      group: my-runner-group
      labels: [self-hosted, linux]
    steps:
      - uses: actions/checkout@v7
```

Placement does not determine whether a job accepts hooks. A hook does not create a missing generated job or add steps to a reusable workflow call. When a generated job accepts `pre-steps` but has no framework setup, they run before the first checkout or GitHub App token creation, whichever comes first. If neither occurs, they run at the end.

When imports define the same `jobs.<job-id>.setup-steps` or `jobs.<job-id>.pre-steps`, gh-aw merges that field deterministically: imported steps run first, then main-workflow steps. The two fields stay separate; `setup-steps` are never folded into `pre-steps` or vice versa.

## Jobs and Steps

Use this map to see where compiler-inserted steps land for each job type.

### Custom jobs

`jobs.<job-id>` steps run in this order:

1. `jobs.<job-id>.setup-steps`
2. Compiler host setup (`Configure GH_HOST for enterprise compatibility`)
3. `restore-memory` injected setup/restore steps (when enabled)
4. gh-aw setup and AWF install (when the job has [sandboxed run steps](#sandboxed-run-steps-experimental))
5. `jobs.<job-id>.pre-steps`
6. `jobs.<job-id>.steps`

Set `jobs.<job-id>.restore-memory: true` to restore configured `cache-memory`, `repo-memory`, and `comment-memory` stores before deterministic job steps run. This is read-only: gh-aw never emits cache save, repo push, or safe-output write-back steps for custom jobs.

Custom jobs can also depend on enabled post-agent maintenance jobs. For example, with `tools.repo-memory` configured, `needs: [push_repo_memory]` runs after the agent and the repo-memory push without listing `agent`. Other post-agent maintenance job IDs are `update_cache_memory`, `update_drive_memory`, `push_ledger_changes`, and `push_evals_state`. Experiment persistence (`push_experiments_state`) runs after activation rather than after the agent.

### Built-in jobs

| Job | Step order |
|---|---|
| `pre_activation` | `jobs.pre_activation.setup-steps` is refused at compile time to prevent short-circuiting protections; use `jobs.pre_activation.pre-steps` and `jobs.pre_activation.steps` |
| `activation` | `jobs.activation.setup-steps` is refused to protect activation checks. Use `jobs.activation.pre-steps` for early work. `jobs.activation.steps` runs before ambient folders are staged, or, without ambient folders, after prompt staging and immediately before artifact upload. Imported steps run before local steps. |
| `agent` | `jobs.agent.setup-steps` → compiler setup checkout/setup → `jobs.agent.pre-steps` → runtime path setup → top-level `pre-steps` → checkout/token/runtime/custom/agent steps |
| `safe_outputs` | `jobs.safe_outputs.setup-steps` → compiler setup checkout/setup → `jobs.safe_outputs.pre-steps` → safe-outputs downloads/prep → GitHub App token minting → safe-output handlers/finalization |
| `conclusion` | Compiler-generated steps only; user `setup-steps`, `pre-steps`, and `steps` are rejected |
| `graders` | Compiler-owned restricted job after conclusion, generated only for custom JavaScript graders; no job customization or inherited environment |
| `detection` | `jobs.detection.setup-steps` → compiler setup checkout/setup → `jobs.detection.pre-steps` → built-in detection steps |
| `unlock` | `jobs.unlock.setup-steps` → compiler setup checkout/setup → `jobs.unlock.pre-steps` → built-in unlock steps |

Built-in job sections support additive `needs` and `if` overrides, for example to gate the generated agent job on a custom setup job:

```yaml wrap
jobs:
  build:
    runs-on: ubuntu-latest
    outputs:
      outcome: ${{ steps.result.outputs.outcome }}
    steps:
      - id: result
        run: echo "outcome=failure" >> "$GITHUB_OUTPUT"

  agent:
    needs: [build]
    if: needs.build.outputs.outcome == 'failure'
```

`jobs.<built-in>.needs` is merged with compiler-generated dependencies, and `jobs.<built-in>.if` is combined with compiler-generated conditions using logical `&&`. `jobs.agent.continue-on-error` accepts a boolean and applies it to the generated agent job; other built-in jobs reject this field. `jobs.<built-in>.timeout-minutes` is accepted for the `agent` and `detection` jobs only; see [Agent and Detection Job Timeouts](#agent-and-detection-job-timeouts).

Example using `timeout-minutes` and `env`:

```yaml wrap
jobs:
  build:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    env:
      NODE_ENV: production
    steps:
      - uses: actions/checkout@v7
      - run: npm ci && npm run build
```

### Agent and Detection Job Timeouts

The generated `agent` and `detection` jobs are bounded by their own
`timeout-minutes` values, independently from the top-level `timeout-minutes`
that bounds the `agentic_execution` step:

| Timeout | Default | GitHub Actions variable |
| --- | --- | --- |
| `agent` job | 60 minutes | `GH_AW_DEFAULT_AGENT_JOB_TIMEOUT_MINUTES` |
| `detection` job and its execution step | 10 minutes | `GH_AW_DEFAULT_DETECTION_JOB_TIMEOUT_MINUTES` |
| `agentic_execution` step (top-level `timeout-minutes`) | 20 minutes | `GH_AW_DEFAULT_TIMEOUT_MINUTES` |

Set those variables at the repository, organization, or enterprise level to
change the defaults without editing frontmatter. When top-level
`timeout-minutes` requests a longer agentic step than the default agent job
budget, the default agent job budget is raised to cover it. When AWF enforces a
literal `container.agentTimeout` on the `agentic_execution` step, the compiler
keeps `GH_AW_TIMEOUT_MINUTES` and AWF's `container.agentTimeout` at the
configured budget, adds 2 minutes of teardown headroom to the Actions step
`timeout-minutes` (up to GitHub Actions' 360-minute step limit), and reserves
10 minutes above the padded step in the implicit default `agent` job timeout
for setup and artifact upload (within runner limits such as 360 minutes on
standard GitHub-hosted runners or 15 minutes on `ubuntu-slim`).

Override either generated job independently when setup or post-processing needs
a different budget:

```yaml wrap
jobs:
  agent:
    timeout-minutes: 90
  detection:
    timeout-minutes: 30
```

Explicit `jobs.agent.timeout-minutes` caps are honored without shrinking
`GH_AW_TIMEOUT_MINUTES` or AWF's `container.agentTimeout`. Where an explicit
job cap, runner limit, or expression-based `timeout-minutes` budget (including
the omitted-timeout default expression) leaves insufficient headroom, AWF
host-timeout deadline ordering ahead of GitHub Actions cancellation is not
guaranteed.

On timeout, GitHub Actions cancels the job's remaining steps and reports the job as `timed_out`. The budget covers setup steps as well as the agentic execution step.

### Job Outputs

Custom jobs can expose outputs accessible in the agentic execution prompt via `${{ needs.job-name.outputs.output-name }}`:

```yaml wrap
jobs:
  release:
    outputs:
      release_id: ${{ steps.get_release.outputs.release_id }}
      version: ${{ steps.get_release.outputs.version }}
    steps:
      - id: get_release
        run: echo "version=${{ github.event.release.tag_name }}" >> $GITHUB_OUTPUT
```

```markdown
Generate highlights for release ${{ needs.release.outputs.version }}.
```

Job outputs must be string values. Quote literals that YAML would otherwise
interpret as booleans, numbers, or null, and use `''` for an empty string:

```yaml
outputs:
  actor_trusted: 'true'
  count: '42'
  missing: 'null'
  empty: ''
```

The compiler preserves these string values for custom jobs, `pre_activation`
(also spelled `pre-activation`), and custom safe-output jobs. Expressions keep their syntax.

## Learn More

- [DeterministicOps](/gh-aw/patterns/deterministic-ops/) — Patterns combining deterministic steps with AI reasoning
- [Frontmatter Reference](/gh-aw/reference/frontmatter/) — Complete frontmatter field reference
- [Custom Safe Outputs](/gh-aw/reference/custom-safe-outputs/) — Custom post-processing jobs for agentic outputs
- [Imports](/gh-aw/reference/imports/) — Composing `pre-agent-steps` and `post-steps` across shared workflows
