---
description: Implement custom agentic engines in gh-aw
applyTo: "pkg/workflow/*engine*.go"
disable-model-invocation: true
---

# Custom Agentic Engine Implementation Guide

Follow the [custom engine skill](../skills/custom-engine-implementation/SKILL.md)
for engine definitions, registration, tests, documentation and validation.
Prefer a shared Markdown definition. Extend shared behavior before adding a
Go adapter, and explain why the existing runtime cannot express the change.

## Go adapters

Follow the [compiler rules](../../DEVGUIDE.md#1-where-compiler-behavior-belongs).
Check [WorkflowExecutor](../../pkg/workflow/agentic_engine.go) rather than
copying a built-in engine's implementation. `GetInstallationSteps` and
`GetExecutionSteps` receive `*EngineRun` for the selected role, not the
whole workflow. Don't resolve the model again or mutate the run.

Use that same run for provider, fallback, API target and sign-in checks.
For example, pass the detector's run to `GetGeminiAPITarget` even when
the main agent uses Gemini too. The two runs can have different endpoints.
For workflow validation, pass just the section being checked, such as
`workflowData.Engine` for a model catalogue setting. Only project main
agent settings when a check actually needs the main agent's run.

For example, a helper that only packages a trusted, fixed version check
needs the command, not the run:

```go
func versionStep(command string) actions.RunStep {
    return actions.RunStep{
        StepOptions: actions.StepOptions{Name: "Check engine version"},
        Shell:       "bash",
        Run:         command,
    }
}
```

Use [actions.ActionStep](../../pkg/workflow/actions/workflow.go) for an
action instead of a script. Keep untrusted values out of scripts. Pass them
through environment bindings and quote shell expansions. Preserve secret
filtering, custom commands, firewall policy, MCP access and log capture.

Follow [Claude's execution bindings](../../pkg/workflow/claude_engine.go):
pass `e.GetRequiredSecretNames(run)` as the allowlist to
`filteredExecutionEnv(run, env, allowedSecrets)`. This calls
[FilterEnvForSecrets](../../pkg/workflow/engine_helpers.go) before adding
proxy bindings. Use only the returned environment. Filtering does not check
that credentials exist: provide `GetSecretValidationStep` for required
credentials during [activation](../../pkg/workflow/compiler_activation_steps.go).
That interface still takes `*WorkflowData`. Test that an unrelated secret
is excluded and a missing required credential fails without logging its value.

Built-ins return an [installation](../../pkg/workflow/installation.go) from
`getInstallationSteps`. Set `typed` on each step and tag Node and firewall
installers with `installNode` and `installAWF`. Keep the Node condition for
the ARC path step. Detection uses those roles, not names or script text.
Return [engineExecution](../../pkg/workflow/engine_execution.go) from
`prepareExecution`, keeping setup separate from the launch. Use `actions.Step`
for setup and pass expressions through the environment, not the command.
Render only at the public `WorkflowExecutor` boundary with `.actions()` and
`.steps(nil)`. External engines still return `[]GitHubActionStep`.

## Verification

Test installation and execution for both agent and detection roles, including
missing credentials and unsupported overrides. Check the parsed steps and
their environment, not indentation. For native audit metrics, register a
decoder by engine ID in [agentlogs](../../pkg/agentlogs/decoder.go) and test
with native log fixtures. Don't add a metrics method to the compiler engine.

Run the [skill's validation and completion checklist](../skills/custom-engine-implementation/SKILL.md#validate).
Do not dispatch a smoke workflow from a Copilot cloud agent run.
