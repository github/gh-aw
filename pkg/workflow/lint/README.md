# lint Package

> Extensible, read-only linter for authored AW and native Actions ASTs.

## Overview

Rules inspect parsed workflow ASTs and return structured diagnostics. The runner does not mutate the input. Rules can target the authored `aw` document, the compiled native `actions` workflow, or both; each diagnostic identifies a source path and may include related locations.

## Dependencies

Internal dependencies are `pkg/actionpins`, `pkg/constants`, `pkg/gitutil`, `pkg/logger`, `pkg/semverutil`, `pkg/sliceutil`, `pkg/stringutil`, `pkg/workflow/actions`, `pkg/workflow/actionslanguageservice`, `pkg/workflow/aw`, `pkg/workflow/cachepolicy`, `pkg/workflow/checkoutpolicy`, `pkg/workflow/shellpattern`, and `pkg/workflow/taint`.

## Public API

| Symbol | Description |
|--------|-------------|
| `Input` | Supplies an authored document, a compiled workflow, or both, with source and analysis context. |
| `CommitVerifier` | Optional `Input` dependency that reports `CommitReachability` for SHA-pinned remote references. The package performs no I/O; a nil verifier disables `impostor-commit`. |
| `CommitReachabilityUnknown`, `CommitReachabilityReachable`, `CommitReachabilityUnreachable` | Classify whether a pinned commit is reachable from a branch or tag. |
| `Rule` | Rule identifier, description, severity, applicable AST targets, and check function. |
| `Diagnostic`, `RelatedLocation` | Structured, value-safe lint findings and associated source locations. |
| `ActionAdvisory` | One GitHub Security Advisory matching an action reference. |
| `Runner`, `New` | Validates and constructs a runner from custom rules. |
| `Runner.Rules` | Returns a copy of the runner's registered rules. |
| `Runner.Select` | Creates a runner containing selected rule IDs; unknown IDs are errors. |
| `Runner.Run` | Runs applicable rules against an input and returns diagnostics. |
| `Runner.PrepareWorkerLint` | Runs local checks and returns the ordered completion step for accepted workflows. |

Rule constructors in this package provide built-in checks for expression, permission, checkout, network, artifact, grader, and other workflow policies. Diagnostics are intended to identify source locations without including secret values.

### Built-in Rules

`Default()` returns the built-in runner and registers the following rule
constructors:

| Policy area | Rule constructors |
|-------------|-------------------|
| Expressions and disclosure | `TemplateInjectionRule`, `PromptExpressionRule`, `PromptConditionSyntaxRule`, `SecretLeakRule`, `OTLPSecretLeakRule`, `OverprovisionedSecretsRule` |
| Actions and workflow integrity | `ActionPinRule`, `KnownVulnerableActionsRule`, `VersionCheckRule`, `JobTimeoutRule`, `NeedsConsistencyRule`, `StepReferenceRule`, `WorkflowRunScopeRule`, `ConditionalImportRule`, `PrivateToPublicRule`, `InstallScriptsRule`, `GatewayDispatchLiteralsRule`, `BashCasePatternRule`, `UnquotedCommandAssignmentRule`, `ObfuscationRule`, `UnsoundContainsRule`, `RemoteScriptExecutionRule`, `ImpostorCommitRule`, `UnpinnedPackageExecRule` |
| Permissions, jobs, and checkout | `PermissionScopeRule`, `ExcessivePermissionsRule`, `CustomJobDetectionRule`, `PrivilegedCheckoutRule`, `CheckoutModeRule`, `ForkAssociationRule`, `PullRequestTargetRolesRule`, `UntrustedRolesDetectionRule`, `PullRequestTargetCheckoutRule`, `BotConditionsRule`, `DangerousTriggersRule` |
| Network, tools, images, and sandbox | `NetworkScopeRule`, `PushTargetRule`, `AllowedLabelsRule`, `ToolScopeRule`, `ImageArgumentRule`, `UnpinnedImagesRule`, `HardcodedContainerCredentialsRule`, `SandboxConfigRule`, `FirewallSSLBumpRule` |
| Outputs, artifacts, and cache | `SafeOutputShellExpansionRule`, `SafeOutputCredentialsRule`, `ArtifactExecutionRule`, `ArtipackedRule`, `CachePoisoningRule` |
| Environment-file integrity | `EnvironmentFileInjectionRule`, `InsecureCommandsRule` |
| Grader I/O | `GraderFileIORule` |
| Prompt file access | `FileAccessRule` (specified in [`specs/file-access-lint-spec.md`](../../../specs/file-access-lint-spec.md)) |

`ASTTargets` selects the authored AW AST (`AWAST`), native Actions AST
(`ActionsAST`), or both for a rule. `ASTTargets.String` returns `aw` for AW,
`actions,aw` for both, and `actions` for all other values.
`Severity` is a string type with `Error` and
`Warning` values. `CheckGatewayDispatchLiterals`
is the direct check used by the corresponding built-in rule.

`DangerousTriggersRule` reports privileged `pull_request_target` triggers and
comment triggers when actor admission and GitHub integrity filtering permit
untrusted input; findings map to CTR-008 or CTR-039.

`ImpostorCommitRule` supplements CTR-002 with warning-only fork-network
reachability checks when a verifier is supplied. The compiler trusts only
embedded pins, not workspace action-cache entries, and skips enterprise hosts.
Unique full-reference/step-ID matches map findings to authored suppression
scopes; ambiguous matches retain Actions ownership.

`unpinned-package-exec` warns when POSIX shell steps, MCP scripts, or
authored MCP server commands run or install `npx`/`npm exec`, `npm install -g`,
`uvx`/`uv tool`, `pipx`, `pip`/`uv pip`, or `go install`/`go run` packages
without an exact or immutable version, and when a bare `npm install` should be
`npm ci`. When an AW document is present it checks only authored content, so
compiler-generated steps are not reported. It remains a warning in strict mode.

`unquoted-command-assignment` warns about bare assignments to a conservative
set of common command names in POSIX shell steps and MCP shell scripts. Quote
intentional literals, or use command substitution to capture command output.
It checks standalone assignments and declaration builtins such as `local`,
`export`, and `declare`, but not environment assignments before a command
(for example, `x=pr echo ok`).
It does not attempt to reproduce every ShellCheck SC2209 command name.
