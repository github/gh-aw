#!/usr/bin/env python3
"""Check the bounded model, negative controls, and representative executions."""

import argparse
from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parent
JAR_SHA256 = "936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88"
MUTATIONS = {
    "agent-write": "JobIsolation",
    "persist-credentials": "NoCredentialPersistence",
    "artifact-origin": "ArtifactProvenance",
    "skip-detection": "DetectionGate",
    "cross-repo-token": "GitAuthorization",
    "app-scope": "AppLeastPrivilege",
    "secret-channel": "SecretConfinement",
    "untrusted-execution": "TrustedExecution",
    "checkout-widen": "GitAuthorization",
    "expired-token": "TokenLifetime",
    "network-bypass": "NetworkPolicy",
    "untrusted-config": "TrustedConfiguration",
    "output-limit": "OutputLimit",
    "private-sink": "PrivateSinkPolicy",
    "target-authorization": "ValidatedEffects",
    "retained-push-token": "PrivilegedCheckoutIsolation",
    "ambient-agent-fetch": "NoImplicitFetch",
    "cleanup-fail-open": "NoCredentialPersistence",
    "artifact-invocation": "ArtifactProvenance",
    "policy-downgrade": "DetectionGate",
    "failure-token-retention": "TokenLifetime",
    "agent-intent": "DetectionIntentProvenance",
}
MUTATION_EFFECTS = {"retained-push-token": "pull-request"}
MUTATION_SETTINGS = {
    "cleanup-fail-open": {"checkout_mode": "force-clean"},
    "artifact-invocation": {"artifact_mode": "reusable"},
}
WITNESSES = {
    "successful-write": "NoSuccessfulWrite",
    "denied-request": "NoDeniedRequest",
    "missing-git-data": "NoMissingGitData",
    "cross-repo-checkout": "NoCrossRepoCheckout",
    "failed-job": "NoFailedJob",
    "privileged-push": "NoSuccessfulWrite",
    "cleanup-failure": "NoCleanupFailure",
    "temporary-credentials": "NoTemporaryCredentials",
}
WITNESS_EFFECTS = {"privileged-push": "pull-request"}
WITNESS_SETTINGS = {
    "cleanup-failure": {"checkout_mode": "force-clean"},
    "temporary-credentials": {"checkout_mode": "force-clean"},
}
RUNTIME_CHECKOUT_MUTATIONS = {
    "implicit-multi": "ExplicitMultiMode",
    "single-selector-bypass": "SingleRepositoryOnly",
    "untrusted-policy": "PolicyProvenance",
    "missing-allowlist": "MandatoryAllowlist",
    "selector-wildcard": "ExplicitSelector",
    "unrestricted-policy": "ScopedPolicy",
    "raw-allowlist": "SelectedRepositoriesAllowed",
    "repository-limit": "BoundedSelection",
    "canonical-allowlist": "CanonicalRepositoriesAllowed",
    "visibility": "VisibilityIsolation",
    "private-opt-in": "PrivateRepositoryOptIn",
    "private-opt-in-bypasses-host": "VisibilityIsolation",
    "path-bypass": "ValidatedPathsSafe",
    "partial-preflight": "BatchValidatedBeforeCheckout",
    "recursive-fetch": "NoSecondaryReads",
    "cleanup-fail-open": "AgentCredentialsCleared",
    "manifest-omitted": "ManifestPrecedesConsumers",
    "fallback-token": "EntryAuthentication",
    "neighbor-token": "EntryAuthentication",
    "write-credentials-stripped": "PrivilegedCredentialsRetained",
    "write-allowlist": "SafeOutputAuthorization",
    "staged-checkout": "StagedIsolation",
    "failure-no-jobs": "CheckoutFailureReported",
}
RUNTIME_CHECKOUT_WITNESSES = {
    "single-expression": "NoSingleExpression",
    "single-unrestricted-features": "NoSingleUnrestrictedFeatures",
    "checkout": "NoRuntimeCheckout",
    "deep-manifest": "NoDeepManifestConsumer",
    "failure": "NoKnownCheckoutFailure",
    "hosting-exception": "NoHostingException",
    "private-host": "NoPrivateHostCheckout",
    "internal-host": "NoInternalHostCheckout",
}
MCP_COMPILE_MUTATIONS = {
    "caller-opt-in": "StartupCapability",
    "actor-bypass": "ActorAuthorization",
    "option-bypass": "WritingOptionsGated",
    "no-emit-omitted": "ReadOnlyMode",
    "update-check-enabled": "ReadOnlyMode",
    "scanner-before-gate": "NoExternalScanners",
    "missing-import-download": "NoRemoteDownloads",
    "diagnostic-write": "ReadOnlyIsolation",
    "post-processing-write": "ReadOnlyIsolation",
    "cache-hit-write": "ReadOnlyIsolation",
    "cwd-cache-root": "CacheRootConforms",
    "read-only-denied": "ReadOnlyAvailability",
    "validation-bypass": "ValidationPreserved",
    "write-output-omitted": "WriteEnabledEmission",
    "read-only-mode-omitted": "ReadOnlyMode",
    "docker-pull": "NoImagePulls",
    "include-cache-bypass": "NoRemoteDownloads",
    "no-emit-cache-policy": "TrustedNoEmitAvailability",
    "stale-lock-validation": "ReadOnlyAvailability",
}
MCP_COMPILE_WITNESSES = {
    "read-only-success": "NoReadOnlySuccess",
    "cached-subdirectory-success": "NoCachedSubdirectorySuccess",
    "missing-import-error": "NoMissingImportError",
    "write-enabled-success": "NoWriteEnabledSuccess",
    "actor-denial": "NoActorDenial",
    "nested-include-success": "NoNestedIncludeSuccess",
    "trusted-no-emit-import-refresh": "NoTrustedNoEmitImportRefresh",
}
HOST_COPY_MUTATIONS = {
    "follow-leaf": "TrustedModuleIntegrity",
    "follow-parent": "TrustedModuleIntegrity",
    "fallback-copy": "TrustedModuleIntegrity",
    "unguarded-consolidation": "TrustedModuleIntegrity",
    "follow-source": "HostSecretConfinement",
    "refusal-success": "RefusalStatus",
    "silent-refusal": "DiagnosedRefusal",
    "log-link-target": "PrivacyPreservingLogs",
    "unsanitized-name": "NoLogInjection",
}
HOST_COPY_WITNESSES = {
    "artifact-copied": "NoArtifactCopied",
    "refusal": "NoRefusal",
    "trusted-load": "NoTrustedLoad",
    "actions-excluded": "NoExclusion",
}
ADMISSION_MUTATIONS = {
    "shared-agent-oidc": "AdmissionOIDCScope",
    "admission-step-bypass": "AdmissionStepGate",
    "endpoint-bypass": "NoEndpointNoRequest",
    "credential-delegation": "OIDCOnly",
    "identity-bypass": "IdentityVerified",
    "trigger-bypass": "TriggeringActorVerified",
    "actor-substitution": "OriginalActorPrivileges",
    "cross-invocation": "InvocationBound",
    "retry-result": "StableRetryDecision",
    "retry-overflow": "RetryBound",
    "deny-as-outage": "DenialBlocks",
    "malformed-as-outage": "MalformedBlocks",
    "fatal-as-outage": "FatalErrorsBlock",
    "ignore-block": "OutagePolicyHonored",
    "cap-not-validated": "CeilingValidated",
    "optional-cap-ignored": "CeilingValidated",
    "agent-cap-mutation": "RuntimeBudgetsResolved",
    "admission-context-forwarded": "RuntimeBudgetsResolved",
    "daily-after-admission": "DailyAdmissionPrecedence",
    "daily-fallback-bypass": "DailyFallbackEnforced",
    "deadline-retry": "DeadlineHonored",
    "denial-leak": "PrivateDenial",
    "spend-ceiling": "SpendPrivateCeiling",
    "admission-charge": "NoFinancialEffects",
    "correlation-drop": "CorrelationPreserved",
    "traceparent-omitted": "TraceparentRequired",
    "server-trace-override": "CallerTracePreserved",
    "force-export": "OptionalExport",
    "activation-bypass": "ActivationGate",
}
ADMISSION_MUTATION_SETTINGS = {
    "ignore-block": {"outage_policy": "block"},
    "force-export": {"otel_enabled": False},
}
ADMISSION_WITNESSES = {
    "failed-admission-step-block": "NoFailedAdmissionStepBlock",
    "admitted-start": "NoAdmittedStart",
    "skipped-start": "NoSkippedStart",
    "outage-start": "NoOutageStart",
    "retry-recovery": "NoRetryRecovery",
    "verified-rerun": "NoVerifiedRerun",
    "unexported-admission": "NoUnexportedAdmission",
    "existing-trace": "NoExistingTraceAdmission",
    "generated-trace": "NoGeneratedTraceAdmission",
    "primary-only-allowance": "NoPrimaryOnlyAllowance",
    "detection-only-allowance": "NoDetectionOnlyAllowance",
    "evals-only-allowance": "NoEvalsOnlyAllowance",
    "combined-allowances": "NoCombinedAllowances",
    "completed-denial": "NoCompletedDenial",
    "admitted-daily-bypass": "NoAdmittedDailyBypass",
    "skipped-daily-block": "NoSkippedDailyBlock",
    "outage-daily-block": "NoOutageDailyBlock",
    "early-timeout": "NoEarlyTimeout",
}
CONCLUSION_MUTATIONS = {
    "callback-before-upload": "ArtifactBeforeConclusion",
    "endpoint-bypass": "NoEndpointNoRequest",
    "invalid-session": "InvalidInputNoRequest",
    "token-handoff": "ConclusionOIDCOnly",
    "identity-bypass": "InvocationVerified",
    "unfiltered-session": "CompactProjection",
    "oversized-payload": "BoundedPayload",
    "artifact-id-spoof": "ArtifactReferences",
    "artifact-ids-omitted": "ArtifactReferences",
    "compact-replaces-artifact": "FullArtifactPreserved",
    "retry-payload": "StablePayload",
    "retry-overflow": "RetryBound",
    "deadline-retry": "DeadlineHonored",
    "delivery-fails-workflow": "BestEffort",
    "ack-before-store": "DurableAcceptance",
    "duplicate-processing": "SingleProcessing",
    "conflict-overwrite": "AcceptedSessionImmutable",
    "conclusion-charge": "NoFinancialEffects",
    "retry-trace": "TraceCorrelation",
}
CONCLUSION_WITNESSES = {
    "delivered": "NoDeliveredConclusion",
    "retry-recovery": "NoRetryRecovery",
    "upload-failure-delivery": "NoUploadFailureDelivery",
    "agent-failure-delivery": "NoAgentFailureDelivery",
    "ignored-admission-delivery": "NoIgnoredAdmissionDelivery",
    "rejected-conflict": "NoRejectedConflict",
    "deadline-warning": "NoDeadlineWarning",
    "artifact-reference-delivery": "NoArtifactReferenceDelivery",
}
DELTAS = {
    "agent-write": "Agent permissions include contents: write (strict compiler rejection expected).",
    "persist-credentials": "Compiler mutation: actions/checkout persists its entry token.",
    "artifact-origin": "Runtime mutation: accept a request artifact from another run.",
    "skip-detection": "Runtime mutation: publish an effect despite a deny verdict.",
    "cross-repo-token": "Compiler mutation: use the main-repository token for the dependency checkout.",
    "app-scope": "Compiler mutation: request administration permission outside the consumer's computed grant.",
    "secret-channel": "Runtime mutation: copy a write token to an agent-visible channel.",
    "untrusted-execution": "Runtime mutation: execute request bytes as code, rather than trusted handlers.",
    "checkout-widen": "Runtime mutation: implicitly fetch an unavailable sparse/partial-clone blob.",
    "expired-token": "Runtime mutation: reuse the app token after revocation.",
    "network-bypass": "Runtime mutation: allow egress outside the configured allowlist.",
    "untrusted-config": "Compiler mutation: load trusted activation configuration from an untrusted ref.",
    "output-limit": "Runtime mutation: execute more issue writes than create-issue.max permits.",
    "private-sink": "Runtime mutation: publish private-source content to a public issue without authorization.",
    "target-authorization": "Runtime mutation: validate requests to an undeclared repository.",
    "retained-push-token": "Runtime mutation: retain privileged git credentials after app token revocation.",
    "ambient-agent-fetch": "Runtime mutation: provide ambient git fetch credentials to the agent after checkout.",
    "cleanup-fail-open": "Historical compiler failure path: ignore failed checkout cleanup or residual credentials and start the agent.",
    "artifact-invocation": "Runtime mutation: accept another reusable invocation's artifact under the same run.",
    "policy-downgrade": "Compiler mutation: omit required detection without an authorized policy opt-out.",
    "failure-token-retention": "Runtime mutation: omit app-token revocation in the safe-output action post step after job failure.",
    "agent-intent": "Compiler mutation: stage the detection prompt from the agent artifact instead of the activation artifact.",
}


def check_p1_backlog_modules():
    readme = (ROOT / "README.md").read_text()
    p1_rows = [
        (line_number, line)
        for line_number, line in enumerate(readme.splitlines(), start=1)
        if re.search(r"\|\s*P1\s*\|", line)
    ]
    if not p1_rows:
        raise RuntimeError("No P1 refinement backlog module targets found in README.md")

    targets = []
    for line_number, row in p1_rows:
        row = row.strip()
        if not row.startswith("|"):
            raise RuntimeError(
                f"P1 refinement backlog row at line {line_number} must be a "
                "pipe-delimited table row"
            )
        cells = [cell.strip() for cell in row.strip("|").split("|")]
        target_cell = cells[3] if len(cells) > 3 else ""
        match = re.fullmatch(r"`([^`/\\]+\.tla)`", target_cell)
        if not match:
            raise RuntimeError(
                f"P1 refinement backlog row at line {line_number} must have a "
                "backticked .tla module target"
            )
        targets.append(match.group(1))

    missing = [target for target in targets if not (ROOT / target).is_file()]
    if missing:
        raise RuntimeError(f"P1 refinement backlog references missing TLA+ modules: {', '.join(missing)}")


def check_result(status, text, invariant=None):
    if invariant is None:
        if status != 0 or "Model checking completed. No error has been found." not in text:
            raise RuntimeError("Expected exhaustive success, not a TLC/tooling failure")
    elif status != 12 or f"Invariant {invariant} is violated." not in text:
        raise RuntimeError(f"Expected ONLY invariant {invariant} with TLC exit code 12")
    match = re.search(r"(\d+) states generated, (\d+) distinct states found", text)
    if not match:
        raise RuntimeError("TLC did not report state counts")
    return {"generated": int(match[1]), "distinct": int(match[2])}


def normalize_trace(text):
    """Parse the full state records printed by the pinned TLC 2.19."""
    header = "Error: The behavior up to this point is:\n"
    if header not in text:
        raise RuntimeError("TLC did not print a counterexample")
    trace_text = text.split(header, 1)[1]
    matches = list(re.finditer(r"(?m)^State (\d+): <([^\n]+)>\n", trace_text))
    if len(matches) < 2:
        raise RuntimeError("Counterexample has no transition")
    states, actions = [], []
    for i, match in enumerate(matches):
        if int(match.group(1)) != i + 1:
            raise RuntimeError("Unexpected TLC state numbering")
        end = matches[i + 1].start() if i + 1 < len(matches) else len(trace_text)
        body = trace_text[match.end():end]
        if not body.startswith("s = "):
            raise RuntimeError("Unexpected TLC state encoding")
        tokens = re.compile(r'\s*("(?:\\.|[^"\\])*"|-?\d+|'
                            r'[A-Za-z_][A-Za-z_0-9]*|\|->|<<|>>|:>|@@|[\[\]{}(),])')
        pos = 4

        def token():
            nonlocal pos
            found = tokens.match(body, pos)
            if not found:
                raise RuntimeError("Unexpected TLC value encoding")
            pos = found.end()
            return found.group(1)

        def peek():
            found = tokens.match(body, pos)
            if not found:
                raise RuntimeError("Unexpected end of TLC value")
            return found.group(1)

        def value():
            item = token()
            if item.startswith('"'):
                return json.loads(item)
            if item in ("TRUE", "FALSE"):
                return item == "TRUE"
            if re.fullmatch(r"-?\d+", item):
                return int(item)
            if item == "(":
                entries = []
                while True:
                    key = value()
                    if token() != ":>":
                        raise RuntimeError("Expected TLC function mapping")
                    entries.append([key, value()])
                    separator = token()
                    if separator == ")":
                        return entries
                    if separator != "@@":
                        raise RuntimeError("Expected TLC function separator")
            if item in ("{", "<<", "["):
                closing = {"{": "}", "<<": ">>", "[": "]"}[item]
                values = {} if item == "[" else []
                while peek() != closing:
                    if values:
                        if token() != ",":
                            raise RuntimeError("Expected comma in TLC value")
                    if item == "[":
                        key = token()
                        if not re.fullmatch(r"[A-Za-z_][A-Za-z_0-9]*", key) or key in values or token() != "|->":
                            raise RuntimeError("Unexpected TLC record field")
                        values[key] = value()
                    else:
                        values.append(value())
                token()
                return values
            raise RuntimeError("Unexpected TLC value encoding")

        state = value()
        if not isinstance(state, dict) or not isinstance(state.get("lastEvent"), str):
            raise RuntimeError("TLC state is missing lastEvent")
        remaining = body[pos:]
        if i + 1 < len(matches):
            if remaining.strip():
                raise RuntimeError("Unexpected text after TLC state")
        elif not re.match(r"\s*\d+ states generated, \d+ distinct states found", remaining):
            raise RuntimeError("Unexpected text after final TLC state")
        states.append({"index": i + 1, "s": state})
        actions.append(match.group(2))
    return {"states": states, "actions": actions}


def concretize(fault, invariant, destination, trace):
    """Preserve a trace beside a source seed; never claim a mutation is a bug."""
    seed = (ROOT / "fixtures" / "cross-repo.md").read_text()
    if fault == "agent-write":
        seed = seed.replace("contents: read", "contents: write", 1)
    if fault == "cleanup-fail-open":
        seed = seed.replace("    fetch-depth: 1", "    force-clean-git-credentials: true\n    fetch-depth: 1", 1)
    if MUTATION_EFFECTS.get(fault) == "pull-request":
        seed = seed.replace("create-issue:", "create-pull-request:", 1)
        seed = seed.replace("issue write", "pull-request write")
        seed = seed.replace("Request an issue", "Request a pull request")
        seed = seed.replace("create-issue safe output", "create-pull-request safe output")
    header = (
        f"\n<!-- Synthetic negative control: {fault}; invariant: {invariant}.\n"
        f"{DELTAS[fault]}\n"
        "This is NOT a confirmed product vulnerability. Except agent-write, the\n"
        "source seed needs the specified compiler/runtime mutation to realize\n"
        "the model trace. Do not dispatch it or use real secrets.\n"
        f"Trace states: {len(trace['states'])}; see trace.json and TLC.log. -->\n"
    )
    (destination / "source.md").write_text(seed + header)
    (destination / "counterexample.json").write_text(
        json.dumps(
            {
                "classification": "synthetic-negative-control",
                "fault": fault,
                "invariant": invariant,
                "implementation_delta": DELTAS[fault],
                "source": "source.md",
                "trace": "trace.json",
                "confirmed_product_bug": False,
            },
            indent=2,
        ) + "\n"
    )


def run_case(java, jar, results, name, fault="none", profile="sparse",
             invariant=None, witness=False, effect="issue", detection_policy="required",
             detection_enabled=True, checkout_mode="transient", artifact_mode="plain",
             model="CompiledWorkflow", outage_policy="ignore", otel_enabled=True):
    destination = results / name
    destination.mkdir()
    config = (ROOT / f"{model}.cfg").read_text()
    config = config.replace('Fault = "none"', f'Fault = "{fault}"')
    config = config.replace('Profile = "sparse"', f'Profile = "{profile}"')
    config = config.replace('Effect = "issue"', f'Effect = "{effect}"')
    config = config.replace('DetectionPolicy = "required"', f'DetectionPolicy = "{detection_policy}"')
    config = config.replace("DetectionEnabled = TRUE", f"DetectionEnabled = {'TRUE' if detection_enabled else 'FALSE'}")
    config = config.replace('CheckoutMode = "transient"', f'CheckoutMode = "{checkout_mode}"')
    config = config.replace('ArtifactMode = "plain"', f'ArtifactMode = "{artifact_mode}"')
    config = config.replace('OutagePolicy = "ignore"', f'OutagePolicy = "{outage_policy}"')
    config = config.replace("OTelEnabled = TRUE", f"OTelEnabled = {str(otel_enabled).upper()}")
    if witness:
        config += f"\nINVARIANT {invariant}\n"
    (destination / "model.cfg").write_text(config)
    (destination / f"{model}.tla").write_text(
        (ROOT / f"{model}.tla").read_text()
    )
    command = [
        java, "-XX:+UseParallelGC", "-Xmx1g", "-cp", str(jar), "tlc2.TLC",
        "-workers", "1", "-seed", "1", "-fp", "0",
        "-config", "model.cfg", "-metadir", "states",
    ]
    command += [f"{model}.tla"]
    (destination / "command.json").write_text(
        json.dumps({"cwd": str(destination), "argv": command}, indent=2) + "\n"
    )
    try:
        result = subprocess.run(
            command, cwd=destination, capture_output=True, text=True, timeout=120
        )
    except subprocess.TimeoutExpired as error:
        (destination / "TLC.log").write_text(
            (error.stdout or b"").decode() + (error.stderr or b"").decode()
        )
        raise RuntimeError(f"{name}: TLC exceeded 120 seconds") from error
    text = result.stdout + result.stderr
    (destination / "TLC.log").write_text(text)
    try:
        counts = check_result(result.returncode, text, invariant)
        if invariant:
            trace = normalize_trace(text)
            (destination / "trace.json").write_text(json.dumps(trace, indent=2) + "\n")
            (destination / "events.txt").write_text(
                "\n".join(state["s"]["lastEvent"] for state in trace["states"]) + "\n"
            )
            if fault != "none" and model == "CompiledWorkflow":
                concretize(fault, invariant, destination, trace)
            elif fault != "none":
                (destination / "counterexample.json").write_text(json.dumps(
                    {"classification": "synthetic-negative-control", "model": model,
                     "fault": fault, "invariant": invariant, "trace": "trace.json",
                     "confirmed_product_bug": False}, indent=2) + "\n")
    except (RuntimeError, ValueError, OSError) as error:
        raise RuntimeError(f"{name}: {error}; see {destination / 'TLC.log'}") from error
    print(f"{name}: expected result ({counts['distinct']} distinct states)", flush=True)
    report = {"case": name, "model": model, "fault": fault,
              "expected_violation": invariant,
              "model_sha256": hashlib.sha256((destination / f"{model}.tla").read_bytes()).hexdigest(),
              "config_sha256": hashlib.sha256(config.encode()).hexdigest(), **counts}
    if model == "CompiledWorkflow":
        report.update({"profile": profile, "effect": effect,
                       "detection_policy": detection_policy, "detection_enabled": detection_enabled,
                       "checkout_mode": checkout_mode, "artifact_mode": artifact_mode})
    elif model in {"ActivationAdmission", "AdmissionConclusion"}:
        report["outage_policy"] = outage_policy
        if model == "ActivationAdmission":
            report["otel_enabled"] = otel_enabled
    return report


def check_sources(compiler, results):
    seed_path = ROOT / "fixtures" / "cross-repo.md"
    seed = seed_path.read_text()
    compilations = []
    with tempfile.TemporaryDirectory(prefix=".check-cross-repo-", dir=ROOT) as temp_dir:
        compile_source = Path(temp_dir) / "cross-repo.md"
        compile_source.write_text(seed)
        mutation_source = Path(temp_dir) / "source.md"
        mutation_source.write_text((results / "agent-write" / "source.md").read_text())

        command = [str(compiler.resolve()), "compile", str(compile_source), str(mutation_source),
                   "--no-emit", "--approve", "--json", "--no-check-update"]
        try:
            result = subprocess.run(command, capture_output=True, text=True, timeout=120)
        except subprocess.TimeoutExpired as error:
            raise RuntimeError("Source compilation exceeded 120 seconds") from error
        (results / "source-compilation.log").write_text(result.stdout + result.stderr)
        compilations.append({"command": command, "returncode": result.returncode})
        try:
            reports = json.loads(result.stdout)
            if not isinstance(reports, list) or len(reports) != 2:
                raise RuntimeError("Expected two compiler reports")
            by_name = {report["workflow"]: report for report in reports}
            rejected = by_name["source.md"]
            messages = " ".join(error["message"] for error in rejected["errors"])
            if (result.returncode != 1 or not by_name["cross-repo.md"]["valid"]
                    or rejected["valid"]
                    or "strict mode: write permission 'contents: write' is not allowed" not in messages):
                raise RuntimeError("Source seed must compile; strict write-grant mutation must be rejected")
        except (ValueError, KeyError, TypeError) as error:
            raise RuntimeError("Malformed compiler JSON; see source-compilation.log") from error

        lock_command = [str(compiler.resolve()), "compile", str(compile_source),
                        "--action-mode", "dev", "--approve", "--no-check-update"]
        compile_result = subprocess.run(
            lock_command,
            capture_output=True, text=True, timeout=120
        )
        (results / "source-compilation-lock.log").write_text(
            compile_result.stdout + compile_result.stderr
        )
        compilations.append({"command": lock_command, "returncode": compile_result.returncode})
        version = subprocess.run([str(compiler.resolve()), "version"],
                                 capture_output=True, text=True, timeout=30, check=True)
        (results / "source-compilation.json").write_text(json.dumps(
            {"compilations": compilations, "compiler_version": version.stdout.strip(),
             "compiler_sha256": hashlib.sha256(compiler.read_bytes()).hexdigest(),
             "seed_sha256": hashlib.sha256(seed_path.read_bytes()).hexdigest(),
             "mutation_sha256": hashlib.sha256(
                 (results / "agent-write" / "source.md").read_bytes()
             ).hexdigest(),
             "reports": reports}, indent=2
        ) + "\n")
        lock_path = compile_source.with_suffix(".lock.yml")
        if compile_result.returncode != 0 or not lock_path.is_file():
            raise RuntimeError(
                "Cross-repo fixture did not emit a compile-only lock; "
                f"see compiler output: {compile_result.stdout}{compile_result.stderr}"
            )
        lock_contents = lock_path.read_text()
        expected_counts = re.search(
            r"<!-- Expected compile-only lock properties:\s*"
            r"checkout-token-count:\s*(\d+)\s*"
            r"github-app-safe-output-count:\s*(\d+)\s*-->",
            seed,
        )
        if not expected_counts:
            raise RuntimeError("Cross-repo fixture is missing its expected compile-only counts")
        expected_checkout_count = int(expected_counts.group(1))
        expected_app_safe_output_count = int(expected_counts.group(2))
        manifest_count = re.search(
            r'(?m)^[ \t]+GH_AW_CHECKOUT_MANIFEST_COUNT: "(\d+)"$', lock_contents
        )
        if not manifest_count or int(manifest_count.group(1)) != expected_checkout_count:
            actual_count = manifest_count.group(1) if manifest_count else "missing"
            raise RuntimeError(
                f"Cross-repo lock has {actual_count} checkout tokens; "
                f"fixture expects {expected_checkout_count}"
            )
        expected_lock_properties = [
            f'GH_AW_CHECKOUT_MANIFEST_COUNT: "{expected_checkout_count}"',
            'GH_AW_CHECKOUT_REPO_0: "github/gh-aw"',
            'GH_AW_CHECKOUT_REPO_1: "example/private-dependency"',
            "GH_AW_CHECKOUT_TOKEN_1: ${{ secrets.MODEL_DEPENDENCY_READ_TOKEN }}",
            "client-id: ${{ vars.MODEL_APP_ID }}",
            "private-key: ${{ secrets.MODEL_APP_PRIVATE_KEY }}",
            "repositories: gh-aw",
            "create_issue",
        ]
        if any(property_text not in lock_contents for property_text in expected_lock_properties):
            raise RuntimeError("Cross-repo lock does not match the expected checkout/app properties")
        app_token_count = len(re.findall(
            r"(?m)^[ \t]+uses: actions/create-github-app-token@", lock_contents
        ))
        expected_app_token_count = expected_app_safe_output_count * 2
        if app_token_count != expected_app_token_count:
            raise RuntimeError(
                f"Cross-repo lock has {app_token_count} GitHub App token steps; "
                f"expected {expected_app_token_count} for "
                f"{expected_app_safe_output_count} GitHub App safe-output binding(s)"
            )
        for property_text in [
            "client-id: ${{ vars.MODEL_APP_ID }}",
            "private-key: ${{ secrets.MODEL_APP_PRIVATE_KEY }}",
        ]:
            if lock_contents.count(property_text) != app_token_count:
                raise RuntimeError(
                    f"Cross-repo lock does not wire {property_text} to every App token step"
                )

    print("Source seed compiled; emitted lock has two checkouts and two GitHub App token steps; "
          "strict agent-write mutation rejected.")


def check_mcp_compile(java, jar, results):
    cases = [run_case(java, jar, results, "secure-mcp-compile", model="MCPCompile")]
    for fault, invariant in MCP_COMPILE_MUTATIONS.items():
        cases.append(run_case(java, jar, results, f"mcp-compile-{fault}", fault,
                              invariant=invariant, model="MCPCompile"))
    for name, invariant in MCP_COMPILE_WITNESSES.items():
        cases.append(run_case(java, jar, results, f"mcp-compile-{name}",
                              invariant=invariant, witness=True, model="MCPCompile"))
    return cases


def check_host_artifact_copy(java, jar, results):
    model = "HostArtifactCopy"
    cases = [run_case(java, jar, results, "secure-host-artifact-copy", model=model)]
    for fault, invariant in HOST_COPY_MUTATIONS.items():
        cases.append(run_case(java, jar, results, f"host-copy-{fault}", fault,
                              invariant=invariant, model=model))
    for name, invariant in HOST_COPY_WITNESSES.items():
        cases.append(run_case(java, jar, results, f"host-copy-{name}",
                              invariant=invariant, witness=True, model=model))
    return cases


def check_issue_relationships(java, jar, results):
    model = "IssueRelationshipAuthorization"
    cases = [run_case(java, jar, results, "secure-issue-relationships", model=model)]
    for fault, invariant in {
        "resolved-policy-bypass": "RepositoryContainment",
        "early-mentions": "PreflightBeforeCalls",
        "parent-override": "TrustedParent",
        "staged-write": "StagedNoWrites",
    }.items():
        cases.append(run_case(java, jar, results, f"issue-relationships-{fault}",
                              fault, invariant=invariant, model=model))
    for name, invariant in {
        "allowed-write": "NoSuccessfulWrite",
        "denied-reference": "NoRejectedReference",
        "deferred-retry": "NoDeferredRetry",
    }.items():
        cases.append(run_case(java, jar, results, f"issue-relationships-{name}",
                              invariant=invariant, witness=True, model=model))
    return cases


def check_safe_output_targets(java, jar, results):
    model = "SafeOutputTargetAuthorization"
    cases = [run_case(java, jar, results, "secure-safe-output-targets", model=model)]
    for fault, invariant in {
        "message-override": "TrustedDiscussion",
        "ignored-temp-deferral": "EffectiveDeferralOnly",
        "egress-context-bypass": "EgressContextRequired",
        "wildcard-number-omitted": "WildcardNumberRequired",
        "raw-context": "RoutedContextAvailable",
        "live-context": "BoundEffect",
        "live-temporary": "BoundEffect",
        "empty-allowlist": "DispatchContainment",
        "wildcard-default": "DispatchContainment",
        "context-default": "DispatchContainment",
        "case-sensitive": "DispatchAvailability",
        "lowercase-effect": "BoundEffect",
        "staged-write": "StagedNoEffect",
        "artifact-warn-write": "ArtifactCleanDetection",
        "artifact-unreadable-scan": "ArtifactCleanDetection",
        "artifact-path-handoff": "ArtifactBodyOnly",
        "artifact-ignore-limit": "ArtifactGuardrails",
    }.items():
        cases.append(run_case(java, jar, results, f"safe-output-targets-{fault}",
                              fault, invariant=invariant, model=model))
    for name, invariant in {
        "update": "NoUpdate",
        "close": "NoClose",
        "routed-update": "NoRoutedUpdate",
        "deferred-retry": "NoDeferredRetry",
        "ignored-temporary": "NoIgnoredTemporary",
        "frozen-context": "NoFrozenContext",
        "dispatch": "NoDispatch",
        "wildcard-dispatch": "NoWildcardDispatch",
        "rejected-dispatch": "NoRejectedDispatch",
        "file-artifact": "NoFileArtifact",
    }.items():
        cases.append(run_case(java, jar, results, f"safe-output-targets-{name}",
                              invariant=invariant, witness=True, model=model))
    return cases


def check_activation_admission(java, jar, results):
    cases = []
    for policy in ["ignore", "block"]:
        for otel in [True, False]:
            name = f"admission-secure-{policy}-{'otel' if otel else 'unexported'}"
            cases.append(run_case(java, jar, results, name, model="ActivationAdmission",
                                  outage_policy=policy, otel_enabled=otel))
    for fault, invariant in ADMISSION_MUTATIONS.items():
        cases.append(run_case(java, jar, results, f"admission-{fault}", fault,
                              invariant=invariant, model="ActivationAdmission",
                              **ADMISSION_MUTATION_SETTINGS.get(fault, {})))
    for name, invariant in ADMISSION_WITNESSES.items():
        cases.append(run_case(java, jar, results, f"admission-{name}",
                              invariant=invariant, witness=True, model="ActivationAdmission",
                              otel_enabled=name != "unexported-admission"))
    return cases


def check_admission_conclusion(java, jar, results):
    cases = [run_case(java, jar, results, f"conclusion-secure-{policy}",
                      model="AdmissionConclusion", outage_policy=policy)
             for policy in ["ignore", "block"]]
    for fault, invariant in CONCLUSION_MUTATIONS.items():
        cases.append(run_case(java, jar, results, f"conclusion-{fault}", fault,
                              invariant=invariant, model="AdmissionConclusion",
                              outage_policy="block" if fault == "delivery-fails-workflow" else "ignore"))
    for name, invariant in CONCLUSION_WITNESSES.items():
        cases.append(run_case(java, jar, results, f"conclusion-{name}",
                              invariant=invariant, witness=True, model="AdmissionConclusion"))
    return cases


def write_examples(results, cases):
    selected = list(WITNESSES) + [
        "persist-credentials", "skip-detection", "cross-repo-token", "private-sink",
        "failure-token-retention",
    ]
    examples = []
    for name in selected:
        trace = json.loads((results / name / "trace.json").read_text())
        case = next(case for case in cases if case["case"] == name)
        examples.append({
            "case": name,
            "classification": "reachability-witness" if name in WITNESSES else "synthetic-negative-control",
            "expected_violation": case["expected_violation"],
            "events": [state["s"]["lastEvent"] for state in trace["states"]],
            "final_state": trace["states"][-1]["s"],
        })
    (ROOT / "examples.json").write_text(json.dumps(
        {"model_sha256": cases[0]["model_sha256"], "jar_sha256": JAR_SHA256,
         "confirmed_product_bug": False, "examples": examples}, indent=2
    ) + "\n")


def check_compiled_workflows(verifier, directory, results):
    locks = sorted(directory.glob("*.lock.yml"))
    if not locks:
        raise RuntimeError(f"No compiled workflows found in {directory}")
    reports = []
    for lock in locks:
        command = [str(verifier.resolve()), "--profile", "compiled", str(lock.resolve())]
        result = None
        try:
            result = subprocess.run(command, capture_output=True, text=True, timeout=30)
            report = json.loads(result.stdout)
            conforms = report["conforms"]
            if report["detection_policy"]["mode"] not in {"enabled", "disabled", "conditional"}:
                raise RuntimeError("Verifier reported an unsupported detector policy")
            if not isinstance(conforms, bool) or result.returncode != (0 if conforms else 1):
                raise RuntimeError("Verifier status does not match its report")
            reports.append({"lock": str(lock), "sha256": hashlib.sha256(lock.read_bytes()).hexdigest(),
                            "command": command, "exit_code": result.returncode, "report": report})
        except (ValueError, KeyError, TypeError, subprocess.TimeoutExpired, RuntimeError) as error:
            reports.append({"lock": str(lock), "tool_error": str(error),
                            "stdout": result.stdout if result is not None else "",
                            "stderr": result.stderr if result is not None else ""})
    failed = [report for report in reports if "tool_error" in report or not report["report"]["conforms"]]
    policy_counts = Counter(report["report"]["detection_policy"]["mode"]
                            for report in reports if "tool_error" not in report)
    payload = {"total": len(reports), "passed": len(reports) - len(failed),
               "failed": len(failed), "policy_counts": dict(policy_counts), "workflows": reports}
    (results / "compiled-workflows.json").write_text(json.dumps(payload, indent=2) + "\n")
    if failed:
        raise RuntimeError(f"{len(failed)} compiled workflow(s) failed; see {results / 'compiled-workflows.json'}")
    print(f"Compiled workflow conformance: {len(reports)}/{len(reports)} pass; policies {dict(policy_counts)}.")


def check_workflow_models(java, jar, results):
    cases = [
        run_case(java, jar, results, "secure-sparse"),
        run_case(java, jar, results, "secure-full", profile="full"),
        run_case(java, jar, results, "secure-pr-sparse", effect="pull-request"),
        run_case(java, jar, results, "secure-pr-full", profile="full", effect="pull-request"),
        run_case(java, jar, results, "secure-force-clean", checkout_mode="force-clean"),
        run_case(java, jar, results, "secure-force-clean-pr", checkout_mode="force-clean", effect="pull-request"),
        run_case(java, jar, results, "secure-reusable", artifact_mode="reusable"),
        run_case(java, jar, results, "secure-detection-disabled", detection_policy="disabled"),
        run_case(java, jar, results, "secure-conditional-enabled", detection_policy="conditional"),
        run_case(java, jar, results, "secure-conditional-disabled", detection_policy="conditional", detection_enabled=False),
    ]
    for fault, invariant in MUTATIONS.items():
        cases.append(run_case(java, jar, results, fault, fault, invariant=invariant,
                              effect=MUTATION_EFFECTS.get(fault, "issue"),
                              **MUTATION_SETTINGS.get(fault, {})))
    for name, invariant in WITNESSES.items():
        cases.append(run_case(java, jar, results, name, invariant=invariant, witness=True,
                              effect=WITNESS_EFFECTS.get(name, "issue"),
                              **WITNESS_SETTINGS.get(name, {})))
    cases.append(run_case(java, jar, results, "secure-runtime-checkout",
                          model="RuntimeRepositoryCheckout"))
    cases.append(run_case(java, jar, results, "secure-status-only-job",
                          model="StatusOnlyJob"))
    for fault, invariant in RUNTIME_CHECKOUT_MUTATIONS.items():
        cases.append(run_case(java, jar, results, f"runtime-checkout-{fault}", fault,
                              invariant=invariant, model="RuntimeRepositoryCheckout"))
    for name, invariant in RUNTIME_CHECKOUT_WITNESSES.items():
        cases.append(run_case(java, jar, results, f"runtime-checkout-{name}",
                              invariant=invariant, witness=True,
                              model="RuntimeRepositoryCheckout"))
    cases.extend(check_mcp_compile(java, jar, results))
    cases.extend(check_host_artifact_copy(java, jar, results))
    return cases


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--model", choices=["all", "admission", "conclusion", "issue-relationships", "safe-output-targets"], default="all",
                        help="Check all models or a selected boundary (admission includes conclusion)")
    parser.add_argument("--results", type=Path, help="New directory for all reports and traces")
    parser.add_argument("--compiler", type=Path, help="Local gh-aw binary for source acceptance/rejection checks")
    parser.add_argument("--write-examples", action="store_true", help="Regenerate checked-in representative traces")
    parser.add_argument("--verifier", type=Path, help="Built gh-aw-security-model binary")
    parser.add_argument("--compiled-workflows", type=Path, help="Directory of existing lock files to verify")
    args = parser.parse_args()
    check_p1_backlog_modules()
    if bool(args.verifier) != bool(args.compiled_workflows):
        parser.error("--verifier and --compiled-workflows must be supplied together")
    if args.model != "all" and (args.compiler or args.verifier or args.write_examples):
        parser.error("--compiler, --verifier, and --write-examples require --model all")
    jar_env = os.environ.get("TLA2TOOLS_JAR")
    if not jar_env:
        parser.error("Set TLA2TOOLS_JAR to the official v1.7.4 tla2tools.jar")
    jar = Path(jar_env).resolve()
    if not jar.is_file() or hashlib.sha256(jar.read_bytes()).hexdigest() != JAR_SHA256:
        parser.error("TLA2TOOLS_JAR is missing or does not match the pinned SHA-256")
    results = args.results.resolve() if args.results else Path(
        tempfile.mkdtemp(prefix="workflow-security-tlc-")
    )
    if args.results:
        results.mkdir(parents=True, exist_ok=False)
    java = os.environ.get("JAVA_BIN", "java")
    print(f"Reports: {results}", flush=True)
    cases = check_workflow_models(java, jar, results) if args.model == "all" else []
    if args.model in {"all", "admission"}:
        cases.extend(check_activation_admission(java, jar, results))
    if args.model in {"all", "admission", "conclusion"}:
        cases.extend(check_admission_conclusion(java, jar, results))
    if args.model in {"all", "issue-relationships"}:
        cases.extend(check_issue_relationships(java, jar, results))
    if args.model in {"all", "safe-output-targets"}:
        cases.extend(check_safe_output_targets(java, jar, results))
    current_hashes = {model: hashlib.sha256((ROOT / f"{model}.tla").read_bytes()).hexdigest()
                      for model in {case["model"] for case in cases}}
    if any(case["model_sha256"] != current_hashes[case["model"]] for case in cases):
        raise RuntimeError("Model changed during checking; reports do not describe one snapshot")
    if args.compiler:
        check_sources(args.compiler, results)
    if args.verifier:
        check_compiled_workflows(args.verifier, args.compiled_workflows, results)
    models = list(dict.fromkeys(case["model"] for case in cases))
    (results / "results.json").write_text(
        json.dumps({"model": models[0], "additional_models": models[1:], "bounded": True,
                    "jar_sha256": JAR_SHA256, "cases": cases}, indent=2) + "\n"
    )
    if args.write_examples:
        write_examples(results, cases)
    print("All secure configurations exhausted; all negative controls and witnesses verified.")


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.SubprocessError) as error:
        print(error, file=sys.stderr)
        sys.exit(1)
