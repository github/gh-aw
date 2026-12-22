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

Typed steps are still being adopted. `WorkflowExecutor` currently returns
`[]GitHubActionStep`, not `[]actions.RunStep`. Keep conversion at the
existing rendering boundary; don't assemble YAML lines in helpers. For a
job that accepts typed steps, see the [activation metadata example](../../pkg/workflow/compiler_yaml.go).

## Verification

Test installation and execution for both agent and detection roles, including
missing credentials and unsupported overrides. Check the parsed steps and
their environment, not indentation. For native audit metrics, register a
decoder by engine ID in [agentlogs](../../pkg/agentlogs/decoder.go) and test
with native log fixtures. Don't add a metrics method to the compiler engine.

Run the [skill's validation and completion checklist](../skills/custom-engine-implementation/SKILL.md#validate).
Do not dispatch a smoke workflow from a Copilot cloud agent run.
