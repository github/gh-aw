---
title: Threat Detection
description: Configure automated threat detection to analyze agent output and code changes for security issues before they are applied.
sidebar:
  order: 40
disable-agentic-editing: true
---

GitHub Agentic Workflows includes automatic threat detection to analyze agent output and code changes for potential security issues before they are applied. When safe outputs are configured, a threat detection job automatically runs to identify prompt injection attempts, secret leaks, and malicious code patches.

> [!NOTE]
> **External detector deprecated:** [github/gh-aw-threat-detection](https://github.com/github/gh-aw-threat-detection) is no longer used by workflows compiled with gh-aw [v1.4.1](https://github.com/github/gh-aw/releases/tag/v1.4.1) or later. Threat detection now uses the JavaScript detector bundled with the gh-aw setup action. Recompile existing workflows to replace the separately downloaded `threat-detect` binary.

## How It Works

Threat detection provides an additional security layer by analyzing agent output for malicious content, scanning code changes for suspicious patterns, using workflow context to distinguish legitimate actions from threats, and running automatically after the main job completes but before safe outputs are applied.

Detection takes workflow intent from the activation job's prompt, not the agent
artifact. Context added later in the agent job is not part of that reference.
If the activation prompt is unavailable, the detection job fails and safe
outputs are blocked even in warn mode. The same applies when the setup action
revision (for example one pinned with `features.action-tag`) does not stage
the activation prompt as detection input. Recompile and redeploy existing workflow
locks with the updated compiler to use this behavior. If a compiled workflow
has no activation job, detection runs with the workflow intent marked
unavailable; it never falls back to the agent's copy of the prompt.

When the prompt references outputs of jobs that run between activation and the
agent, the activation prompt keeps `__GH_AW_DEFERRED_*__` placeholders. The
detection job reads the same job outputs the agent received and stages them
separately as untrusted runtime inputs, so the detector inspects them without
treating them as workflow intent.

With bundled detection, the execution step streams
the harness’s stdout and stderr to the live Actions log. GitHub Actions applies its
registered masks. The gh-aw credential-pattern redactor applies to saved files only.
The supervisor emits each stdout or stderr line together so interleaved writes
preserve registered mask values. It omits individual lines over 8 MiB with a
notice and continues streaming the session. Unregistered values can appear in
the live log, including values the detector reads from a patch or bundle.
The saved `detection.log` holds the terminal status. The detection artifact
excludes the harness transcript.

Detection sanitizes its files after firewall-log collection and custom post-steps,
before accounting reads or renders them. A second redaction pass covers newly
generated usage files before log rendering, result publication, and artifact
upload. These consumers require successful detection-job redaction; a failed or
skipped redaction blocks publication for an active detection run even when detection
uses `continue-on-error`. When no detection is needed, the redaction passes are
skipped and the job still reports a successful skipped conclusion without reading
detection output files. Exact-value secret inputs are limited to the detection
job's own steps and inherited environment, not unrelated workflow credentials.
GitHub Actions console masking does not sanitize downloadable artifact contents.
Copied firewall files must be valid UTF-8 text no larger than 16 MiB; unsupported
byproducts are removed before upload, and removal failures block publication.

**Security Architecture:**

```text
┌─────────────────┐
│ Agentic Job     │ (Read-only permissions)
│ Generates       │
│ Output & Patches│
└────────┬────────┘
         │ artifacts
         ▼
┌─────────────────┐
│ Threat Detection│ (Analyzes for security issues)
│ Job             │
└────────┬────────┘
         │ configured output policy
         ▼
┌─────────────────┐
│ Safe Output Jobs│ (Scoped writes; warn/strict policy)
│ Create Issues,  │
│ PRs, Comments   │
└─────────────────┘
```

## Default Configuration

Threat detection is **automatically enabled** when safe outputs are configured:

```yaml wrap
safe-outputs:
  create-issue:     # Threat detection enabled automatically
  create-pull-request:
```

The default configuration uses AI-powered analysis to detect prompt injection (malicious instructions manipulating AI behavior), secret leaks (exposed API keys, tokens, passwords, credentials), and malicious patches (code changes introducing vulnerabilities, backdoors, or suspicious patterns).

## Configuration Options

### Basic Enabled/Disabled

Control threat detection with a boolean flag:

```yaml wrap
safe-outputs:
  create-issue:
  threat-detection: true   # Explicitly enable (default when safe-outputs exist)

# Or disable entirely:
safe-outputs:
  create-pull-request:
  threat-detection: false  # Disable threat detection entirely
```

The sandbox runs the JavaScript detector bundled with the setup action, and the
host reads its staged verdict. There is no separate detector release to download.

`features.gh-aw-detection` is deprecated and ignored. After recompilation,
omitted, `true`, and `false` all select bundled detection. Previously, `false`
selected inline detection; it did not disable detection. Remove the flag: the
compiler warns whenever it is present, and a future version may reject it.
Existing locks pinned to older actions keep their behavior until recompiled.

`safe-outputs.threat-detection: false` and `safe-outputs.threat-detection.enabled: false`
still disable the detection job. The runtime guard still skips analysis when
there are no agent outputs or patches. `engine: false` still allows custom
steps without an AI detector.

When migrating an inline workflow, check the [engine requirements](#custom-engine-configuration)
and any custom artifact readers: bundled detection publishes `detection_result.json` and usage evidence
instead of the inline `detection.log` artifact. Raw transcripts and engine
step summaries are excluded from the artifact. Select a
supported detector explicitly with `safe-outputs.threat-detection.engine` if the
main engine does not meet bundled detection requirements. Definition-level
`engine.detection-engine` no longer supplies an inline fallback.

> [!NOTE]
> When a workflow explicitly sets `threat-detection: false`, that setting takes precedence over any imported fragments. Imported shared workflows that configure safe outputs without a `threat-detection` key will not re-enable threat detection in the importing workflow.

### Advanced Configuration

Use object syntax for fine-grained control:

```yaml wrap
safe-outputs:
  create-issue:
  threat-detection:
    enabled: true                    # Enable/disable detection
    prompt: "Focus on SQL injection" # Additional analysis instructions
    steps:                           # Custom steps run before engine execution
      - name: Setup Security Gateway
        run: echo "Connecting to security gateway..."
    post-steps:                      # Custom steps run after engine execution
      - name: Custom Security Check
        run: echo "Running additional checks"
```

**Configuration Fields:**

| Field | Type | Description |
|-------|------|-------------|
| `enabled` | boolean | Enable or disable detection (default: `true` when safe-outputs exist) |
| `prompt` | string | Custom instructions appended to default detection prompt |
| `engine` | string/object/false | AI engine config (`"copilot"`, full config object, or `false` for no AI) |
| `ca-cert` | string/false | Absolute host path to a CA certificate for the detection API proxy. Inherits `sandbox.agent.ca-cert` when unset or empty and the detection engine matches the agent engine; set to `false` to disable inheritance. Requires AWF v0.28.10 or later. |
| `runs-on` | string/array/object | Runner for the detection job (default: GitHub-hosted `ubuntu-latest`; does not inherit workflow `runs-on`, `runs-on-slim`, or `safe-outputs.runs-on`) |
| `steps` | array | Additional GitHub Actions steps to run **before** AI analysis (pre-steps) |
| `post-steps` | array | Additional GitHub Actions steps to run **after** AI analysis (post-steps) |
| `max-ai-credits` | integer | AI Credits cap for the detection run, independent of the main agent budget. Defaults to `400` when unset, with runtime override via `vars.GH_AW_DEFAULT_DETECTION_MAX_AI_CREDITS`. Accepts plain integers; `-1` disables the detection budget. |
| `continue-on-error` | boolean | When `true` (default), detected threats and detection engine failures apply the warn-mode policy (annotate reviewable outputs, convert branch pushes, abort non-reviewable outputs) instead of blocking all safe outputs. When `false`, they fail the detection job and safe outputs are not applied. |
| `report-as-issue` | boolean | When `true` (default), detection warnings/failures create or update the `[aw] Detection Runs` tracking issue. Set to `false` to keep threat detection and its enforcement enabled while skipping the tracking issue; results remain visible in the GitHub Actions run logs. |

### Detector network isolation

Bundled detector sandboxes do not inherit the main workflow’s `network.allowed` grants, vendor sets, tool domains, or runtime ecosystems. They use fixed transport policies and reach inference endpoints through AWF’s API proxy. The compiler does not add custom inference endpoints to detector allow-lists. AWF v0.29.24 independently adds custom API targets to its runtime allow-list, so complete custom-target isolation requires a firewall update. Main-workflow `network.blocked` restrictions still apply. There is no detector-specific general network allow-list.

The npm metadata feature below is a separate trusted runner operation. Its network authorization does not grant the model registry access.

### npm lockfile verification

To check lockfile updates for specific public packages with the default JavaScript detector, name the packages and allow the npm registry:

```yaml
network:
  allowed: [registry.npmjs.org]
safe-outputs:
  create-pull-request:
  threat-detection:
    npm-lockfile-packages: [semver, "@types/node"]
```

On runs with a patch, a runner step requests metadata for the named packages (up to eight). It never sends patch contents, requests tarballs, uses npm credentials, or follows redirects. The detector compares visible `version`, `resolved`, and `integrity` values offline. The model receives comparison results, not registry access. The `node` network grant also permits these lookups; blocked registry access or custom firewall restrictions leave verification unavailable.

Verification covers up to 32 changed tuples visible in individual diff hunks of standard npm v2/v3 `package-lock.json` files, including inspectable bundle diffs. Incomplete hunks, unsupported formats, oversized metadata, and failed lookups do not establish that an update is malicious. A match confirms the recorded metadata, not that the package is safe. Without `npm-lockfile-packages` the verifier makes no requests.

### Issue reporting permissions

When detection is runnable and `report-as-issue` is enabled (the default), the
`conclusion` job and its GitHub App token request `issues: write`. Reusable workflow
callers must grant this permission throughout the caller chain. When
`safe-outputs.github-app` is configured, the App must have **Issues: write** access;
otherwise, token creation can fail. Reusable callers without the required scope
can fail workflow validation before any job runs.

The existing opt-out disables the tracking issue and its detection-specific
permission grant without disabling threat detection or enforcement:

```aw wrap
safe-outputs:
  threat-detection:
    report-as-issue: false
```

Other enabled issue-writing outputs or conclusion reporters can still require
`issues: write`.

### Private CA certificates

The detection job inherits `sandbox.agent.ca-cert` for upstream API proxy TLS verification only when the detection and agent engines match. A non-empty `safe-outputs.threat-detection.ca-cert` overrides the inherited path; set it to `false` to opt out, or leave it unset/empty to use the matching-engine inheritance behavior.

Detection runs on a fresh runner, so the certificate file must also exist there before engine execution. Use detection pre-steps to write it:

```yaml wrap
safe-outputs:
  create-issue:
  threat-detection:
    ca-cert: /tmp/detection-ca.pem
    steps:
      - name: Write CA certificate
        env:
          CA_PEM: ${{ secrets.INTERNAL_CA_PEM }}
        run: printf '%s\n' "$CA_PEM" > /tmp/detection-ca.pem
```

AWF versions before v0.28.10 silently omit `apiProxy.caCert` from the configuration instead of failing compilation. The custom certificate is therefore not used, and connections that require it may fail TLS verification.

## Detection Budget

Threat-detection runs have their own AI Credits budget, separate from the main agent's `max-ai-credits`. Detection does **not** inherit the main agent's budget — both caps apply independently to their respective jobs.

Set `safe-outputs.threat-detection.max-ai-credits` to override the per-run detection budget:

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    max-ai-credits: 750
```

When unset, the compiler emits a runtime resolution that falls back to the built-in default of `400`:

```yaml
${{ vars.GH_AW_DEFAULT_DETECTION_MAX_AI_CREDITS || '400' }}
```

Set the org-wide default with the [`GH_AW_DEFAULT_DETECTION_MAX_AI_CREDITS`](/gh-aw/reference/compiler-enterprise-environment-controls/) GitHub Actions variable. It accepts a plain whole number, or `-1` to disable the configured detection budget. Set `safe-outputs.threat-detection.max-ai-credits: -1` in frontmatter to disable it for a specific workflow. Other variable values, including `K`/`M` suffixes, fall back to the built-in default of `400`. AWF's operator-controlled hard cap still applies when the configured budget is disabled.

## AI-Based Detection (Default)

By default, threat detection uses the same AI engine as your main workflow to analyze output for security threats.

**Example with Default AI Detection:**

```yaml wrap
---
on: push
safe-outputs:
  create-pull-request:
  threat-detection: true  # Uses the workflow's engine for analysis
---

# Code Review Agent

Analyze code and create pull requests with improvements.
```

The AI engine receives the workflow source context and analyzes agent output items (issues, comments, PRs), git patch files with code changes, and workflow intent to distinguish legitimate actions.

**Output Format:**

AI detection produces a structured JSON response:

```json wrap
{
  "prompt_injection": false,
  "secret_leak": false,
  "malicious_patch": false,
  "reasons": []
}
```

If any threat is detected (`true`), default warn mode annotates reviewable outputs, converts branch pushes to review pull requests, and aborts non-reviewable outputs; strict mode fails the detection job and blocks safe outputs. Detector failures follow the same mode-dependent policy; see [Error Handling](#error-handling).

## Custom Prompt Instructions

Enhance AI analysis with domain-specific guidance:

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    prompt: |
      Focus on these additional security concerns:
      - SQL injection vulnerabilities in database queries
      - Cross-site scripting (XSS) in user input handling
      - Unsafe deserialization patterns
      - Hardcoded credentials in configuration files
```

The custom prompt is appended to the default threat detection instructions, providing specialized context for your workflow's domain.

## Detection Model

On GitHub Copilot inference, detection uses the lightweight `detection` model alias, even when the workflow pins its main model. For example, a workflow with `model: copilot/gpt-6-astra` still runs detection on a small model. To choose a different one, set `safe-outputs.threat-detection.model`:

```yaml wrap
model: copilot/gpt-6-astra
safe-outputs:
  create-pull-request:
  threat-detection:
    model: gpt-6-sol
```

Detection keeps the workflow's main model where the alias may not resolve: native Anthropic or OpenAI inference, a custom or bring-your-own-key endpoint, connector inference, and `engine.model-catalog: false`. It also keeps the main model when `GH_AW_MODEL_CATALOG` contains a runtime expression that might disable the catalogue. Repository and organization variables can [change the default](/gh-aw/reference/environment-variables/#model-override-variables) without a workflow change. Restrict who can modify those variables, or pin a concrete detector model when its identity must be reviewed with the workflow.

`models.allowed` and `models.blocked` restrict the main agent's job, not detection. If detection must stay on an approved model, set `safe-outputs.threat-detection.model`.

This default changes on recompilation. To keep detection on the main model, set the same model explicitly.

## Custom Engine Configuration

Bundled detection uses the same engine as the main agent by default: Copilot, Claude, Codex, Pi, Gemini, Agy, or a compatible imported engine. Provider selection does not substitute a different detector. Use `safe-outputs.threat-detection.engine` to override that choice.

Copilot, Claude, and Codex can replace a different main engine. Pi, Gemini, and Agy can currently detect only for the same main engine; requesting them as a cross-engine replacement is a compile-time error. Imported replacement engines must meet the requirements below. An unsupported selection fails compilation instead of silently falling back.

This default changes on recompilation. To retain the old detector engine, explicitly select it in `safe-outputs.threat-detection.engine`.

When the resolved detection engine matches the main engine, detection inherits `engine.env`, `api-target`, and model aliases. Detection-specific environment values take precedence, including empty values.

When the engines differ, detection does not inherit the main engine's environment, API target, or custom model aliases. This prevents provider URLs, API keys, and custom headers from reaching an unrelated engine. Configure any required provider settings under `safe-outputs.threat-detection.engine.env`; built-in model aliases remain available.

The conclusion job emits a warning when detection runs but produces no security verdict, including engine failures and unparseable results. Intentionally skipped detection does not emit this warning. The warning does not change `continue-on-error` behavior.

**String Format:**

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    engine: copilot  # Use Copilot instead of main workflow engine
```

**Object Format:**

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    engine:
      id: copilot
      max-turns: 3
```

**Disable AI Engine:**

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    engine: false    # No AI analysis, only custom steps
    steps:
      - name: Custom Scanning
        run: |
          # Run your own security tools
          ./security-scan.sh
```

Custom-only scanners can write a verdict to `/tmp/gh-aw/threat-detection/detection_result.json` or a `THREAT_DETECTION_RESULT:` line in `/tmp/gh-aw/threat-detection/detection.log`. The conclusion step reads that verdict and applies `continue-on-error`; no AI detector or paired `detection_result_full.json` is required. Custom-only verdict files and raw logs are not uploaded as detection artifacts.

### Pi with a BYOK Provider

When the main engine is Pi, bundled detection also uses Pi. Pi uses the same provider resolution and AWF API proxy as the main agent, including custom endpoints. For example, this configuration uses OpenRouter credentials for both jobs:

```yaml wrap
engine:
  id: pi
  model: openrouter/vendor/model
  model-provider: openai
  model-catalog: false
  env:
    OPENAI_BASE_URL: https://openrouter.ai/api/v1
    CODEX_API_KEY: ${{ secrets.OPENROUTER_API_KEY }}
safe-outputs:
  noop:
  threat-detection:
    engine:
      id: pi
      model-provider: openai
      model-catalog: false
```

Replace `vendor/model` with the provider's model ID. `model-catalog: false` passes that ID through without catalog lookup. Detection inherits the main Pi model and environment; set `safe-outputs.threat-detection.model` to use a different model. Pi cannot currently be selected as a detector for a different main engine. Copilot credentials are not required for this configuration.

Pi detection runs a fresh SDK session with the detector's prompt and reporting tool. Main-agent prompts, sessions, skills, and custom drivers are not reused. Omit the detection engine override to inherit Pi automatically.

### Verdicts and compatibility

Newly compiled AI detection jobs use only the bundled detector. Its reporting tool writes structured verdict files; conclusion validates those files before publishing detection outputs. Missing or malformed verdicts are detection failures, never clean results.

The bundled detector inspects at most four Git bundles. If there are more bundles, or the replayed checkouts cannot supply a prerequisite commit for an incremental bundle, the detector fails without issuing a verdict. The configured `continue-on-error` policy still determines how safe outputs are handled.

When the agent produces a patch, detection tries to restore each recorded checkout. Skipped checkouts are not replayed. If preparation of a runtime repository list fails, detection skips the local checkout action and its finalization step. Restoration is best effort, but credential verification runs even after failure and must succeed before the detector runs.

Checkout replay uses independent job credentials. If the agent's checkout token comes from a step output, configure `checkout.detection-github-token` or `checkout.detection-github-app` without changing agent or safe-output authentication. See [Threat Detection Checkout Authentication](/gh-aw/reference/checkout/#threat-detection-checkout-authentication) for scope, environment expressions, and migration examples.

The local `detection.log` remains available for redaction, usage accounting, and failure diagnostics, including the bundled `THREAT_DETECTION_STATUS:` marker. It is not uploaded as a detection artifact. The `THREAT_DETECTION_RESULT:` log contract remains supported for custom-only scanners (`engine: false`), and audit/log readers continue to understand artifacts from historical inline runs. Existing locks pinned to older actions keep their original behavior until recompiled.

### Workflows Using a Custom Engine

Bundled detection selects the imported main engine automatically. Its definition must declare `behaviors.harness-script`, `behaviors.execution.command-name`, and `behaviors.secret-strategy: universal-llm-consumer`, without direct-auth bindings. The definition must be imported so the compiler can capture its runtimes and setup prerequisites. Missing requirements fail compilation with guidance to choose a supported replacement or disable AI detection.

For imported harnesses using the shared automatic selector, including Aider and OpenCode, an explicit or inherited `copilot/auto` resolves through AWF before detection starts when the model catalogue is enabled and the proxy advertises `/select-model`. Selection uses the detector's provider and the harness's supported endpoint and effort. An unavailable selection stops detector startup. This tier selection is independent of main-agent task routing and does not overwrite main-agent model-resolution records.

Use a provider-qualified model such as `copilot/gpt-5.2` unless the definition supplies the provider prefix. The compiler also validates setup dependencies and rejects incomplete model selection. Existing imported replacement detectors remain supported when these requirements are satisfied.

The definition-level `detection-engine` field does not select or opt into bundled detection; it is accepted for compatibility and ignored. The workflow-level `safe-outputs.threat-detection.engine` is the bundled path's only selection override.

The harness receives its normal executable and arguments, reads the assessment from the file named by `GH_AW_PROMPT`, and records a verdict with `threat_detection_result` on `PATH`. The detection job installs the selected engine's prerequisites; it doesn't rerun the consuming workflow's `pre-agent-steps`.

A positive `safe-outputs.threat-detection.max-turns` also caps AWF API proxy requests across retries. A lower detection-engine proxy limit still applies. When `max-turns` is omitted or zero, Pi, Gemini, Agy, and imported engines use a proxy ceiling of 50; Copilot, Claude, and Codex retain their normal proxy limit. The proxy does not count local tool calls.

> [!CAUTION]
> The sandbox submits a candidate report. Only the host writes the final verdict, after a successful sandbox run and a separate eligibility check against the original staged evidence. This protects verdict publication; it does not restrict which tools the imported harness offers the model or establish that a structurally valid judgment is correct.

For an imported engine that cannot perform detection, configure the replacement in the consuming workflow:

```yaml wrap
safe-outputs:
  create-issue:
  threat-detection:
    engine: claude
```

See the [Bundled Detection Engine Specification](/gh-aw/specs/bundled-detection-engine-specification/) for the support contract and requirements for adding engines.

## Custom Detection Steps

Add specialized security scanning tools alongside or instead of AI detection. You can run steps **before** the AI engine (for setup, gateway connections, etc.) and steps **after** (for additional scanning based on AI results).

### Pre-Steps (`steps:`)

Steps defined under `steps:` run **before** the AI engine executes. Use these for setup tasks such as connecting to a private AI gateway, installing security tools, or preparing artifacts.

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    steps:
      - name: Connect to Security Gateway
        run: |
          echo "Setting up secure connection to analysis gateway..."
          # Authentication and connection setup
```

### Post-Steps (`post-steps:`)

Steps defined under `post-steps:` run **after** the AI engine completes its analysis. Use these for additional security scanning, reporting, or cleanup.

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    post-steps:
      - name: Run Security Scanner
        run: |
          echo "Scanning agent output for threats..."
          # Your custom security logic here

      - name: Check for Secrets
        uses: trufflesecurity/trufflehog@main
        with:
          path: /tmp/gh-aw/threat-detection/
```

**Available Artifacts:** Custom steps have access to `/tmp/gh-aw/threat-detection/prompt.txt` (workflow prompt), `agent_output.json` (safe output items), and `aw.patch` (git patch file). gh-aw also stages `/tmp/gh-aw/threat-detection/aw-prompts/prompt-template.txt`, `/tmp/gh-aw/threat-detection/aw-prompts/prompt-import-tree.json`, `/tmp/gh-aw/threat-detection/aw_info.json`, and any restored `/tmp/gh-aw/threat-detection/comment-memory/*.md` files so detectors can analyze prompt structure, activation context, and persisted comment memory.

**Execution Order:** Download artifacts → Stage detection inputs → Execute pre-steps (`steps:`) → Run AI analysis (if enabled) → Execute post-steps (`post-steps:`) → Upload detection log.

### Prompt Provenance Artifacts

`prompt-import-tree.json` retains `version: 1` and adds `trust` to its root and every import node, including nested and cached imports.

| `trust` | Source and capabilities |
|---|---|
| `author` | Locally assembled system/user prompt or repository-local author file; imports and compiler-selected non-secret expression bindings are supported |
| `untrusted` | External content in older artifacts; current prompt assembly does not fetch remote imports |
| Missing | Older artifact with unknown trust; do not infer author capabilities |

The runtime assigns labels from provenance, not imported text. Current trees contain only local author sources, including nested and cached imports; remote targets fail before fetching or tree insertion. A node's label does not establish the safety of its interpolated values. Cached nodes retain their own label and pre-expansion `rawContent`, even when `children` is empty because expansion already occurred. Labels are inspection metadata, not permission grants or proof against prompt injection. Content retrieved later by the agent inside the AWF sandbox is not a prompt-assembly import node.

`prompt-template.txt` records the assembled template before interpolation-stage processing. The main author source is part of that assembled prompt rather than a separate runtime-import child. Keep the template and import tree alongside the final prompt when analyzing provenance.

## Example: LlamaGuard Integration

Use Ollama with LlamaGuard 3 for specialized threat detection running after AI analysis:

```yaml wrap
---
on: push
engine: copilot
safe-outputs:
  create-pull-request:
  threat-detection:
    post-steps:
      - name: Ollama LlamaGuard 3 Scan
        uses: actions/github-script@v8
        with:
          script: |
            // Install and start Ollama service
            await exec.exec('curl', ['-fsSL', 'https://ollama.com/install.sh', '-o', '/tmp/install.sh']);
            await exec.exec('sh', ['/tmp/install.sh']);
            exec.exec('ollama', ['serve'], { detached: true });

            // Pull model and scan output
            await exec.exec('ollama', ['pull', 'llama-guard3:1b']);
            const content = require('fs').readFileSync('/tmp/gh-aw/threat-detection/agent_output.json', 'utf8');
            const response = await exec.getExecOutput('curl', [
              '-X', 'POST', 'http://localhost:11434/api/chat',
              '-H', 'Content-Type: application/json',
              '-d', JSON.stringify({ model: 'llama-guard3:1b', messages: [{ role: 'user', content }] })
            ]);

            const result = JSON.parse(response.stdout);
            const verdict = (result.message?.content ?? '').trim().toLowerCase();
            const isSafe = verdict === 'safe';
            if (!isSafe) core.setFailed('LlamaGuard did not return a safe verdict');

timeout-minutes: 20
---

# Code Review Agent
```

> [!TIP]
> For a complete implementation with error handling and service readiness checks, see `.github/workflows/shared/ollama-threat-scan.md` in the repository.

## Combined AI and Custom Detection

Use both AI analysis and custom tools for defense-in-depth:

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    prompt: "Check for authentication bypass vulnerabilities"
    engine: copilot
    post-steps:
      - name: Static Analysis
        run: |
          # Run static analysis tool
          semgrep --config auto /tmp/gh-aw/threat-detection/

      - name: Secret Scanner
        uses: trufflesecurity/trufflehog@main
        with:
          path: /tmp/gh-aw/threat-detection/aw.patch
```

## Example: Private AI Gateway

Connect to a private AI gateway before running the detection engine:

```yaml wrap
safe-outputs:
  create-pull-request:
  threat-detection:
    steps:
      - name: Connect to AI Gateway
        run: |
          # Authenticate and set up connection to private AI gateway
          echo "Setting up gateway connection..."
          ./scripts/setup-gateway.sh
    engine:
      id: copilot
```

## Error Handling

**Threat Findings and Detector Failures:**

A detected threat has reason `threat_detected`. A detector execution failure (for example a provider outage or retired model) has reason `agent_failure`; an invalid result has reason `parse_error`. The latter two mean the security assessment is incomplete, not that a threat was found or that the output is clean.

For detected threats, detector failures, and invalid results, enforcement depends on `safe-outputs.threat-detection.continue-on-error`:

- **Warn mode** (`continue-on-error: true`, the default): the run continues and detection concludes `warning`. Safe outputs get the warn-mode policy from the [safe outputs specification](/gh-aw/specs/safe-outputs-specification/) instead of being applied as if detection passed:
  - Reviewable outputs (such as `create-issue`, `add-comment`, `create-pull-request`) carry a `[!CAUTION]` block, `agentic threat detected` label string, and `<!-- gh-aw-threat-detected -->` marker for an actual threat; detector failures use a `[!WARNING]` block, `Threat detection engine error` label string, and `<!-- gh-aw-threat-engine-error -->` marker.
  - `push-to-pull-request-branch` falls back to a review pull request with the same warning.
  - Non-reviewable outputs (such as `merge-pull-request`, `close-issue`, `assign-to-agent`) are not applied and are reported as failures in the step summary.
- **Strict mode** (`continue-on-error: false`): the detection job fails and safe outputs are not applied.

**When Detection Returns a Warning:**

A warning conclusion describes enforcement mode, not the severity or absence of a threat. Reviewable outputs can proceed, but require human review before follow-up automation. When `create-pull-request` is the safe output, the handler submits a `REQUEST_CHANGES` pull request review whose body includes the detection reason and a link to the workflow run logs. If a `request_review` protected-files gate also fires in the same run, both signals are composed into a single review body separated by a horizontal rule. Configure repository merge protections to enforce the intended review requirement; a warning marker or label alone is not a platform approval gate.

**Opting Out of Tracking Issues:**

By default, a warning or failure conclusion also creates or updates a `[aw] Detection Runs` tracking issue in the repository and posts a comment describing the run. This is useful for auditing automation health, but not every repository wants detector diagnostics (such as `parse_error` reports) surfaced alongside user-facing issues.

Comments categorize the structured reason as `threat_finding` (`threat_detected`), `detector_execution_failure` (`agent_failure`), or `detector_result_invalid` (`parse_error`). Missing or unrecognized reasons are `detection_outcome_unknown`; unrecognized reason text is omitted. Execution failures and invalid results leave the security assessment incomplete, rather than proving a threat or a clean result. The category is independent of the warning/failure conclusion and does not change enforcement. Comments omit agent text and detection payloads; existing comments are not rewritten.

Set `report-as-issue: false` to keep threat detection and its enforcement fully active while skipping the tracking issue entirely:

```yaml wrap
safe-outputs:
  create-issue:
  threat-detection:
    report-as-issue: false
```

Detection still runs, `continue-on-error` behavior is unchanged, and results remain available in GitHub Actions diagnostics and logs.

For a diagnostic-only conclusion job, disable all issue reporting at once:

```aw wrap
safe-outputs:
  report-issues: false
```

This overrides the individual conclusion reporting settings without disabling detection. Issue-backed work queue workers, steering, issue-writing status comments or reaction cleanup, and explicit `jobs.conclusion.permissions` requesting `issues: write` are incompatible and cause compilation errors. Other safe-output jobs retain their own permissions. The conclusion job still uses `actions: read` to collect job timing data.

## Supply Chain Protection (Protected Files)

Beyond AI-powered threat detection, GitHub Agentic Workflows includes a static, rule-based protection layer that guards against **supply chain attacks** — cases where an AI agent could (intentionally or accidentally) modify files that control how software is built, tested, or deployed.

### The Threat

An AI agent operating in a repository can be tricked (through prompt injection or misconfigured tasks) into modifying:

- **Dependency manifests** (`package.json`, `go.mod`, `requirements.txt`, `Gemfile`, `pom.xml`, etc.) — changing what third-party code is installed.
- **CI/CD configuration** (`.github/workflows/*.yml`, `.github/dependabot.yml`, etc.) — altering how and when pipelines run, potentially exfiltrating secrets or bypassing security checks.
- **Agent instruction files** (`AGENTS.md`, `CLAUDE.md`, `.claude/settings.json`, `.agents/`, etc.) — redirecting the AI agent's behavior on subsequent runs.

### Default Remediation

Protected file protection is **enabled by default** for `create-pull-request` and `push-to-pull-request-branch`. Any patch that touches a protected file or directory causes the safe output to fail with a clear error:

```
Cannot create pull request: patch modifies protected files (package.json).
Set protected-files: fallback-to-issue to create a review issue instead.
```

This error is also surfaced as a **🛡️ Protected Files** section in the agent failure issue or comment created by the conclusion job.

### Policy Options

Configure how each safe output handles protected file changes using the `protected-files` field:

| Value | Behavior |
|-------|-----------|
| `request_review` (default) | Create the pull request and submit a `REQUEST_CHANGES` review listing the protected files. A human reviewer must approve before merge. |
| `blocked` | Hard-block: the safe output fails with an error message |
| `allowed` | No restriction — all protected file changes are permitted |
| `fallback-to-issue` | Create a review issue instead of a PR / push, so a human can inspect and apply the changes manually |

```yaml wrap
safe-outputs:
  create-pull-request:
    protected-files: fallback-to-issue  # human review required for protected file changes

  push-to-pull-request-branch:
    protected-files: fallback-to-issue  # create issue instead of pushing protected file changes
```

### Protected Files

The protection list is composed of four sources:

1. **Runtime dependency manifests** — one entry per supported package manager (npm, Go, Python, Ruby, Java, Rust, Elixir, Haskell, .NET, Bun, Deno, uv).
2. **Engine instruction files** — added automatically based on the active AI engine:
   - **Copilot**: `AGENTS.md`
   - **Claude**: `CLAUDE.md`; directory prefix `.claude/`
   - **Codex**: `AGENTS.md`; directory prefix `.codex/`
3. **Repository security configuration** — the `.github/` and `.agents/` path prefixes (`.github/` covers GitHub Actions workflows, Dependabot config; `.agents/` covers generic agent instruction and configuration files).
4. **Repository access control files** — matched by filename anywhere in the repository: `CODEOWNERS` (governs required code reviewers; valid at the repository root, `.github/`, or `docs/`).

> [!TIP]
> If your workflow is explicitly designed to update dependencies or CI configuration, set `protected-files: allowed` for that safe output. In repositories where human oversight is preferred, `protected-files: fallback-to-issue` provides a middle ground: the agent performs all other operations normally, and a review issue is created for runs that involve protected files.

## Troubleshooting

| Issue | Solution |
|-------|----------|
| **AI detection always fails** | Review custom prompt for overly strict instructions, check if legitimate patterns trigger detection, adjust prompt context, or temporarily disable to test |
| **Custom steps not running** | Verify YAML indentation, ensure steps array is properly formatted, review compilation output, check if AI detection failed first |
| **Large patches cause timeouts** | Increase `jobs.detection.timeout-minutes` (10 minutes by default, or `vars.GH_AW_DEFAULT_DETECTION_JOB_TIMEOUT_MINUTES`), configure `max-patch-size`, truncate content before analysis, or split changes into smaller PRs |
| **False positives** | Refine prompt with specific exclusions, adjust tool thresholds, add workflow context explaining patterns, review detection logs |

## Learn More

- [Safe Outputs Reference](/gh-aw/reference/safe-outputs/) - Complete safe outputs configuration
- [Security Guide](/gh-aw/introduction/architecture/) - Overall security best practices
- [Custom Safe Outputs](/gh-aw/reference/custom-safe-outputs/) - Creating custom output types
- [Frontmatter Reference](/gh-aw/reference/frontmatter/) - All configuration options
