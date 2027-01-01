#!/bin/bash
set +o histexpand

# Safe Outputs Specification Conformance Checker
# This script implements automated checks for the Safe Outputs specification
# Specification: docs/src/content/docs/specs/safe-outputs-specification.md
# Spec Version: 1.46.1 (2026-12-23)
# Script Version: 1.46.1 (2026-12-28)

set -euo pipefail

# Color codes for output
RED='\033[0;31m'
YELLOW='\033[1;33m'
GREEN='\033[0;32m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Counters
CRITICAL_FAILURES=0
HIGH_FAILURES=0
MEDIUM_FAILURES=0
LOW_FAILURES=0

# Logging functions
log_critical() {
    echo -e "${RED}[CRITICAL]${NC} $1"
    ((CRITICAL_FAILURES += 1))
}

log_high() {
    echo -e "${RED}[HIGH]${NC} $1"
    ((HIGH_FAILURES += 1))
}

log_medium() {
    echo -e "${YELLOW}[MEDIUM]${NC} $1"
    ((MEDIUM_FAILURES += 1))
}

log_low() {
    echo -e "${BLUE}[LOW]${NC} $1"
    ((LOW_FAILURES += 1))
}

log_pass() {
    echo -e "${GREEN}[PASS]${NC} $1"
}

log_info() {
    echo -e "${BLUE}[INFO]${NC} $1"
}

# Change to repo root
cd "$(dirname "$0")/.."

echo "=================================================="
echo "Safe Outputs Specification Conformance Checker"
echo "=================================================="
echo ""

# SEC-001: Privilege Separation Enforcement
echo "Running SEC-001: Privilege Separation Enforcement..."
check_privilege_separation() {
    local failed=0
    
    # Find all compiled workflow files
    find .github/workflows -name "*.lock.yml" | while read -r workflow; do
        # Check if agent job has write permissions
        jobs_section=$(grep -A 50 "^jobs:" "$workflow" 2>/dev/null || true)
        agent_section=$(grep -A 20 "^\s*agent:" <<< "$jobs_section" 2>/dev/null || true)
        if grep -qE "issues:\s*write|pull-requests:\s*write|contents:\s*write" <<< "$agent_section"; then
            log_critical "SEC-001: Agent job in $workflow has write permissions"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "SEC-001: All agent jobs properly lack write permissions"
    fi
}
check_privilege_separation

# SEC-002: Validation Before API Calls
echo "Running SEC-002: Validation Before API Calls..."
check_validation_ordering() {
    local failed=0
    
    for handler in actions/setup/js/*.cjs; do
        # Skip test files
        [[ "$handler" =~ test|_checks\.cjs$ ]] && continue
        [[ "$handler" =~ parse ]] && continue
        [[ "$handler" =~ buffer ]] && continue
        
        # Check if handler has API calls
        if grep -q "octokit\." "$handler"; then
            # Check if validation appears before API calls
            if ! awk '/octokit\./{api_line=NR} /validate|sanitize|enforceLimit/{if(NR<api_line || api_line==0) valid=1} END{exit !valid}' "$handler" 2>/dev/null; then
                log_critical "SEC-002: $handler may have API calls before validation"
                failed=1
            fi
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "SEC-002: All handlers validate before API calls"
    fi
}
check_validation_ordering

# SEC-003: Max Limit Enforcement
echo "Running SEC-003: Max Limit Enforcement..."
check_max_limits() {
    local failed=0
    
    for handler in actions/setup/js/*.cjs; do
        # Skip test and utility files
        [[ "$handler" =~ (test|parse|buffer|factory)|_checks\.cjs$ ]] && continue
        
        # Only check files that perform GitHub API operations
        if ! grep -q "octokit\." "$handler"; then
            continue
        fi
        
        # Check if handler enforces max limits using any recognized pattern
        if ! grep -qE "\.length.*>.*\.max|enforceMaxLimit|checkLimit|max.*exceeded|enforceArrayLimit|tryEnforceArrayLimit|limit_enforcement_helpers" "$handler"; then
            log_medium "SEC-003: $handler may not enforce max limits"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "SEC-003: All handlers enforce max limits"
    fi
}
check_max_limits

# SEC-004: Content Sanitization Required
echo "Running SEC-004: Content Sanitization Required..."
check_sanitization() {
    local failed=0

    for handler in actions/setup/js/{add_comment,create_issue,create_discussion,create_pull_request,update_issue,close_issue,close_discussion,close_pull_request,add_labels,remove_labels,create_check_run,approve_workflow_run,create_pr_review_comment,comment_memory,create_agent_session,assign_milestone,create_project,create_forecast_issue}.cjs; do
        # Skip test and utility files
        [[ "$handler" =~ (test|parse|buffer)|_checks\.cjs$ ]] && continue
        [ ! -f "$handler" ] && continue

        # Skip files with a documented SEC-004 exemption annotation
        if grep -q "@safe-outputs-exempt[[:space:]]\\+SEC-004" "$handler"; then
            continue
        fi
        
        # Only inspect handlers that process body/title/content fields for safe-output operations.
        # Files with other operational roles (for example completion helpers) are exempt unless
        # they explicitly process safe-output content.
        if grep -qE '"body"|body:|"title"|title:|"content"|content:' "$handler"; then
            # Check for sanitization
            if ! grep -q "sanitize\|stripHTML\|escapeMarkdown\|cleanContent" "$handler"; then
                log_medium "SEC-004: $handler has body field but no sanitization"
                failed=1
            fi
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "SEC-004: All handlers properly sanitize content"
    fi
}
check_sanitization

# SEC-005: Cross-Repository Validation
echo "Running SEC-005: Cross-Repository Validation..."
check_cross_repo() {
    local failed=0
    
    for handler in actions/setup/js/*.cjs; do
        # Skip test files
        [[ "$handler" =~ test|_checks\.cjs$ ]] && continue
        
        # Skip files with a documented SEC-005 exemption annotation
        if grep -q "@safe-outputs-exempt.*SEC-005" "$handler"; then
            continue
        fi
        
        # Check if handler supports target-repo (match explicit config-surface identifiers only)
        if grep -qE "\btarget-repo\b|\btargetRepo\b|\btarget_repo\b" "$handler"; then
            # Check for allowlist validation
            if ! grep -q "allowed.*[Rr]epos\|validateTargetRepo\|checkAllowedRepo" "$handler"; then
                log_high "SEC-005: $handler supports target-repo but lacks allowlist check"
                failed=1
            fi
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "SEC-005: All cross-repo handlers validate allowlists"
    fi
}
check_cross_repo

# USE-001: Error Code Standardization
echo "Running USE-001: Error Code Standardization..."
check_error_codes() {
    local failed=0
    
    for handler in actions/setup/js/*.cjs; do
        # Skip test files and non-safe-output modules
        [[ "$handler" =~ test|_checks\.cjs$ ]] && continue
        [[ "$handler" =~ (apm_unpack|run_apm_unpack|observability|generate_observability) ]] && continue

        # Skip files with a documented USE-001 exemption annotation
        if grep -q "@safe-outputs-exempt[[:space:]]\\+USE-001" "$handler"; then
            continue
        fi
        
        # Only check handlers that interact with GitHub via octokit or record safe output operations
        if ! grep -qE "octokit\.|safe_output|safeOutput|NDJSON" "$handler"; then
            continue
        fi
        
        # Check if handler throws errors
        if grep -q "throw.*Error\|core\.setFailed" "$handler"; then
            # Check for standardized error codes
            if ! grep -qE "E[0-9]{3}|ERROR_|ERR_" "$handler"; then
                log_low "USE-001: $handler may not use standardized error codes"
                failed=1
            fi
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "USE-001: All handlers use standardized error codes"
    fi
}
check_error_codes

# USE-002: Footer Attribution Required
echo "Running USE-002: Footer Attribution Required..."
check_footers() {
    local failed=0
    
    # Check handlers that create issues/PRs/discussions
    for handler in actions/setup/js/{create_issue,create_pull_request,create_discussion,add_comment}.cjs; do
        [ ! -f "$handler" ] && continue
        
        # Check if handler adds footers
        if ! grep -q "footer\|addFooter\|attribution\|AI generated" "$handler"; then
            log_low "USE-002: $handler may not add footer attribution"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "USE-002: All handlers add footer attribution when configured"
    fi
}
check_footers

# USE-003: Staged Mode Preview Format
echo "Running USE-003: Staged Mode Preview Format..."
check_staged_mode() {
    local failed=0
    
    for handler in actions/setup/js/*.cjs; do
        # Skip test files and non-safe-output modules
        [[ "$handler" =~ test|_checks\.cjs$ ]] && continue
        [[ "$handler" =~ (apm_unpack|run_apm_unpack|observability|generate_observability) ]] && continue

        # Skip files with a documented USE-003 exemption annotation
        if grep -q "@safe-outputs-exempt[[:space:]]\\+USE-003" "$handler"; then
            continue
        fi

        # Only check handlers that explicitly reference the safe outputs staged mode env var
        if grep -q "GH_AW_SAFE_OUTPUTS_STAGED\|logStagedPreviewInfo\|generateStagedPreview" "$handler"; then
            # Check for emoji in preview
            if ! grep -q "🎭\|Staged Mode.*Preview\|logStagedPreviewInfo\|generateStagedPreview" "$handler"; then
                log_low "USE-003: $handler has staged mode but missing 🎭 emoji"
                failed=1
            fi
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "USE-003: All handlers use correct staged mode format"
    fi
}
check_staged_mode

# REQ-001: RFC 2119 Keyword Usage
echo "Running REQ-001: RFC 2119 Keyword Usage..."
check_rfc2119() {
    local spec_file="docs/src/content/docs/specs/safe-outputs-specification.md"
    local failed=0
    
    # Check key sections have RFC 2119 keywords
    for section in "Security Architecture" "Configuration Semantics" "Execution Guarantees"; do
        section_text=$(grep -A 200 "## .*$section" "$spec_file" 2>/dev/null || true)
        if ! grep -q "MUST\|SHALL\|SHOULD\|MAY" <<< "$section_text"; then
            log_medium "REQ-001: Section '$section' may lack RFC 2119 keywords"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "REQ-001: Normative sections use RFC 2119 keywords"
    fi
}
check_rfc2119

# REQ-002: Safe Output Type Completeness
echo "Running REQ-002: Safe Output Type Completeness..."
check_type_completeness() {
    local spec_file="docs/src/content/docs/specs/safe-outputs-specification.md"
    local failed=0
    
    # Extract type names. Process substitution keeps the loop in this shell so its failures reach the summary.
    while read -r type_name; do
        sections_found=0

        # Bound each type at the next heading. A fixed line window truncates long types and also matches
        # sibling types that share the name prefix, such as create_pull_request_review_comment.
        type_section=$(awk -v name="$type_name" '$0 == "#### Type: " name {found=1; next} found && (/^###? / || /^#### Type: /) {exit} found' "$spec_file")

        # Check for required sections
        for section in "MCP Tool Schema" "Operational Semantics" "Configuration Parameters" "Security Requirements" "Required Permissions"; do
            if grep -q "**$section**" <<< "$type_section"; then
                ((sections_found += 1))
            fi
        done
        
        if [ $sections_found -lt 5 ]; then
            log_medium "REQ-002: Type '$type_name' has only $sections_found/5 required sections"
            failed=1
        fi
    done < <(grep "^#### Type:" "$spec_file" 2>/dev/null | sed 's/^#### Type: //')

    if [ $failed -eq 0 ]; then
        log_pass "REQ-002: All safe output types have complete documentation"
    fi
}
check_type_completeness

# REQ-003: Verification Method Specification
echo "Running REQ-003: Verification Method Specification..."
check_verification_methods() {
    local spec_file="docs/src/content/docs/specs/safe-outputs-specification.md"
    local failed=0
    
    # Check key requirements have verification methods
    # Accept both bold (**Verification:**) and italic (*Verification*:) formats
    for req in "AR1" "AR2" "AR3" "SP1" "SP2" "SP3"; do
        req_section=$(grep -A 30 "\*\*Requirement $req:\|\*\*Property $req:" "$spec_file" 2>/dev/null || true)
        if ! grep -qE "\*\*Verification\*\*:|\*Verification\*:|\*\*Formal Definition\*\*:|\*Formal Definition\*:" <<< "$req_section"; then
            log_low "REQ-003: Requirement $req may lack verification method"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "REQ-003: All requirements have verification methods"
    fi
}
check_verification_methods

# IMP-001: Handler Registration Completeness
echo "Running IMP-001: Handler Registration Completeness..."
check_handler_registration() {
    local failed=0
    
    # Check if standard handlers exist
    for type in create_issue add_comment close_issue update_issue add_labels remove_labels; do
        handler_file="actions/setup/js/${type}.cjs"
        if [ ! -f "$handler_file" ]; then
            log_high "IMP-001: Missing handler file $handler_file"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "IMP-001: All standard handlers are registered"
    fi
}
check_handler_registration

# IMP-002: Permission Computation Accuracy
echo "Running IMP-002: Permission Computation Accuracy..."
check_permission_computation() {
    # Check if permission computation file exists and is well-formed
    if [ -f "pkg/workflow/safeoutputs/safe_outputs_permissions.go" ]; then
        # Basic check that it defines ComputePermissionsForSafeOutputs
        if grep -q "ComputePermissionsForSafeOutputs" "pkg/workflow/safeoutputs/safe_outputs_permissions.go"; then
            log_pass "IMP-002: Permission computation function exists"
        else
            log_high "IMP-002: Permission computation function not found"
        fi
    else
        log_high "IMP-002: Permission computation file missing"
    fi
}
check_permission_computation

# IMP-003: Schema Validation Consistency
echo "Running IMP-003: Schema Validation Consistency..."
check_schema_consistency() {
    local failed=0
    
    # Check if safe outputs config generation file exists with schema functions
    if [ -f "pkg/workflow/safe_outputs_config_generation.go" ]; then
        # Check for schema generation functions (custom job tool definition generation)
        if ! grep -q "generateCustomJobToolDefinition" "pkg/workflow/safe_outputs_config_generation.go"; then
            log_medium "IMP-003: Dynamic schema generation function missing"
            failed=1
        fi
    else
        log_medium "IMP-003: Safe outputs config generation file missing"
        failed=1
    fi
    
    # Check if static schemas file exists (embedded JSON)
    if [ -f "actions/setup/js/safe_outputs_tools.json" ]; then
        # Verify it contains MCP tool definitions with inputSchema
        if ! grep -q '"inputSchema"' "actions/setup/js/safe_outputs_tools.json"; then
            log_medium "IMP-003: Static schema definitions missing inputSchema"
            failed=1
        fi
    else
        log_medium "IMP-003: Static safe outputs tools schema missing"
        failed=1
    fi
    
    # Check if safe_outputs_config.go has documentation about schema architecture
    if [ -f "pkg/workflow/safe_outputs_config.go" ]; then
        if ! grep -q "Schema Generation Architecture" "pkg/workflow/safe_outputs_config.go"; then
            log_medium "IMP-003: Schema architecture documentation missing"
            failed=1
        fi
    fi
    
    if [ $failed -eq 0 ]; then
        log_pass "IMP-003: Schema generation is implemented"
    fi
}
check_schema_consistency

# IMP-004: Safe Output Config Schema Coverage
check_safe_output_config_schema_coverage() {
    local missing_properties

    echo "Running IMP-004: Safe Output Config Schema Coverage..."

    missing_properties=$(python3 - <<'PY'
import json
import re
from pathlib import Path

schema = json.loads(Path("pkg/parser/schemas/main_workflow_schema.json").read_text())
structs = {}
# Threat detection is a policy config, not a row in the built-in handler table.
handler_fields = {"ThreatDetection"}

for path in Path("pkg/workflow").rglob("*.go"):
    if path.name.endswith("_test.go"):
        continue
    content = path.read_text()
    if "staticSafeOutput[" in content:
        handler_fields.update(re.findall(r'\bfieldName:\s*"(\w+)"', content))
    for match in re.finditer(r"(?ms)^type\s+(\w+)\s+struct\s*\{(.*?)^\}", content):
        structs[match.group(1)] = match.group(2)

compiler_populated_fields = {
    "safe-outputs.call-workflow.workflow_files",
    "safe-outputs.dispatch-workflow.workflow_files",
    "safe-outputs.dispatch-workflow.aw_context_workflows",
    "safe-outputs.dispatch-workflow.work_queue_workflows",
}

tool_configured_outputs = {"comment-memory"}


def yaml_fields(struct_name):
    for line in structs.get(struct_name, "").splitlines():
        match = re.match(r'\s*(.*?)\s+`yaml:"([^"]+)"', line)
        if not match:
            continue
        tag = match.group(2).split(",", 1)[0]
        if tag == "-":
            continue
        yield tag, ",inline" in match.group(2)


def properties(node):
    result = {}
    ref = node.get("$ref", "")
    defs_prefix = "#/$defs/"
    if ref.startswith(defs_prefix):
        result.update(properties(schema["$defs"][ref[len(defs_prefix):]]))
    for name, definition in node.get("properties", {}).items():
        if name in result and result[name] != definition:
            raise ValueError(f"conflicting schema definitions for property: {name}")
        result[name] = definition
    for alternative in ("allOf", "anyOf", "oneOf"):
        for child in node.get(alternative, []):
            for name, definition in properties(child).items():
                if name in result and result[name] != definition:
                    raise ValueError(f"conflicting schema definitions for property: {name}")
                result[name] = definition
    return result


missing = []


safe_outputs = properties(schema["properties"]["safe-outputs"])
for line in structs["SafeOutputsConfig"].splitlines():
    match = re.match(r'\s*(\w+)\s+\*?(\w+)\s+`yaml:"([^"]+)"', line)
    if not match:
        continue
    struct_field, config_type, output_name = match.groups()
    if struct_field not in handler_fields:
        continue
    output_name = output_name.split(",", 1)[0]
    if output_name in tool_configured_outputs:
        continue
    output_schema = safe_outputs.get(output_name)
    if output_schema is None:
        missing.append(f"safe-outputs.{output_name}")
        continue

    output_properties = properties(output_schema)
    for tag, inline in yaml_fields(config_type):
        property_path = f"safe-outputs.{output_name}.{tag}"
        if not inline and property_path not in compiler_populated_fields and tag not in output_properties:
            missing.append(property_path)

print("\n".join(sorted(set(missing))))
PY
)

    if [ -n "$missing_properties" ]; then
        while IFS= read -r property; do
            log_high "IMP-004: Safe output config property is missing from schema: $property"
        done <<< "$missing_properties"
    else
        log_pass "IMP-004: All safe output config properties are declared in the schema"
    fi
}
check_safe_output_config_schema_coverage

# IMP-005: Safe Output Target Authorization Coverage
check_safe_output_target_authorization_coverage() {
    local findings

    echo "Running IMP-005: Safe Output Target Authorization Coverage..."

    findings=$(python3 - <<'PY'
import re
from pathlib import Path

spec_path = Path("docs/src/content/docs/specs/safe-outputs-specification.md")
spec = spec_path.read_text()

target_authorized_types = {
    "add_comment": ("actions/setup/js/add_comment.cjs", "resolveTarget"),
    "update_issue": ("actions/setup/js/update_issue.cjs", "resolveTarget"),
    "close_issue": ("actions/setup/js/close_issue.cjs", "resolveTarget"),
    "add_labels": ("actions/setup/js/add_labels.cjs", "resolveLabelTarget"),
    "remove_labels": ("actions/setup/js/remove_labels.cjs", "resolveLabelTarget"),
    "link_sub_issue": ("actions/setup/js/link_sub_issue.cjs", "resolveTarget"),
    "close_pull_request": ("actions/setup/js/close_pull_request.cjs", "resolveTarget"),
    "merge_pull_request": ("actions/setup/js/merge_pull_request.cjs", "resolveTarget"),
    "mark_pull_request_as_ready_for_review": ("actions/setup/js/mark_pull_request_as_ready_for_review.cjs", "resolveTarget"),
    "resolve_pull_request_review_thread": ("actions/setup/js/resolve_pr_review_thread.cjs", "reviewThreadTargetChecks"),
    "add_reviewer": ("actions/setup/js/add_reviewer.cjs", "resolveTarget"),
    "assign_milestone": ("actions/setup/js/assign_milestone.cjs", "resolveTarget"),
    "assign_to_agent": ("actions/setup/js/assign_to_agent.cjs", "resolveTarget"),
    "assign_to_user": ("actions/setup/js/assign_to_user.cjs", "resolveTarget"),
    "unassign_from_user": ("actions/setup/js/unassign_from_user.cjs", "resolveTarget"),
    "set_issue_type": ("actions/setup/js/set_issue_type.cjs", "resolveTarget"),
    "set_issue_field": ("actions/setup/js/set_issue_field.cjs", "resolveTarget"),
    "hide_comment": ("actions/setup/js/hide_comment.cjs", "commentParentTargetChecks"),
}


def type_section(type_name):
    header = f"#### Type: {type_name}"
    start = spec.find(header)
    if start == -1:
        return ""
    rest = spec[start + len(header):]
    next_section = rest.find("\n#### Type: ")
    if next_section == -1:
        return spec[start:]
    return spec[start:start + len(header) + next_section]


messages = []
for type_name, (handler_path, enforcement_mode) in target_authorized_types.items():
    section = type_section(type_name)
    if not section:
        messages.append(f"missing specification section for {type_name}")
        continue
    if "**Target Authorization**" not in section:
        messages.append(f"missing Target Authorization section for {type_name}")
        continue

    prefix_match = re.search(r"\*\*([A-Z]+)-001\*\*", section)
    if not prefix_match:
        messages.append(f"missing numbered target authorization requirements for {type_name}")
    else:
        prefix = prefix_match.group(1)
        for suffix in ("001", "002", "003", "004", "005"):
            if f"**{prefix}-{suffix}**" not in section:
                messages.append(f"missing {prefix}-{suffix} in {type_name} target authorization requirements")

    for needle in ('target: "triggering"', 'target: "*"'):
        if needle not in section:
            messages.append(f"missing {needle} semantics in {type_name} target authorization requirements")

    test_path = Path(f"pkg/workflow/safe_outputs_specification_{type_name}_test.go")
    if not test_path.exists():
        messages.append(f"missing specification regression test for {type_name}")

    handler = Path(handler_path)
    if not handler.exists():
        messages.append(f"missing target-authorized handler {handler_path}")
        continue
    handler_text = handler.read_text()
    if enforcement_mode == "resolveTarget":
        if "resolveTarget" not in handler_text:
            messages.append(f"{handler_path} does not use resolveTarget for runtime target authorization")
    elif enforcement_mode == "resolveLabelTarget":
        if "resolveLabelTarget(" not in handler_text:
            messages.append(f"{handler_path} does not delegate to resolveLabelTarget for runtime target authorization")
        label_helper = Path("actions/setup/js/label_target_helpers.cjs")
        if not label_helper.exists() or "resolveTarget(" not in label_helper.read_text():
            messages.append(f"{label_helper} does not use resolveTarget for runtime target authorization")
    elif enforcement_mode == "reviewThreadTargetChecks":
        for needle in ("resolveInvocationContext", "threadPRNumber", "triggeringPRNumber"):
            if needle not in handler_text:
                messages.append(f"{handler_path} missing {needle} review-thread target boundary check")
    elif enforcement_mode == "commentParentTargetChecks":
        for needle in ("resolvedComment.itemNumber", "resolvedComment.kind", "expectedKind"):
            if needle not in handler_text:
                messages.append(f"{handler_path} missing {needle} comment parent target boundary check")

helper = Path("actions/setup/js/safe_output_helpers.cjs").read_text()
helper_test = Path("actions/setup/js/safe_output_helpers.test.cjs").read_text()
if "assertTargetAuthorizationInvariant" not in helper:
    messages.append("safe_output_helpers.cjs missing fail-safe target authorization invariant assertion")
for needle in (
    "should ignore agent-supplied issue numbers for triggering targets",
    "should ignore conflicting agent-supplied issue numbers for fixed targets",
    "should ignore agent-supplied PR numbers for triggering targets",
    "should ignore conflicting agent-supplied PR numbers for fixed targets",
    "ERR_TARGET_AUTHORIZATION",
):
    if needle not in helper_test:
        messages.append(f"safe_output_helpers.test.cjs missing regression coverage: {needle}")

print("\n".join(sorted(set(messages))))
PY
)

    if [ -n "$findings" ]; then
        while IFS= read -r finding; do
            log_high "IMP-005: Safe output target authorization conformance gap: $finding"
        done <<< "$findings"
    else
        log_pass "IMP-005: Safe output target authorization is specified, tested, and enforced"
    fi
}
check_safe_output_target_authorization_coverage

# MCE-001: Tool Description Constraint Disclosure (Section 8.3 MCE2)
echo "Running MCE-001: Tool Description Constraint Disclosure..."
check_mce_constraint_disclosure() {
    local tools_json="actions/setup/js/safe_outputs_tools.json"
    local failed=0
    
    if [ ! -f "$tools_json" ]; then
        log_high "MCE-001: Tool definitions file missing: $tools_json"
        return
    fi
    
    # Per spec Section 8.3 MCE2: add_comment MUST surface its constraint limits in description
    # Required: 65536 char limit, 10 mentions, and the link limit (checks the combined tool JSON file).
    # Since spec v1.29.9 the link limit is the configured max-links (default: 50) in agent content.
    if ! grep -iE "65536" "$tools_json" > /dev/null 2>&1; then
        log_medium "MCE-001: add_comment tool description may be missing 65536 character limit"
        failed=1
    fi
    if ! grep -iE "10 mention" "$tools_json" > /dev/null 2>&1; then
        log_medium "MCE-001: add_comment tool description may be missing 10 mention limit"
        failed=1
    fi
    if ! grep -iE "50 link|max-links[^\"]*default: 50" "$tools_json" > /dev/null 2>&1; then
        log_medium "MCE-001: add_comment tool description may be missing the link limit (configured max-links, default: 50)"
        failed=1
    fi
    
    # Verify add_comment description contains CONSTRAINTS or IMPORTANT keyword
    add_comment_section=$(grep -A 5 '"add_comment"' "$tools_json" 2>/dev/null || true)
    if ! grep -qE "CONSTRAINTS|IMPORTANT.*constraint|validation constraint" <<< "$add_comment_section"; then
        log_medium "MCE-001: add_comment tool description missing required CONSTRAINTS/IMPORTANT disclosure"
        failed=1
    fi
    
    if [ $failed -eq 0 ]; then
        log_pass "MCE-001: Tool descriptions properly disclose enforcement constraints"
    fi
}
check_mce_constraint_disclosure

# MCE-002: Dual Enforcement Pattern (Section 8.3 MCE4)
echo "Running MCE-002: Dual Enforcement Pattern..."
check_mce_dual_enforcement() {
    local failed=0
    local helpers_file="actions/setup/js/comment_limit_helpers.cjs"
    
    # Per spec Section 8.3 MCE4: constraints must be enforced at both MCP invocation
    # time and safe output processing time
    
    # Check constraint helper module exists
    if [ ! -f "$helpers_file" ]; then
        log_high "MCE-002: Constraint helper module missing: $helpers_file"
        failed=1
        return
    fi
    
    # Check that both the MCP gateway handler (records operations) and the safe output 
    # processor (add_comment.cjs - executes API calls) import/use the constraint helpers.
    # Per spec MCE4: dual enforcement must exist at both invocation and processing time.
    local gateway_handler="actions/setup/js/safe_outputs_handlers.cjs"
    local add_comment_handler="actions/setup/js/add_comment.cjs"
    
    for handler in "$gateway_handler" "$add_comment_handler"; do
        if [ ! -f "$handler" ]; then
            log_medium "MCE-002: Expected handler file missing: $handler"
            failed=1
            continue
        fi
        if ! grep -q "comment_limit_helpers\|enforceCommentLimits" "$handler"; then
            log_medium "MCE-002: $handler does not enforce comment constraints (dual enforcement pattern)"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "MCE-002: Dual enforcement pattern implemented in both gateway and processor"
    fi
}
check_mce_dual_enforcement

# CI-001: Cache Memory Integrity Scripts Exist (Section 11 CI6, CI10)
echo "Running CI-001: Cache Memory Integrity Scripts Exist..."
check_cache_memory_scripts() {
    local failed=0
    
    # Per spec Section 11 CI6 and CI10: setup and commit scripts must exist
    local setup_script="actions/setup/sh/setup_cache_memory_git.sh"
    local commit_script="actions/setup/sh/commit_cache_memory_git.sh"
    
    for script in "$setup_script" "$commit_script"; do
        if [ ! -f "$script" ]; then
            log_high "CI-001: Required cache memory integrity script missing: $script"
            failed=1
        fi
    done
    
    if [ $failed -eq 0 ]; then
        log_pass "CI-001: Cache memory integrity scripts exist"
    fi
}
check_cache_memory_scripts

# CI-002: Cache Memory Integrity Branch Support (Section 11.2, CI7, CI8)
echo "Running CI-002: Cache Memory Integrity Branch Support..."
check_cache_integrity_branches() {
    local setup_script="actions/setup/sh/setup_cache_memory_git.sh"
    local commit_script="actions/setup/sh/commit_cache_memory_git.sh"
    local failed=0
    
    if [ ! -f "$setup_script" ]; then
        log_medium "CI-002: Setup script missing — skipping integrity branch check"
        return
    fi
    
    # Per spec Section 11.2: all four integrity levels must be supported (merged > approved > unapproved > none)
    for level in merged approved unapproved none; do
        if ! grep -q "\"$level\"\|'$level'" "$setup_script"; then
            log_high "CI-002: Integrity level '$level' not found in setup script"
            failed=1
        fi
    done
    
    # Per spec CI8: merge-down from higher-integrity branches must be implemented
    if ! grep -q "merge\|git merge" "$setup_script"; then
        log_high "CI-002: Setup script missing merge-down implementation (CI8)"
        failed=1
    fi
    
    # Per spec CI9: merge failure must abort and exit with non-zero status
    if ! grep -qE "merge.*abort|abort.*merge|exit.*\$|exit [0-9]" "$setup_script"; then
        log_high "CI-002: Setup script missing merge failure abort/exit handling (CI9)"
        failed=1
    fi
    
    # Per spec CI11: commit script must invoke git gc --auto for compaction
    if [ -f "$commit_script" ]; then
        # The script may call git via the cache_memory_git wrapper, so match "gc --auto" too
        if ! grep -qE "git gc|[[:space:]]gc --auto" "$commit_script"; then
            log_medium "CI-002: Commit script missing 'git gc --auto' (CI11 repository compaction)"
            failed=1
        fi
    fi
    
    # Per spec CI12: commit script must handle missing .git gracefully
    if [ -f "$commit_script" ]; then
        if ! grep -q '\.git\|no.*git\|skip.*git' "$commit_script"; then
            log_medium "CI-002: Commit script may not handle missing .git directory (CI12)"
            failed=1
        fi
    fi
    
    if [ $failed -eq 0 ]; then
        log_pass "CI-002: Cache memory integrity branching properly implemented"
    fi
}
check_cache_integrity_branches

# MCE-003: Constraint Limit Consistency (Section 8.3 MCE5)
echo "Running MCE-003: Constraint Limit Consistency..."
check_mce_constraint_consistency() {
    local tools_json="actions/setup/js/safe_outputs_tools.json"
    local helpers_file="actions/setup/js/comment_limit_helpers.cjs"
    local failed=0

    if [ ! -f "$helpers_file" ]; then
        log_high "MCE-003: Constraint helper module missing: $helpers_file"
        return
    fi
    if [ ! -f "$tools_json" ]; then
        log_high "MCE-003: Tool definitions file missing: $tools_json"
        return
    fi

    # Per spec Section 8.3 MCE5: limits in tool descriptions MUST match enforcement code.
    # Extract the declared limits from comment_limit_helpers.cjs and verify they appear
    # verbatim in the tools JSON, ensuring both layers agree on the constraint values.

    # Check body length limit (65536) appears in both files
    if ! grep -q "65536" "$helpers_file"; then
        log_high "MCE-003: MAX_COMMENT_LENGTH (65536) not found in $helpers_file"
        failed=1
    fi
    if ! grep -q "65536" "$tools_json"; then
        log_high "MCE-003: 65536 character limit not found in $tools_json"
        failed=1
    fi

    # Check mention limit (10) appears in both files
    if ! grep -qE "MAX_MENTIONS\s*=\s*10|max.*mention.*10|10.*mention" "$helpers_file"; then
        log_high "MCE-003: MAX_MENTIONS (10) not declared in $helpers_file"
        failed=1
    fi
    if ! grep -qiE "10 mention|mention.*10" "$tools_json"; then
        log_high "MCE-003: 10-mention limit not found in $tools_json"
        failed=1
    fi

    # Check link limit (50) appears in both files
    if ! grep -qE "MAX_LINKS\s*=\s*50|max.*link.*50|50.*link" "$helpers_file"; then
        log_high "MCE-003: MAX_LINKS (50) not declared in $helpers_file"
        failed=1
    fi
    if ! grep -qiE "50 link|link.*50" "$tools_json"; then
        log_high "MCE-003: 50-link limit not found in $tools_json"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "MCE-003: Constraint limits are consistent between tool descriptions and enforcement code"
    fi
}
check_mce_constraint_consistency

# CI-003: Policy Hash and Nopolicy Sentinel (Section 11.4 CI3, CI4)
echo "Running CI-003: Policy Hash and Nopolicy Sentinel..."
check_policy_hash_implementation() {
    local cache_integrity_file="pkg/workflow/cache_integrity.go"
    local failed=0

    # Per spec Section 11.4 CI3: policy hash MUST be SHA-256, first 8 chars of lowercase hex
    # Per spec Section 11.4 CI4: workflows without policy MUST use "nopolicy" sentinel
    if [ ! -f "$cache_integrity_file" ]; then
        log_high "CI-003: Cache integrity implementation missing: $cache_integrity_file"
        return
    fi

    # Check SHA-256 is used for policy hash computation (CI3)
    if ! grep -q "sha256\|crypto/sha256" "$cache_integrity_file"; then
        log_high "CI-003: SHA-256 not used for policy hash computation (CI3)"
        failed=1
    fi

    # Check nopolicy sentinel constant exists (CI4)
    if ! grep -q "nopolicy\|noPolicySentinel" "$cache_integrity_file"; then
        log_high "CI-003: 'nopolicy' sentinel not found in cache integrity implementation (CI4)"
        failed=1
    fi

    # Check that the 8-character prefix is taken (CI3: first 8 chars of lowercase hex)
    if ! grep -qE "\[:8\]|first.*8|8.*char|hex\[:8\]" "$cache_integrity_file"; then
        log_medium "CI-003: 8-character hash prefix truncation not evident in $cache_integrity_file (CI3)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "CI-003: Policy hash uses SHA-256 with nopolicy sentinel as required"
    fi
}
check_policy_hash_implementation

# CI-004: .git Directory Exclusion from Cache Memory Validation (Section 11.5 CI5)
echo "Running CI-004: .git Directory Exclusion from Validation..."
check_git_dir_exclusion() {
    local setup_script="actions/setup/sh/setup_cache_memory_git.sh"
    local failed=0

    # Per spec Section 11.5 CI5: file validation steps MUST skip the .git directory.
    # The .git directory contains binary/extension-less files not managed by the agent.

    if [ ! -f "$setup_script" ]; then
        log_medium "CI-004: Setup script missing — skipping .git exclusion check"
        return
    fi

    # Check that the setup script explicitly excludes .git from validation walks.
    if ! grep -qE "\.git|not -path .*\.git|prune.*\.git|exclude.*git|skip.*\.git" "$setup_script"; then
        log_medium "CI-004: Setup script does not reference .git exclusion (CI5)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "CI-004: .git directory exclusion from validation is present"
    fi
}
check_git_dir_exclusion

# CI-005: Integrity-Scoped Cache Keys (Section 11.3 CI1)
echo "Running CI-005: Integrity-Scoped Cache Keys..."
check_integrity_scoped_keys() {
    local failed=0

    # Per spec Section 11.3 CI1: All cache-memory keys MUST include the integrity level
    # and policy hash as prefixes in the format: memory-{integrityLevel}-{policyHash}-...

    local cache_lock_files
    cache_lock_files=$(find .github/workflows -name "*.lock.yml" -exec grep -l "GH_AW_CACHE_MEMORY\|cache-memory" {} \; 2>/dev/null)

    if [ -z "$cache_lock_files" ]; then
        log_pass "CI-005: No cache-memory workflows found — nothing to check"
        return
    fi

    while IFS= read -r workflow; do
        # Extract cache keys from the workflow
        # Valid format: memory-{integrityLevel}-{policyHash}-...
        # integrityLevel must be one of: merged, approved, unapproved, none
        # policyHash must be 8-char hex or the sentinel "nopolicy"
        while IFS= read -r key_line; do
            key=$(echo "$key_line" | sed 's/.*key:\s*//')
            if [[ "$key" =~ ^memory- ]]; then
                if ! echo "$key" | grep -qE "^memory-(merged|approved|unapproved|none)-(nopolicy|[0-9a-f]{8})-"; then
                    log_high "CI-005: Cache key in $workflow does not follow integrity-scoped format (CI1): $key"
                    failed=1
                fi
            fi
        done < <(grep "key: memory-" "$workflow" 2>/dev/null)
    done <<< "$cache_lock_files"

    if [ $failed -eq 0 ]; then
        log_pass "CI-005: All cache-memory keys use the integrity-scoped format (CI1)"
    fi
}
check_integrity_scoped_keys

# CI-006: Restore Key Cascade (Section 11.3 CI2)
echo "Running CI-006: Restore Key Cascade..."
check_restore_key_cascade() {
    local failed=0

    # Per spec Section 11.3 CI2: Restore keys MUST use the same integrity-scoped prefix
    # so that a partial key match never crosses integrity level boundaries.
    # The restore-keys pattern must not contain a run_id (to allow matching prior runs).

    local cache_lock_files
    cache_lock_files=$(find .github/workflows -name "*.lock.yml" -exec grep -l "GH_AW_CACHE_MEMORY\|cache-memory" {} \; 2>/dev/null)

    if [ -z "$cache_lock_files" ]; then
        log_pass "CI-006: No cache-memory workflows found — nothing to check"
        return
    fi

    while IFS= read -r workflow; do
        # Check each restore-key entry that starts with "memory-"
        while IFS= read -r restore_key; do
            key=$(echo "$restore_key" | sed 's/^\s*//')
            if [[ "$key" =~ ^memory- ]]; then
                # restore-keys should include the integrity level and policy hash prefix
                # but must NOT include the run_id (to match prior runs of same workflow)
                if ! echo "$key" | grep -qE "^memory-(merged|approved|unapproved|none)-(nopolicy|[0-9a-f]{8})-"; then
                    # Allow the legacy fallback "memory-" entry documented in spec
                    if [ "$key" != "memory-" ]; then
                        log_high "CI-006: Restore key in $workflow does not use integrity-scoped prefix (CI2): $key"
                        failed=1
                    fi
                fi
                # Restore keys must NOT include github.run_id (they are prefix-only)
                if echo "$key" | grep -q "run_id"; then
                    log_medium "CI-006: Restore key in $workflow includes run_id — should be prefix-only for cascade (CI2): $key"
                    failed=1
                fi
            fi
        done < <(awk '/restore-keys:/,/^[^|]/' "$workflow" 2>/dev/null | grep "memory-")
    done <<< "$cache_lock_files"

    if [ $failed -eq 0 ]; then
        log_pass "CI-006: All cache-memory restore keys use the integrity-scoped prefix (CI2)"
    fi
}
check_restore_key_cascade

# MCE-004: Early Validation at MCP Invocation (Section 8.3 MCE1)
echo "Running MCE-004: Early Validation at MCP Invocation..."
check_mce_early_validation() {
    local gateway_handler="actions/setup/js/safe_outputs_handlers.cjs"
    local failed=0

    # Per spec Section 8.3 MCE1: MCP servers MUST enforce operational constraints during
    # tool invocation (Phase 4) rather than deferring all validation to safe output
    # processing (Phase 6). This provides immediate feedback to the LLM.

    if [ ! -f "$gateway_handler" ]; then
        log_high "MCE-004: MCP gateway handler missing: $gateway_handler"
        return
    fi

    # Check that constraint validation (enforceCommentLimits or equivalent) is called
    # before the operation is appended to safe outputs (appendSafeOutput)
    if ! grep -q "enforceCommentLimits\|enforceConstraints\|validateEarly" "$gateway_handler"; then
        log_high "MCE-004: MCP gateway handler does not call early constraint validation (MCE1)"
        failed=1
    fi

    # Verify the handler references MCE1 requirement in documentation
    if ! grep -q "MCE1\|Early Validation\|tool invocation" "$gateway_handler"; then
        log_medium "MCE-004: MCE1 early validation pattern not documented in $gateway_handler"
        failed=1
    fi

    # Ensure validation occurs before recording (appendSafeOutput / recordOperation)
    # by checking that enforceCommentLimits appears before appendSafeOutput in the file
    enforce_line=$(grep -n "enforceCommentLimits" "$gateway_handler" | head -1 | cut -d: -f1)
    append_line=$(grep -n "appendSafeOutput" "$gateway_handler" | head -1 | cut -d: -f1)
    if [ -n "$enforce_line" ] && [ -n "$append_line" ]; then
        if [ "$enforce_line" -gt "$append_line" ]; then
            log_critical "MCE-004: enforceCommentLimits appears AFTER appendSafeOutput — validation is not early (MCE1)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "MCE-004: MCP gateway enforces constraints early at tool invocation (MCE1)"
    fi
}
check_mce_early_validation

# MCE-005: Actionable Error Responses (Section 8.3 MCE3)
echo "Running MCE-005: Actionable Error Responses..."
check_mce_actionable_errors() {
    local helpers_file="actions/setup/js/comment_limit_helpers.cjs"
    local gateway_handler="actions/setup/js/safe_outputs_handlers.cjs"
    local failed=0

    # Per spec Section 8.3 MCE3: When constraints are violated, MCP servers MUST return
    # error responses that:
    #   1. Identify the violated constraint with specific name and limit
    #   2. Report the actual value that triggered the violation
    #   3. Provide remediation guidance on how to correct the issue
    #   4. Use standard error codes (E006-E008 for add_comment limits in §8.3 MCE table)
    #
    # Note: §8.3 assigns E006=body-length, E007=mentions, E008=links for add_comment MCP
    # constraint violations. §9.5 defines a separate global error catalog where
    # E006=INVALID_LABEL, E007=API_ERROR, E008=SANITIZATION_FAILED. These two uses are
    # distinct contexts: §8.3 codes apply to MCP-layer constraint violations; §9.5 codes
    # apply to processor-layer validation and API errors.

    if [ ! -f "$helpers_file" ]; then
        log_high "MCE-005: Constraint helper module missing: $helpers_file"
        return
    fi

    # Check that error messages identify the constraint name and limit (requirement 1)
    if ! grep -qE "E006.*length|E007.*mention|E008.*link" "$helpers_file"; then
        log_medium "MCE-005: Error messages do not clearly identify constraint name in $helpers_file (MCE3 req 1)"
        failed=1
    fi

    # Check that error messages report the actual violating value (requirement 2)
    # Look for patterns like "got ${body.length}" or "contains ${mentions}" 
    if ! grep -qE "got \\\${|contains \\\${|\\.length\}" "$helpers_file"; then
        log_medium "MCE-005: Error messages do not report the actual violating value in $helpers_file (MCE3 req 2)"
        failed=1
    fi

    # Check that error responses include remediation guidance (requirement 3)
    # Either via a structured data.guidance field or guidance-oriented language in errors
    if ! grep -qE "guidance|reduce|Reduce|consider|Consider|fewer|lower" "$helpers_file"; then
        log_low "MCE-005: Error responses in $helpers_file may lack remediation guidance (MCE3 req 3)"
        failed=1
    fi

    # Check that standard error codes are used (requirement 4)
    if ! grep -qE "E006|E007|E008" "$helpers_file"; then
        log_medium "MCE-005: Standard error codes E006-E008 not used in $helpers_file (MCE3 req 4)"
        failed=1
    fi

    # Check gateway handler re-throws with standard -32602 JSON-RPC error code
    if [ -f "$gateway_handler" ]; then
        if ! grep -q "\-32602" "$gateway_handler"; then
            log_medium "MCE-005: MCP gateway handler does not return -32602 JSON-RPC error code for constraint violations (MCE3)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "MCE-005: Error responses include constraint identification, actual values, and standard codes (MCE3)"
    fi
}
check_mce_actionable_errors

# MCE-006: JSON-RPC Core Server Error Code Validity and Plain Object Error Handling (Section 8.2)
echo "Running MCE-006: JSON-RPC Core Server Error Code Validity..."
check_mce_core_error_handling() {
    local core_file="actions/setup/js/mcp_server_core.cjs"
    local failed=0

    # Per spec Section 8.2 (JSON-RPC 2.0 compliance): The MCP server MUST return valid
    # JSON-RPC error codes (negative integers) in all error responses. Positive integers
    # such as process exit codes (1, 2, etc.) are NOT valid JSON-RPC error codes and MUST
    # NOT be used, as they produce non-conformant responses (e.g. "code=1").
    # The handleMessage function MUST also properly serialize error messages from thrown
    # plain objects (non-Error instances) to avoid '[object Object]' in error responses.

    if [ ! -f "$core_file" ]; then
        log_high "MCE-006: MCP server core file missing: $core_file"
        return
    fi

    # Check that the error code is validated as a negative integer before use.
    # The guard pattern (e.code < 0) prevents positive subprocess exit codes from
    # being forwarded as JSON-RPC error codes.
    if ! grep -qE "e\.code < 0|err\.code < 0|code.*<.*0" "$core_file"; then
        log_critical "MCE-006: MCP server core does not guard against non-negative JSON-RPC error codes — non-conformant responses possible (Section 8.2)"
        failed=1
    fi

    # Check that error messages from thrown plain objects are serialized to a string
    # to prevent '[object Object]' appearing as the error message when non-Error
    # instances are thrown by handler code. This can be done directly with String()
    # or via the shared getErrorMessage() helper from error_helpers.cjs, as long as
    # that helper itself guards against non-string `.message` values.
    local helper_file="actions/setup/js/error_helpers.cjs"
    local uses_string_directly=0
    local uses_safe_helper=0

    if grep -qE 'String\(e\.message\)|String\(err\.message\)' "$core_file"; then
        uses_string_directly=1
    fi

    if grep -qE 'getErrorMessage' "$core_file" && [ -f "$helper_file" ]; then
        # The helper must not fall back to stringifying the entire error object when
        # the error has a non-string `.message` property — it must coerce the message
        # value itself instead.
        if grep -qzE 'message = typeof error\.message === "string" \? error\.message : String\(error\.message\)' "$helper_file"; then
            uses_safe_helper=1
        fi
    fi

    if [ $uses_string_directly -eq 0 ] && [ $uses_safe_helper -eq 0 ]; then
        log_high "MCE-006: MCP server core does not use String() for error message serialization — risk of '[object Object]' in responses (Section 8.2)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "MCE-006: MCP server core enforces valid JSON-RPC error codes and proper error message serialization (Section 8.2)"
    fi
}
check_mce_core_error_handling

# SEC-006: Error Code Catalog Completeness (Section 9.5, v1.26.0)
# Spec v1.26.0 expanded the error catalog to E001-E010, adding E009 (CONFIG_HASH_MISMATCH)
# and E010 (RATE_LIMIT_EXCEEDED). Implementations MUST use standardized error codes for
# all validation and execution failures (Section 9.5 normative requirement).
echo "Running SEC-006: Error Code Catalog Completeness (Section 9.5)..."
check_error_catalog_completeness() {
    local spec_file="docs/src/content/docs/specs/safe-outputs-specification.md"
    local processor_dir="actions/setup/js"
    local failed=0

    # Verify spec defines the full E001-E010 catalog (introduced in v1.26.0)
    for code in E009 E010; do
        if ! grep -q "$code" "$spec_file"; then
            log_high "SEC-006: Spec does not define error code $code — catalog may be out of date"
            failed=1
        fi
    done

    # Check that E009 (CONFIG_HASH_MISMATCH) and E010 (RATE_LIMIT_EXCEEDED) are referenced
    # in implementation handler files (processor layer must recognise all catalog codes)
    if [ -d "$processor_dir" ]; then
        if ! grep -rqE "E009|CONFIG_HASH_MISMATCH" "$processor_dir"/ 2>/dev/null; then
            log_medium "SEC-006: No handler references E009 (CONFIG_HASH_MISMATCH) — rate-limit and hash-mismatch error codes may be absent from processor"
            failed=1
        fi
        if ! grep -rqE "E010|RATE_LIMIT_EXCEEDED" "$processor_dir"/ 2>/dev/null; then
            log_medium "SEC-006: No handler references E010 (RATE_LIMIT_EXCEEDED) — rate-limit retry error code may be absent from processor"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-006: Error code catalog E001-E010 is complete and referenced in spec and implementation"
    fi
}
check_error_catalog_completeness

# SEC-007: EH1 Early Failure Detection - Validation Before API (Section 9.5, v1.26.0)
# Requirement EH1: Validation errors (E001-E006) MUST be detected before any GitHub API calls.
# Scope: applies to safe-output processor handlers (files that record NDJSON operations).
echo "Running SEC-007: EH1 Early Failure Detection (Section 9.5)..."
check_early_failure_detection() {
    local failed=0

    # Only check files that are safe-output processors (handle recorded NDJSON operations).
    # These files directly process NDJSON operations (not just import a helper for staged mode).
    while IFS= read -r handler; do
        # Must reference NDJSON/safeOutput in processing context (not just import helpers)
        if ! grep -qE "output\.ndjson|processOperation|safe_outputs_processor|recordOperation" "$handler" 2>/dev/null; then
            continue
        fi
        if ! grep -qE "octokit\.|github\.rest\." "$handler" 2>/dev/null; then
            continue
        fi
        # The handler must contain validation/sanitization before any octokit call.
        if ! grep -qE "validate|sanitize|enforce|E00[1-6]|INVALID_SCHEMA|LIMIT_EXCEEDED|UNAUTHORIZED_DOMAIN|INVALID_TARGET_REPO|MISSING_PARENT|INVALID_LABEL" "$handler" 2>/dev/null; then
            log_medium "SEC-007: $handler is a safe-output handler but may lack pre-API validation (EH1 requirement)"
            failed=1
        fi
    done < <(find actions/setup/js -name "*.cjs" ! -name "*test*" 2>/dev/null)

    if [ $failed -eq 0 ]; then
        log_pass "SEC-007: Safe-output handlers include pre-API validation checks (EH1)"
    fi
}
check_early_failure_detection

# AR2-001: Artifact-Based Communication (Section 3.1, AR2, v1.26.0)
# AR2: Agent-to-processor communication MUST use GitHub Actions artifacts.
# Environment variables, network channels, and shared filesystems MUST NOT be used.
echo "Running AR2-001: Artifact-Based Communication (Section 3.1 AR2)..."
check_artifact_communication() {
    local failed=0

    # Check that compiled workflow files use artifact upload/download for safe outputs
    local upload_count
    upload_count=$(grep -rl "upload-artifact\|actions/upload-artifact" .github/workflows/ 2>/dev/null | wc -l)
    if [ "$upload_count" -eq 0 ]; then
        log_medium "AR2-001: No workflow found using artifact upload — AR2 artifact-based communication may not be implemented"
        failed=1
    fi

    local download_count
    download_count=$(grep -rl "download-artifact\|actions/download-artifact" .github/workflows/ 2>/dev/null | wc -l)
    if [ "$download_count" -eq 0 ]; then
        log_medium "AR2-001: No workflow found using artifact download — AR2 artifact-based communication may not be implemented"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "AR2-001: Workflows use GitHub Actions artifacts for agent-to-processor communication (AR2)"
    fi
}
check_artifact_communication

# TYPE-001: merge_pull_request Handler Existence and Default Branch Protection (Section 7.3, v1.17.0)
echo "Running TYPE-001: merge_pull_request Handler Existence and Default Branch Protection..."
check_merge_pull_request_handler() {
    local handler="actions/setup/js/merge_pull_request.cjs"
    local failed=0

    # Per spec Section 7.3: merge_pull_request handler must exist
    if [ ! -f "$handler" ]; then
        log_high "TYPE-001: merge_pull_request handler missing: $handler"
        return
    fi

    # Per spec Section 7.3: Merge to the repository default branch MUST be refused
    if ! grep -q "isDefault" "$handler"; then
        log_critical "TYPE-001: merge_pull_request handler does not check isDefault — default branch protection missing"
        failed=1
    fi

    # Per spec Section 7.3: Policy gates must be enforced (required checks, review decision)
    if ! grep -qE "requiredChecks|review_decision|required_labels|allowed_labels" "$handler"; then
        log_high "TYPE-001: merge_pull_request handler missing policy gate checks"
        failed=1
    fi

    # Per spec Section 7.3: mergeability check must be present
    if ! grep -q "mergeable" "$handler"; then
        log_high "TYPE-001: merge_pull_request handler does not verify mergeability"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-001: merge_pull_request handler exists with default branch protection and policy gates"
    fi
}
check_merge_pull_request_handler

# TYPE-002: comment_memory Memory ID Validation (Section 7.3, v1.18.0)
echo "Running TYPE-002: comment_memory Memory ID Validation..."
check_comment_memory_validation() {
    local handler="actions/setup/js/comment_memory.cjs"
    local helpers="actions/setup/js/comment_memory_helpers.cjs"
    local failed=0

    # Per spec Section 7.3: comment_memory handler must exist
    if [ ! -f "$handler" ]; then
        log_high "TYPE-002: comment_memory handler missing: $handler"
        return
    fi

    # Per spec Section 7.3: memory_id MUST be validated as [A-Za-z0-9_-]+
    if ! grep -qE "\[A-Za-z0-9_-\]" "$handler" "$helpers" 2>/dev/null; then
        log_critical "TYPE-002: comment_memory does not validate memory_id with [A-Za-z0-9_-]+ pattern — path traversal risk"
        failed=1
    fi

    # Per spec Section 7.3: Managed comment scan MUST be bounded by a maximum page limit
    if ! grep -qE "MAX_SCAN_PAGES|maxScanPages|scan.*limit|COMMENT_MEMORY_MAX_SCAN" "$handler"; then
        log_high "TYPE-002: comment_memory scan is not bounded by a maximum page limit"
        failed=1
    fi

    # Per spec Section 7.3: Body content MUST undergo sanitization before upsert
    if ! grep -qE "sanitize|validateBody|enforceComment" "$handler"; then
        log_high "TYPE-002: comment_memory body content does not appear to be sanitized before upsert"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-002: comment_memory handler validates memory_id, bounds scanning, and sanitizes body"
    fi
}
check_comment_memory_validation

# TYPE-003: comment_memory Not Exposed as MCP Tool (Section 7.3, v1.18.0)
echo "Running TYPE-003: comment_memory Not Exposed as Agent MCP Tool..."
check_comment_memory_not_mcp_tool() {
    local safe_outputs_tools="actions/setup/js/safe_outputs_tools.json"
    local failed=0

    # Per spec Section 7.3: comment_memory MUST NOT be exposed as an agent-editable MCP tool
    # when file-based comment-memory synchronization is active.
    if [ -f "$safe_outputs_tools" ]; then
        if grep -q '"comment_memory"' "$safe_outputs_tools"; then
            log_high "TYPE-003: comment_memory is registered as an agent MCP tool in $safe_outputs_tools — spec requires it NOT be exposed"
            failed=1
        fi
    fi

    # Also check the gateway handler tool registration
    local gateway="actions/setup/js/safe_outputs_handlers.cjs"
    if [ -f "$gateway" ]; then
        if grep -qE '"comment_memory"|comment_memory.*tool.*register' "$gateway"; then
            log_medium "TYPE-003: comment_memory may be registered as an MCP tool in $gateway — verify file-based sync is used instead"
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-003: comment_memory is not registered as an agent-editable MCP tool"
    fi
}
check_comment_memory_not_mcp_tool

# TYPE-004: create-issue Auto-Injection for Workflows Without safe-outputs (Section 4.3, v1.19.0)
echo "Running TYPE-004: create-issue Auto-Injection..."
check_create_issue_auto_injection() {
    local failed=0

    # Per spec Section 4.3 (v1.19.0): When no safe-outputs: section is present, the compiler
    # MUST automatically inject a default create-issue configuration (max: 1, labels: [workflowID],
    # title-prefix: "[workflowID]"). Auto-injection is suppressed when any non-builtin safe output
    # is explicitly configured.

    # Verify the Go compiler implements auto-injection by checking test or implementation files
    if ! grep -rqE "auto.inject.*create.issue|inject.*create.issue|autoInject|injectDefault.*create" pkg/workflow/ 2>/dev/null; then
        log_high "TYPE-004: No evidence of create-issue auto-injection logic in pkg/workflow/ (spec Section 4.3 v1.19.0)"
        failed=1
    fi

    # Verify auto-injection is suppressed when non-builtin outputs are configured
    if ! grep -rqE "suppress.*inject|non.builtin|noop.*missing.tool.*missing.data|system.type" pkg/workflow/ 2>/dev/null; then
        log_medium "TYPE-004: Cannot confirm auto-injection suppression for non-builtin safe outputs (spec Section 4.3 v1.19.0)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-004: create-issue auto-injection is implemented and suppression logic exists"
    fi
}
check_create_issue_auto_injection

# INT-001: JSON Schema Draft 7 Validation (Section 9.1)
echo "Running INT-001: JSON Schema Draft 7 Validation..."
check_json_schema_draft7() {
    local tools_json="actions/setup/js/safe_outputs_tools.json"
    local gateway_handler="actions/setup/js/safe_outputs_handlers.cjs"
    local failed=0

    # Per spec Section 9.1: All tool invocations MUST validate against JSON Schema Draft 7.
    # Check that tool schemas declare draft-07 or that the gateway validates using Ajv/equivalent.

    if [ ! -f "$tools_json" ]; then
        log_high "INT-001: Tool definitions file missing: $tools_json"
        return
    fi

    # Per spec Section 9.1: Schema validation is provided by the MCP framework via inputSchema.
    # Check that the tool definitions include inputSchema on all tools, which enables
    # JSON Schema Draft 7 validation at the MCP server level.
    # Note: Explicit Ajv usage is one approach; relying on MCP framework schema enforcement
    # via inputSchema is the primary conformant pattern in this implementation.

    # Verify inputSchema is present on all tools (required by JSON Schema Draft 7 pattern)
    local tools_without_schema
    tools_without_schema=$(python3 -c "
import json, sys
try:
    data = json.load(open('$tools_json'))
    tools = data if isinstance(data, list) else data.get('tools', [])
    missing = [t.get('name','?') for t in tools if isinstance(t, dict) and 'inputSchema' not in t]
    if missing: print(','.join(missing))
except Exception as e:
    sys.exit(0)
" 2>/dev/null)
    if [ -n "$tools_without_schema" ]; then
        log_medium "INT-001: Tools missing inputSchema in $tools_json: $tools_without_schema"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "INT-001: Tool schemas include inputSchema for JSON Schema Draft 7 validation"
    fi
}
check_json_schema_draft7

# INT-002: Sanitization Pipeline Completeness (Section 9.4 S1, S4)
echo "Running INT-002: Sanitization Pipeline Completeness..."
check_sanitization_pipeline() {
    local core_sanitizer="actions/setup/js/sanitize_content_core.cjs"
    local fallback_sanitizer="actions/setup/js/sanitize_content.cjs"
    local failed=0

    # Per spec Section 9.4: Implementations MUST apply these stages in order:
    # S1: Null byte removal (remove \x00 and control chars)
    # S4: HTML tag filtering (remove <script>, <iframe>, on* event handlers)

    local sanitizer_file=""
    if [ -f "$core_sanitizer" ]; then
        sanitizer_file="$core_sanitizer"
    elif [ -f "$fallback_sanitizer" ]; then
        sanitizer_file="$fallback_sanitizer"
    else
        log_high "INT-002: Sanitization implementation file missing (expected $core_sanitizer)"
        return
    fi

    # Check S1: Null byte / control character removal (Section 9.4 S1)
    # Spec requires removal of all null bytes (\0, \x00).
    # Implementation may use a control-char range starting at \x00 (e.g., /[\x00-\x08...]/)
    if ! grep -qE 'x00|removeNull|null.*byte|byte.*null' "$sanitizer_file"; then
        log_high "INT-002: Sanitization pipeline missing null byte removal (Section 9.4 S1)"
        failed=1
    fi

    # Check S4: HTML tag filtering — <script>, <iframe>, on* event handlers (Section 9.4 S4)
    if ! grep -qE 'script|iframe|on\*|onerror|onclick|event.*handler|dangerous.*attr|strip.*attr' "$sanitizer_file"; then
        log_high "INT-002: Sanitization pipeline missing HTML tag/event handler filtering (Section 9.4 S4)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "INT-002: Sanitization pipeline implements null byte removal (S1) and HTML filtering (S4)"
    fi
}
check_sanitization_pipeline

# EXEC-001: System Types Processed Last (Section 10.2)
echo "Running EXEC-001: System Types Processed Last..."
check_system_types_ordering() {
    local manager_file="actions/setup/js/safe_output_handler_manager.cjs"
    local failed=0

    # Per spec Section 10.2: Operations execute in NDJSON order, with system types
    # (noop, missing_tool, missing_data, report_incomplete) processed LAST.

    if [ ! -f "$manager_file" ]; then
        log_high "EXEC-001: Safe output handler manager missing: $manager_file"
        return
    fi

    # Check that system types are collected separately (prerequisite for last processing)
    if ! grep -qE "missing_tool.*missing_data.*noop|collect.*missing|system.*type" "$manager_file"; then
        log_medium "EXEC-001: Handler manager does not appear to separate system types for ordering (Section 10.2)"
        failed=1
    fi

    # Verify that noop, missing_tool, missing_data, report_incomplete are recognized as a group
    if ! grep -q "report_incomplete" "$manager_file"; then
        log_medium "EXEC-001: report_incomplete system type not handled in $manager_file (Section 10.2)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "EXEC-001: System types (noop, missing_tool, missing_data, report_incomplete) are grouped for last processing"
    fi
}
check_system_types_ordering

# EXEC-002: Zero Max Limit Disables Type (Section 10.6)
echo "Running EXEC-002: Zero Max Limit Disables Type..."
check_zero_max_disables_type() {
    local failed=0

    # Per spec Section 10.6: When max: 0 is configured for a safe output type,
    # the type MUST be disabled (MCP tool not registered, no config generated).

    # Check Go compiler: types with max: 0 should not appear in generated config
    if grep -rqE "max.*==.*0|\.Max.*==.*0|maxIsZero|disabledType|skipZeroMax" pkg/workflow/safe_outputs*.go 2>/dev/null; then
        log_pass "EXEC-002: Compiler handles max: 0 type disabling"
        return
    fi

    # Alternative: check if there are tests validating zero-max disabling
    if grep -rqE "max.*0.*disabled|max.*:.*0|\"max\".*0" pkg/workflow/safe_outputs*test*.go 2>/dev/null; then
        log_pass "EXEC-002: Tests validate max: 0 type disabling behavior"
        return
    fi

    # Check if the gateway handler skips tools not present in config (indirectly validates zero-max)
    local gateway="actions/setup/js/safe_outputs_handlers.cjs"
    if [ -f "$gateway" ]; then
        if grep -qE "toolsConfig|registeredTools|register.*tool|tool.*register" "$gateway"; then
            log_pass "EXEC-002: Gateway registers tools from config (zero-max types absent from config will not be registered)"
            return
        fi
    fi

    log_medium "EXEC-002: No explicit evidence that max: 0 disables/unregisters the safe output type (Section 10.5)"
    failed=1

    if [ $failed -eq 0 ]; then
        log_pass "EXEC-002: max: 0 properly disables safe output type registration"
    fi
}
check_zero_max_disables_type

# WTD-001: Reviewable Annotation Requirements (Section 10.5 WTD1, T-WTD-001)
echo "Running WTD-001: Reviewable Annotation Requirements..."
check_wtd_reviewable_annotation() {
    local threat_warning_file="actions/setup/js/threat_detection_warning.cjs"
    local footer_file="actions/setup/js/generate_footer.cjs"
    local failed=0

    # Per spec Section 10.5 WTD1: Reviewable outputs MUST include all three of:
    # 1. A caution block with "agentic threat detected" text
    # 2. A visible threat label string: "agentic threat detected"
    # 3. An XML comment marker: <!-- gh-aw-threat-detected -->
    # The implementation uses generate_footer.cjs (for the caution block) and
    # threat_detection_warning.cjs (centralised marker/helper).

    if [ ! -f "$footer_file" ]; then
        log_high "WTD-001: Footer generator missing: $footer_file"
        return
    fi

    # Check caution block with WTD1-required text (requirement 1)
    if ! grep -q "\[!CAUTION\]" "$footer_file"; then
        log_critical "WTD-001: Footer generator missing [!CAUTION] block (WTD1 requirement 1)"
        failed=1
    fi

    # Check label string "agentic threat detected" (requirement 2)
    # The footer may delegate to a centralised template (threat_detection_caution.md) or
    # to threat_detection_warning.cjs, so accept those as equivalent evidence.
    local label_found=0
    if grep -q "agentic threat detected" "$footer_file" 2>/dev/null; then
        label_found=1
    elif grep -q "threat_detection_caution" "$footer_file" 2>/dev/null; then
        local caution_template="actions/setup/md/threat_detection_caution.md"
        if [ -f "$caution_template" ] && grep -q "agentic threat detected" "$caution_template" 2>/dev/null; then
            label_found=1
        elif [ -f "$threat_warning_file" ] && grep -q "agentic threat detected" "$threat_warning_file" 2>/dev/null; then
            label_found=1
        fi
    elif grep -q "getDetectionWarningMessage" "$footer_file" 2>/dev/null; then
        # Footer delegates to messages_run_status.cjs, which renders threat_detection_caution.md
        local status_file="actions/setup/js/messages_run_status.cjs"
        local caution_template="actions/setup/md/threat_detection_caution.md"
        if [ -f "$status_file" ] && grep -q "threat_detection_caution.md" "$status_file" 2>/dev/null &&
            [ -f "$caution_template" ] && grep -q "agentic threat detected" "$caution_template" 2>/dev/null; then
            label_found=1
        fi
    fi
    if [ $label_found -eq 0 ]; then
        log_critical "WTD-001: Footer generator missing 'agentic threat detected' label string (WTD1 requirement 2)"
        failed=1
    fi

    # Check XML comment marker (requirement 3) — may be defined in the centralised
    # threat_detection_warning.cjs helper and injected via getThreatDetectedMarker()
    local marker_found=0
    if grep -q "gh-aw-threat-detected" "$footer_file" 2>/dev/null; then
        marker_found=1
    elif [ -f "$threat_warning_file" ] && grep -q "gh-aw-threat-detected" "$threat_warning_file" 2>/dev/null; then
        # Footer delegates to threat_detection_warning.cjs via getThreatDetectedMarker
        if grep -q "getThreatDetectedMarker" "$footer_file"; then
            marker_found=1
        fi
    fi
    if [ $marker_found -eq 0 ] && grep -q "getDetectionWarningMessage" "$footer_file" 2>/dev/null; then
        # Footer delegates to messages_run_status.cjs, which emits the gh-aw-threat-detected marker
        local status_file="actions/setup/js/messages_run_status.cjs"
        if [ -f "$status_file" ] && grep -q "gh-aw-threat-detected" "$status_file" 2>/dev/null; then
            marker_found=1
        fi
    fi
    if [ $marker_found -eq 0 ]; then
        log_critical "WTD-001: XML marker '<!-- gh-aw-threat-detected -->' not found in footer or centralised helper (WTD1 requirement 3)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "WTD-001: Reviewable annotation includes caution block, threat label, and XML marker (WTD1)"
    fi
}
check_wtd_reviewable_annotation

# WTD-002: Convertible Fallback push_to_pull_request_branch → create_pull_request (Section 10.5 WTD2, T-WTD-002)
echo "Running WTD-002: Convertible Fallback for push_to_pull_request_branch..."
check_wtd_convertible_fallback() {
    local push_handler="actions/setup/js/push_to_pull_request_branch.cjs"
    local manager="actions/setup/js/safe_output_handler_manager.cjs"
    local failed=0

    # Per spec Section 10.5 WTD2: push_to_pull_request_branch MUST fall back to
    # create_pull_request with WTD1 caution, label, and XML marker when threat
    # detection executes in warn mode and reports a threat signal.

    if [ ! -f "$push_handler" ]; then
        log_high "WTD-002: push_to_pull_request_branch handler missing: $push_handler"
        failed=1
    else
        # Check the handler has detection conclusion handling
        if ! grep -q "GH_AW_DETECTION_CONCLUSION\|detectionConclusionEnv" "$push_handler"; then
            log_high "WTD-002: push_to_pull_request_branch handler does not check GH_AW_DETECTION_CONCLUSION (WTD2)"
            failed=1
        fi

        # Check it creates a review PR (fallback to create_pull_request semantics)
        # The handler may create a pull request directly via octokit rather than
        # delegating to the create_pull_request safe output type
        if ! grep -qE "create_pull_request|createPullRequest|review.*PR|review.*pr|pulls\.create|review_pr" "$push_handler"; then
            log_high "WTD-002: push_to_pull_request_branch handler missing create_pull_request fallback (WTD2)"
            failed=1
        fi

        # Check that the caution text is emitted in the fallback.
        # The handler may delegate to messages_run_status.cjs via
        # getDetectionWarningBlocks(), which renders the WTD1 caution template
        # (threat_detection_caution.md) for threat_detected and the WTD1a
        # engine-error template for tooling failures. Accept that chain as
        # equivalent evidence.
        local threat_label_found=0
        if grep -q "agentic threat detected" "$push_handler" 2>/dev/null; then
            threat_label_found=1
        elif grep -q "getDetectionWarningBlocks" "$push_handler" 2>/dev/null; then
            local threat_status_file="actions/setup/js/messages_run_status.cjs"
            local threat_caution_template="actions/setup/md/threat_detection_caution.md"
            if [ -f "$threat_status_file" ] && grep -q "threat_detection_caution.md" "$threat_status_file" 2>/dev/null &&
                [ -f "$threat_caution_template" ] && grep -q "agentic threat detected" "$threat_caution_template" 2>/dev/null; then
                threat_label_found=1
            fi
        fi
        if [ $threat_label_found -eq 0 ]; then
            log_high "WTD-002: push_to_pull_request_branch fallback missing 'agentic threat detected' text (WTD2 / WTD1)"
            failed=1
        fi
    fi

    # Also verify the handler manager registers push_to_pull_request_branch as Convertible
    if [ -f "$manager" ]; then
        if ! grep -qE "convertible|push_to_pull_request_branch.*create_pull_request|Convertible" "$manager"; then
            log_medium "WTD-002: Handler manager does not declare push_to_pull_request_branch as Convertible (WTD2)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "WTD-002: push_to_pull_request_branch has convertible fallback to create_pull_request (WTD2)"
    fi
}
check_wtd_convertible_fallback

# WTD-003: Abort-Class Outputs Produce Threat-Detected Error Outcomes (Section 10.5 WTD3, T-WTD-003)
echo "Running WTD-003: Abort-Class Output Handling..."
check_wtd_abort_outputs() {
    local manager="actions/setup/js/safe_output_handler_manager.cjs"
    local failed=0

    # Per spec Section 10.5 WTD3: Abort-classified outputs MUST NOT be applied.
    # Implementations MUST activate a threat-detected code path, emit an explicit
    # failure summary, and return a machine-readable threat-detected error outcome.

    if [ ! -f "$manager" ]; then
        log_high "WTD-003: Safe output handler manager missing: $manager"
        return
    fi

    # Check THREAT_WARNING_ABORT_TYPES set exists (defines abort-class types)
    if ! grep -q "THREAT_WARNING_ABORT_TYPES" "$manager"; then
        log_critical "WTD-003: THREAT_WARNING_ABORT_TYPES not defined in handler manager (WTD3)"
        failed=1
    fi

    # Check abort policy stops execution (MUST NOT apply the safe output)
    if ! grep -qE "policy.*abort|abort.*policy|abort.*threat|threat.*abort" "$manager"; then
        log_high "WTD-003: Abort policy branch not found in handler manager (WTD3)"
        failed=1
    fi

    # Check machine-readable threat-detected error outcome is returned
    if ! grep -qE "threat_detected_abort_policy|threatDetected.*true|errorCode.*threat" "$manager"; then
        log_high "WTD-003: No machine-readable threat-detected error outcome in handler manager (WTD3)"
        failed=1
    fi

    # Verify WTD3 requirement ID is referenced in code comments (for traceability)
    if ! grep -q "WTD3\|WTD-3\|Requirement.*WTD" "$manager"; then
        log_low "WTD-003: WTD3 requirement ID not referenced in handler manager for traceability"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "WTD-003: Abort-class outputs have threat-detected abort handling and machine-readable error outcomes (WTD3)"
    fi
}
check_wtd_abort_outputs

# TYPE-005: add_comment Status-Comment Reuse Extension (Section 7.1, v1.21.0)
echo "Running TYPE-005: add_comment Status-Comment Reuse Extension..."
check_add_comment_status_target() {
    local handler="actions/setup/js/add_comment.cjs"
    local failed=0

    # Per spec Section 7.1 (v1.21.0):
    # 1. When target:"status" is set and a reusable status comment ID is available,
    #    implementations MUST update the existing issue/PR comment instead of creating a new one.
    # 2. When target:"status" is set but no reusable status comment ID is available,
    #    implementations MUST create a new comment.
    # 3. target:"status" and comment_id MUST be rejected for discussion comments.

    if [ ! -f "$handler" ]; then
        log_high "TYPE-005: add_comment handler missing: $handler"
        return
    fi

    # Check that target=status handling exists
    if ! grep -qE 'target.*status|status.*target' "$handler"; then
        log_high "TYPE-005: add_comment handler has no target=status handling (Section 7.1 requirement 1/2)"
        failed=1
    fi

    # Check that existing comment update path exists (MUST update existing comment when ID available)
    if ! grep -qE 'updateComment|update.*comment|commentIdToReuse|comment_id.*reuse' "$handler"; then
        log_high "TYPE-005: add_comment handler lacks existing comment update path for status reuse (Section 7.1 requirement 1)"
        failed=1
    fi

    # Check that fallback to new comment creation exists (MUST create new when no ID available)
    if ! grep -qE 'no reusable status comment|creating a new comment|statusCommentId.*null|statusCommentId.*empty' "$handler"; then
        log_medium "TYPE-005: add_comment handler may lack fallback new-comment creation for target=status with no ID (Section 7.1 requirement 2)"
        failed=1
    fi

    # Check that discussion rejection is implemented (MUST reject target=status for discussions)
    if ! grep -qE 'discussion.*reject|only.*issue.*pull.request|issue.*pull.request.*only|not.*discussion' "$handler"; then
        log_high "TYPE-005: add_comment handler must reject target=status for discussion comments (Section 7.1 requirement 3)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-005: add_comment handler correctly implements status-comment reuse extension (Section 7.1 v1.21.0)"
    fi
}
check_add_comment_status_target

# TYPE-006: push_to_pull_request_branch base-branch Parameter (Section 7.3, v1.22.0)
echo "Running TYPE-006: push_to_pull_request_branch base-branch Parameter..."
check_push_to_pr_branch_base_branch() {
    local handler="actions/setup/js/push_to_pull_request_branch.cjs"
    local go_config="pkg/workflow/safeoutputs/push_to_pull_request_branch.go"
    local failed=0

    # Per spec Section 7.3 (v1.22.0): push_to_pull_request_branch MUST support a
    # base-branch configuration parameter. When omitted, the handler resolves the base
    # branch via: (1) explicit config, (2) runtime checkout manifest, (3) origin/HEAD,
    # (4) repository default branch via API.

    if [ ! -f "$handler" ]; then
        log_high "TYPE-006: push_to_pull_request_branch handler missing: $handler"
        return
    fi

    # Check that the handler reads a base_branch config value
    if ! grep -qE "base_branch|base-branch|baseBranch" "$handler"; then
        log_high "TYPE-006: push_to_pull_request_branch handler does not read base-branch config (Section 7.3 v1.22.0)"
        failed=1
    fi

    # Check that Go config struct has a BaseBranch field (spec requires explicit config support)
    if [ -f "$go_config" ]; then
        if ! grep -q "BaseBranch\|base-branch" "$go_config"; then
            log_high "TYPE-006: push_to_pull_request_branch Go config struct missing BaseBranch field (Section 7.3 v1.22.0)"
            failed=1
        fi
    else
        log_medium "TYPE-006: Go config file missing: $go_config — cannot verify BaseBranch field"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-006: push_to_pull_request_branch supports base-branch configuration parameter (Section 7.3 v1.22.0)"
    fi
}
check_push_to_pr_branch_base_branch

# TYPE-007: Hang-Safety for Handler Git Operations (Section 7.3, v1.22.0)
echo "Running TYPE-007: Hang-Safety for Handler Git Operations..."
check_git_hang_safety() {
    local git_helpers="actions/setup/js/git_helpers.cjs"
    local push_handler="actions/setup/js/push_to_pull_request_branch.cjs"
    local failed=0

    # Per spec Section 7.3 (v1.22.0): Base-branch resolution MUST NOT depend on
    # interactive credential prompts; git operations issued by the handler MUST run
    # with GIT_TERMINAL_PROMPT=0 and an enforced timeout so credential-less
    # environments fail fast rather than hanging.

    if [ ! -f "$git_helpers" ]; then
        log_high "TYPE-007: git_helpers.cjs missing — hang-safety cannot be verified: $git_helpers"
        return
    fi

    # Check GIT_TERMINAL_PROMPT=0 is set in the shared git helper
    if ! grep -qE 'GIT_TERMINAL_PROMPT.*"0"|GIT_TERMINAL_PROMPT.*=.*0' "$git_helpers"; then
        log_critical "TYPE-007: GIT_TERMINAL_PROMPT=0 not set in $git_helpers — interactive prompt hang risk (Section 7.3 v1.22.0)"
        failed=1
    fi

    # Check that an enforced timeout is present in the git helper (default 60 s per spec)
    if ! grep -qE "timeout|TIMEOUT" "$git_helpers"; then
        log_critical "TYPE-007: No enforced timeout found in $git_helpers — indefinite hang risk (Section 7.3 v1.22.0)"
        failed=1
    fi

    # Confirm push_to_pull_request_branch routes git operations through git_helpers
    if [ -f "$push_handler" ]; then
        if ! grep -q "git_helpers" "$push_handler"; then
            log_high "TYPE-007: push_to_pull_request_branch does not import git_helpers.cjs — hang-safety coverage uncertain (Section 7.3 v1.22.0)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-007: Git operations enforce GIT_TERMINAL_PROMPT=0 and timeout for hang-safety (Section 7.3 v1.22.0)"
    fi
}
check_git_hang_safety

# TYPE-008: create_check_run Handler Existence and Dual-Permission Profile (Section 7.3, v1.23.0)
echo "Running TYPE-008: create_check_run Handler and Dual-Permission Profile..."
check_create_check_run_handler() {
    local handler="actions/setup/js/create_check_run.cjs"
    local go_config="pkg/workflow/safeoutputs/create_check_run.go"
    local handler_registry="pkg/workflow/safeoutputs/safe_outputs_handler_registry_workflow.go"
    local failed=0

    # Per spec Section 7.3 (v1.23.0): create_check_run handler must exist
    if [ ! -f "$handler" ]; then
        log_high "TYPE-008: create_check_run handler missing: $handler"
        failed=1
    fi

    # Per spec Section 7.3: Go config struct must exist with Target field support
    if [ ! -f "$go_config" ]; then
        log_high "TYPE-008: create_check_run Go config file missing: $go_config"
        failed=1
    elif ! grep -q "Target" "$go_config"; then
        log_high "TYPE-008: create_check_run Go config missing Target field for PR targeting (Section 7.3 v1.23.0)"
        failed=1
    fi

    # Per spec Section 7.3 dual-permission profile: checks:write without target,
    # adds pull-requests:read when target is configured.
    if [ -f "$handler_registry" ]; then
        if ! grep -qF "NewChecksWrite()" "$handler_registry"; then
            log_critical "TYPE-008: create_check_run dual-permission profile missing checks:write base permission (Section 7.3 v1.23.0)"
            failed=1
        fi
        if ! grep -qF "NewChecksWritePRRead()" "$handler_registry"; then
            log_high "TYPE-008: create_check_run dual-permission profile missing pull-requests:read when target configured (Section 7.3 v1.23.0)"
            failed=1
        fi
        # Verify the target-conditional branch exists in the registry
        create_check_run_section=$(grep -A 15 'key: "create-check-run"' "$handler_registry" 2>/dev/null || true)
        if ! grep -q "Target" <<< "$create_check_run_section"; then
            log_high "TYPE-008: create_check_run permission builder does not branch on Target field (Section 7.3 v1.23.0)"
            failed=1
        fi
    else
        log_medium "TYPE-008: Handler registry file missing: $handler_registry — cannot verify dual-permission profile"
        failed=1
    fi

    # Per spec Section 7.3: SHA resolution must fall back to GITHUB_SHA / context.sha
    if [ -f "$handler" ]; then
        if ! grep -qE "GITHUB_SHA|context\.sha" "$handler"; then
            log_high "TYPE-008: create_check_run handler missing GITHUB_SHA / context.sha fallback for SHA resolution (Section 7.3 v1.23.0)"
            failed=1
        fi
    fi

    # Per spec Section 7.3: staged mode must skip the Checks API call
    if [ -f "$handler" ]; then
        if ! grep -q "isStaged\|isStagedMode\|staged" "$handler"; then
            log_high "TYPE-008: create_check_run handler missing staged mode handling (Section 7.3 v1.23.0)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-008: create_check_run handler exists with dual-permission profile and staged mode support (Section 7.3 v1.23.0)"
    fi
}
check_create_check_run_handler

# TYPE-009: add_comment discussions Permission Opt-In Default (Section 7.1, v1.24.0)
echo "Running TYPE-009: add_comment discussions Permission Opt-In Default..."
check_add_comment_discussions_optin() {
    local go_config="pkg/workflow/model/safe_outputs.go"
    local tools_json="actions/setup/js/safe_outputs_tools.json"
    local handler_registry="pkg/workflow/safeoutputs/safe_outputs_handler_registry_comments.go"
    local failed=0

    # Per spec Section 7.1 (v1.24.0): discussions:write permission is opt-in for add_comment.
    # Default (nil or false) must EXCLUDE discussions:write.

    # Check Go struct comment documents "Default (nil or false) excludes discussions:write"
    if [ -f "$go_config" ]; then
        if ! grep -qE "nil.*false.*excludes.*discussions|false.*excludes.*discussions:write|Default.*nil.*false.*excludes" "$go_config"; then
            log_high "TYPE-009: add_comment Go config does not document that default excludes discussions:write (Section 7.1 v1.24.0)"
            failed=1
        fi
    else
        log_high "TYPE-009: add_comment Go config missing: $go_config"
        failed=1
    fi

    # Check tool description discloses the opt-in requirement to the agent
    if [ -f "$tools_json" ]; then
        if ! grep -qiE "discussions.*opt.in|opt.in.*discussions|discussions.*false|not.*require.*discussions.*write|default.*not.*discussions" "$tools_json"; then
            log_medium "TYPE-009: Tool description in $tools_json may not disclose opt-in requirement for discussions:write (Section 7.1 v1.24.0)"
            failed=1
        fi
    else
        log_medium "TYPE-009: Tool definitions file missing: $tools_json"
        failed=1
    fi

    # Check permissions test confirms default excludes discussions (verifying behavioural test coverage)
    local perm_test="pkg/workflow/safe_outputs_permissions_test.go"
    if [ -f "$perm_test" ]; then
        if ! grep -qiE "default.*excludes.*discussions|excludes.*discussions.*default|add-comment.*default.*pull-requests.*discussions" "$perm_test"; then
            log_low "TYPE-009: No test case confirming default exclusion of discussions:write for add_comment (Section 7.1 v1.24.0)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-009: add_comment discussions:write is opt-in by default as required (Section 7.1 v1.24.0)"
    fi
}
check_add_comment_discussions_optin

# TYPE-010: Wildcard Target Requirements Validation (Section 7.0.1)
echo "Running TYPE-010: Wildcard Target Requirements Validation..."
check_wildcard_target_requirements() {
    local gateway_handler="actions/setup/js/safe_outputs_handlers.cjs"
    local tools_json="actions/setup/js/safe_outputs_tools.json"
    local failed=0

    # Per spec Section 7.0.1: When a safe-output type is configured with target: "*",
    # the MCP gateway MUST validate requests against x-safe-outputs-target-requirements["*"]
    # before recording or executing intent. If no anyOf field is present, the request
    # MUST be rejected with an MCP validation error.

    if [ ! -f "$gateway_handler" ]; then
        log_high "TYPE-010: MCP gateway handler missing: $gateway_handler"
        return
    fi

    # Check that validateWildcardTargetRequirement function is defined in the gateway
    if ! grep -q "validateWildcardTargetRequirement" "$gateway_handler"; then
        log_critical "TYPE-010: Gateway handler missing wildcard target requirements validation function (Section 7.0.1)"
        failed=1
    fi

    # Check that the validation error is returned early before recording the operation
    wildcard_validation_section=$(grep -A 3 "validateWildcardTargetRequirement" "$gateway_handler" 2>/dev/null || true)
    if ! grep -q "return wildcardTargetValidationError" <<< "$wildcard_validation_section"; then
        log_critical "TYPE-010: Wildcard target validation error is not returned early before recording (Section 7.0.1)"
        failed=1
    fi

    # Check that at least some tools declare x-safe-outputs-target-requirements in the tools JSON
    if [ -f "$tools_json" ]; then
        if ! grep -q '"x-safe-outputs-target-requirements"' "$tools_json"; then
            log_high "TYPE-010: No tools define x-safe-outputs-target-requirements in $tools_json (Section 7.0.1)"
            failed=1
        fi
    else
        log_high "TYPE-010: Tool definitions file missing: $tools_json"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-010: Wildcard target requirements validation is implemented and enforced before recording (Section 7.0.1)"
    fi
}
check_wildcard_target_requirements

# TYPE-011: close_entity allow-body Enforcement (Section 7.3)
echo "Running TYPE-011: close_entity allow-body Enforcement..."
check_close_entity_allow_body() {
    local helpers_file="actions/setup/js/close_entity_helpers.cjs"
    local go_tools_gen="pkg/workflow/safeoutputs/metadata.go"
    local failed=0

    # Per spec Section 7.3 (close_issue, close_discussion): When allow-body: false is configured:
    # 1. The handler MUST NOT post a closing comment; any body SHALL be discarded.
    # 2. The implementation MUST log a warning if a non-empty body value was discarded.
    # 3. The body field MUST be removed from the inputSchema required array at compile time.
    # 4. The tool description MUST be amended with the constraint "Closing comments are disabled".

    if [ ! -f "$helpers_file" ]; then
        log_high "TYPE-011: Close entity helpers file missing: $helpers_file"
        failed=1
    else
        # Check allow-body guard exists (requirement 1: handler MUST NOT post comment)
        if ! grep -qE "allow_body|allowBody" "$helpers_file"; then
            log_high "TYPE-011: Close entity helpers missing allow-body enforcement (Section 7.3 requirement 1)"
            failed=1
        fi

        # Check warning is logged when non-empty body is discarded (requirement 2: MUST log warning)
        if ! grep -qE "core\.warning.*allow-body|allow-body.*warning" "$helpers_file"; then
            log_high "TYPE-011: Close entity helpers missing warning log for discarded body (Section 7.3 requirement 2)"
            failed=1
        fi
    fi

    # Check compile-time removal of body from required array (requirement 3)
    if [ -f "$go_tools_gen" ]; then
        if ! grep -q "computeRequiredFieldRemovals" "$go_tools_gen"; then
            log_high "TYPE-011: Go tools generation missing computeRequiredFieldRemovals for allow-body: false (Section 7.3 requirement 3)"
            failed=1
        fi
    else
        log_medium "TYPE-011: Go tools generation file missing: $go_tools_gen"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-011: close_entity allow-body: false discards body with warning and removes field from schema (Section 7.3)"
    fi
}
check_close_entity_allow_body

# TYPE-012: Fork-Backed Pull Request Semantics (Section 7.1, v1.26.0)
echo "Running TYPE-012: Fork-Backed Pull Request Semantics..."
check_fork_backed_pr_semantics() {
    local pr_handler="actions/setup/js/create_pull_request.cjs"
    local push_handler="actions/setup/js/push_to_pull_request_branch.cjs"
    local compiler_job="pkg/workflow/compiler_safe_outputs_job.go"
    local failed=0

    # Per spec Section 7.1 v1.26.0:
    # 1. head-repo MUST be validated against the configured allowlist (same as target-repo).
    # 2. When head-repo differs from target-repo, the PR MUST use an owner-qualified head ref.
    # 3. Implicit reuse of arbitrary pre-existing fork branches MUST NOT occur.
    # 4. head-github-app takes precedence over head-github-token when both are configured.
    # 5. Successful executions MUST record head_repo in the safe-output summary and manifest.
    # 6. push_to_pull_request_branch follow-up is limited to PRs whose head repo matches head-repo.
    # 7. head_repo MUST be included whenever head-repo differs from target-repo, even when both
    #    share the same owner/organization (Section 7.1 v1.29.5).

    if [ ! -f "$pr_handler" ]; then
        log_high "TYPE-012: create_pull_request handler missing: $pr_handler"
        failed=1
    else
        # Check head-repo is resolved and validated against allowlist (requirement 1)
        if ! grep -qE "resolveAndValidateRepo.*head.repo|head.*repo.*allowedRepos|headRepo.*allowlist" "$pr_handler"; then
            log_high "TYPE-012: create_pull_request handler does not validate head-repo against allowlist (Section 7.1 v1.26.0 requirement 1)"
            failed=1
        fi

        # Check owner-qualified head ref is used when repos differ (requirement 2)
        # The pattern `owner:branch` is the owner-qualified form used by GitHub API
        if ! grep -qE "getPullRequestHeadRef|pushRepoParts\.owner.*branch|owner.*:.*branch" "$pr_handler"; then
            log_high "TYPE-012: create_pull_request handler missing owner-qualified head reference for fork-backed PRs (Section 7.1 v1.26.0 requirement 2)"
            failed=1
        fi

        # Check head_repo is recorded in summary/manifest (requirement 5)
        if ! grep -q "head_repo" "$pr_handler"; then
            log_high "TYPE-012: create_pull_request handler does not record head_repo in summary/manifest (Section 7.1 v1.26.0 requirement 5)"
            failed=1
        fi

        # Check head_repo is gated on full repo identity, not owner alone, so that
        # same-organization forks (differing repo, same owner) still send head_repo (requirement 7)
        if ! grep -qE "pushRepo\.toLowerCase\(\)\s*===\s*itemRepo\.toLowerCase\(\)" "$pr_handler"; then
            log_high "TYPE-012: create_pull_request handler does not compare full repo identity before omitting head_repo, risking same-organization fork failures (Section 7.1 v1.29.5 requirement 7)"
            failed=1
        fi
    fi

    # Check push_to_pull_request_branch restricts to configured head-repo (requirement 6)
    if [ -f "$push_handler" ]; then
        if ! grep -qE "head.repo|headRepo|head_repo" "$push_handler"; then
            log_high "TYPE-012: push_to_pull_request_branch handler does not enforce head-repo restriction (Section 7.1 v1.26.0 requirement 6)"
            failed=1
        fi

        # Check head_repo params are gated on full repo identity, not owner alone, so that
        # same-organization forks (differing repo, same owner) still send head_repo (requirement 7)
        if ! grep -qE "pushRepo\.toLowerCase\(\)\s*===\s*itemRepo\.toLowerCase\(\)" "$push_handler"; then
            log_high "TYPE-012: push_to_pull_request_branch handler does not compare full repo identity before omitting head_repo, risking same-organization fork failures (Section 7.1 v1.29.5 requirement 7)"
            failed=1
        fi
    else
        log_medium "TYPE-012: push_to_pull_request_branch handler missing: $push_handler"
        failed=1
    fi

    # Check head-github-app precedence over head-github-token is implemented (requirement 4)
    # The implementation spans the job builder, its condition/token helpers, and the
    # handler registry, so search all of them rather than only the job builder file.
    local compiler_head_app_files=(
        "$compiler_job"
        "pkg/workflow/compiler_safe_outputs_job_conditions.go"
        "pkg/workflow/safeoutputs/safe_outputs_handler_registry_pull_requests.go"
    )
    if [ -f "$compiler_job" ]; then
        if ! grep -qE "HeadGitHubApp|head.github.app|headGithubApp" "${compiler_head_app_files[@]}" 2>/dev/null; then
            log_high "TYPE-012: Compiler missing head-github-app support for fork credential precedence (Section 7.1 v1.26.0 requirement 4)"
            failed=1
        fi
    else
        log_medium "TYPE-012: Compiler job file missing: $compiler_job"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-012: Fork-backed PR semantics implemented: allowlist, owner-qualified refs, head_repo provenance (including same-organization forks), and head-github-app precedence (Section 7.1 v1.29.5)"
    fi
}
check_fork_backed_pr_semantics

# TYPE-013: approve_workflow_run Handler Semantics (Section 7.3, v1.28.4)
echo "Running TYPE-013: approve_workflow_run Handler Semantics..."
check_approve_workflow_run_semantics() {
    local handler="actions/setup/js/approve_workflow_run.cjs"
    local manager="actions/setup/js/safe_output_handler_manager.cjs"
    local failed=0

    # Per spec Section 7.3 (approve_workflow_run, v1.28.4):
    # 1. run_id MUST be validated as a positive safe integer.
    # 2. Staged mode MUST preview without reading GitHub state or consuming max limit.
    # 3. Eligibility requires event=pull_request, non-empty pull_requests, status=waiting.
    # 4. Workflow filename MUST match an allowed-workflows pattern (yml/yaml equivalence).
    # 5. Every associated pull request MUST be the triggering PR or explicitly allowed.
    # 6. pull_request_target events and unapproved fork pull requests MUST be rejected.
    # 7. Protected files on associated pull requests MUST block approval.
    # 8. Live approvals MUST require an explicit external github-token or GitHub App token.
    # 9. Handler MUST be classified as an Abort type for warn-mode threat-detection failures.

    if [ ! -f "$handler" ]; then
        log_high "TYPE-013: approve_workflow_run handler missing: $handler"
        failed=1
    else
        if ! grep -qE "parsePositiveInt" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not validate run_id as a positive integer (Section 7.3 requirement 1)"
            failed=1
        fi

        if ! grep -qE "isStagedMode|isStaged" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler missing staged-mode preview support (Section 7.3 requirement 2)"
            failed=1
        fi

        if ! grep -qE "run\.event\s*!==\s*[\"']pull_request[\"']" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not verify event is pull_request (Section 7.3 requirement 3)"
            failed=1
        fi

        if ! grep -qE "isAwaitingApproval|APPROVABLE_RUN_STATUSES|run\.status\s*!==\s*[\"']waiting[\"']" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not verify run status is waiting (Section 7.3 requirement 3)"
            failed=1
        fi

        if ! grep -qE "isAllowedWorkflow|allowed_workflows" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not validate allowed-workflows (Section 7.3 requirement 4)"
            failed=1
        fi

        if ! grep -qE "\.replace\(/\\\\\.yaml\\\$/i" "$handler"; then
            log_medium "TYPE-013: approve_workflow_run handler may not normalize .yml/.yaml equivalence (Section 7.3 requirement 4)"
            failed=1
        fi

        if ! grep -qE "allowed_pull_requests|allowedPullRequests|currentPullRequest" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not authorize pull requests against triggering/allowed set (Section 7.3 requirement 5)"
            failed=1
        fi

        if ! grep -qE "pull_request_target" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not reject pull_request_target events (Section 7.3 requirement 6)"
            failed=1
        fi

        if ! grep -qE "isHeadRepoAllowed|allowed_repos|allowedRepos|isForkPullRequest|config\.fork" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not reject fork pull requests unless allowed via allowed-repos (Section 7.3 requirement 6)"
            failed=1
        fi

        if ! grep -qE "checkFileProtectionPostApply|getModifiedPullRequestFiles" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not check protected files before approval (Section 7.3 requirement 7)"
            failed=1
        fi

        if ! grep -qE "github-token.*requires an external|requires an external github-token" "$handler"; then
            log_high "TYPE-013: approve_workflow_run handler does not require an explicit external github-token/App token (Section 7.3 requirement 8)"
            failed=1
        fi
    fi

    if [ -f "$manager" ]; then
        if ! grep -qE "THREAT_WARNING_ABORT_TYPES" "$manager" || ! sed -n '/THREAT_WARNING_ABORT_TYPES = new Set(\[/,/\]);/p' "$manager" | grep -q "approve_workflow_run"; then
            log_high "TYPE-013: approve_workflow_run is not classified as an Abort type for warn-mode threat detection (Section 7.3 requirement 9)"
            failed=1
        fi
    else
        log_medium "TYPE-013: Safe output handler manager missing: $manager"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-013: approve_workflow_run implements run-id validation, staged preview, eligibility, workflow/PR authorization, fork rejection, protected-file checks, explicit credentials, and Abort classification (Section 7.3 v1.28.4)"
    fi
}
check_approve_workflow_run_semantics

# SEC-008: Mention Resolution Credential Confinement (Section 3.1 AR1, Section 9 T5)
# Mention/team allowlist resolution MUST be deferred to the trusted safe_outputs job.
# Ingestion MUST NOT perform privileged mention lookups or receive mention credentials.
# The mention lookup token MUST come only from mentions.github-app, then
# mentions.github-token, then github.token; app permissions MUST be read-only.
echo "Running SEC-008: Mention Resolution Credential Confinement..."
check_mention_credential_confinement() {
    local ingestion="actions/setup/js/collect_ndjson_output.cjs"
    local resolver="actions/setup/js/resolve_mentions_from_payload.cjs"
    local steps_go="pkg/workflow/compiler_safe_outputs_steps.go"
    local perms_go="pkg/workflow/safe_outputs_permissions.go"
    local validation_go="pkg/workflow/github_app_permissions_validation.go"
    local failed=0

    if [ ! -f "$ingestion" ]; then
        log_high "SEC-008: Safe-output ingestion script missing: $ingestion"
        failed=1
    else
        if ! grep -qE "deferMentions" "$ingestion"; then
            log_high "SEC-008: Ingestion does not defer mention filtering to the trusted safe_outputs job (Section 9 T5)"
            failed=1
        fi
        if grep -qE "resolve_mentions(_from_payload)?\.cjs|resolveAllowedMentions|GH_AW_MENTIONS_GITHUB_TOKEN" "$ingestion"; then
            log_critical "SEC-008: Ingestion performs privileged mention lookups or references mention credentials (Section 3.1 AR1)"
            failed=1
        fi
    fi

    if [ ! -f "$resolver" ]; then
        log_high "SEC-008: Trusted mention resolver missing: $resolver"
        failed=1
    elif ! grep -qE "GH_AW_MENTIONS_GITHUB_TOKEN" "$resolver"; then
        log_high "SEC-008: Mention resolver does not use the dedicated mention-resolution token (Section 9 T5)"
        failed=1
    fi

    if [ ! -f "$steps_go" ]; then
        log_high "SEC-008: Safe outputs step compiler missing: $steps_go"
        failed=1
    else
        if ! grep -qE "GH_AW_MENTIONS_GITHUB_TOKEN" "$steps_go" || ! grep -qE "func safeOutputMentionsGitHubToken" "$steps_go"; then
            log_high "SEC-008: Compiler does not emit a dedicated mention-resolution token in the safe_outputs job (Section 9 T5)"
            failed=1
        fi
        # Token precedence: mentions.github-app -> mentions.github-token -> github.token (no safe-outputs.github-token inheritance)
        local token_fn
        token_fn=$(sed -n '/^func safeOutputMentionsGitHubToken/,/^}/p' "$steps_go")
        if ! echo "$token_fn" | grep -q "safe-outputs-mentions-app-token" || ! echo "$token_fn" | grep -q "mentions.GitHubToken" || ! echo "$token_fn" | grep -q "github.token"; then
            log_high "SEC-008: Mention token precedence (mentions.github-app → mentions.github-token → github.token) not implemented (Section 9 T5)"
            failed=1
        fi
        if echo "$token_fn" | grep -qE "SafeOutputs\.GitHubToken|SafeOutputs\.GitHubApp|GH_AW_GITHUB_TOKEN"; then
            log_critical "SEC-008: Mention token inherits safe-outputs write credentials (Section 9 T5)"
            failed=1
        fi
    fi

    if [ ! -f "$perms_go" ] || ! grep -qE "func buildMentionResolutionPermissions" "$perms_go"; then
        log_medium "SEC-008: Mention-resolution GitHub App permission builder not found (issues: read / members: read) (Section 9 T5)"
        failed=1
    fi

    if [ ! -f "$validation_go" ] || ! grep -qE "func validateMentionGitHubAppPermissionsReadOnly" "$validation_go"; then
        log_high "SEC-008: Compiler does not reject non-read mention GitHub App permission overrides (Section 9 T5)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-008: Mention resolution is deferred to safe_outputs with confined, read-only credentials (Section 3.1 AR1, Section 9 T5)"
    fi
}
check_mention_credential_confinement

# SEC-009: Work-Queue Claim Adapter Repository Authorization (Section 3.x cross-repository rules)
# Declared Claim adapters MUST specify a fixed literal target-repo validated by
# validateClaimAdapter (actions/setup/js/work_queue_adapters.cjs); every selected
# repository MUST pass Claim authorization (x.assertAuthorized, and assertClaimAuthorized
# in work_queue_client.cjs) before effects execute; rejection carries E004 with
# work_queue_effect_scope_denied (assertEffectScope in work_queue_claim.cjs).
echo "Running SEC-009: Work-Queue Claim Adapter Repository Authorization..."
check_claim_adapter_authorization() {
    local adapters="actions/setup/js/work_queue_adapters.cjs"
    local authorize="actions/setup/js/work_queue_claim.cjs"
    local client="actions/setup/js/work_queue_client.cjs"
    local failed=0

    if [ ! -f "$adapters" ]; then
        log_high "SEC-009: Claim adapter module missing: $adapters"
        failed=1
    else
        if ! grep -qE "target-repo" "$adapters" || ! grep -qE "fixed repository scope" "$adapters"; then
            log_high "SEC-009: Claim adapters do not require a fixed literal target-repo"
            failed=1
        fi
        if ! grep -qE "assertAuthorized\(" "$adapters"; then
            log_high "SEC-009: Claim adapters do not authorize selected repositories before effects execute"
            failed=1
        fi
    fi

    if [ ! -f "$authorize" ]; then
        log_high "SEC-009: Claim authorization module missing: $authorize"
        failed=1
    elif ! grep -qE "E004.*work_queue_effect_scope_denied" "$authorize"; then
        log_high "SEC-009: Repository allowlist rejection does not carry E004 with work_queue_effect_scope_denied"
        failed=1
    fi

    if [ ! -f "$client" ]; then
        log_high "SEC-009: Claim client module missing: $client"
        failed=1
    elif ! grep -qE "async function assertClaimAuthorized\(" "$client"; then
        log_high "SEC-009: Claim client does not authorize selected repositories via assertClaimAuthorized"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-009: Claim adapters use fixed target-repo scopes authorized via assertClaimAuthorized with E004 rejection"
    fi
}
check_claim_adapter_authorization

# TYPE-014: Protected-File Exact-Path Exclusions (Section 7 Protected-File Exclusions)
# Exclude entries beginning with "/" MUST match only the exact repository-relative path;
# exclusions MUST apply to both patch-time and post-apply checks; patch paths MUST be
# decoded from Git C-style quoting; allowed-files MUST be evaluated independently.
echo "Running TYPE-014: Protected-File Exact-Path Exclusions..."
check_protected_file_exact_path_exclusions() {
    local helpers="actions/setup/js/manifest_file_helpers.cjs"
    local patch_paths="actions/setup/js/patch_path_helpers.cjs"
    local config_go="pkg/workflow/safeoutputs/runtime.go"
    local failed=0

    if [ ! -f "$config_go" ] || ! grep -qE "func splitProtectedFilesExcludes" "$config_go" || ! sed -n '/^func splitProtectedFilesExcludes/,/^}/p' "$config_go" | grep -qE 'CutPrefix\(exclude, "/"\)'; then
        log_high "TYPE-014: Compiler does not split leading-slash exact-path exclusions from basename/prefix exclusions"
        failed=1
    fi

    if [ ! -f "$helpers" ]; then
        log_high "TYPE-014: File protection helpers missing: $helpers"
        failed=1
    else
        local pre post
        pre=$(sed -n '/^function checkFileProtection(/,/^}/p' "$helpers")
        post=$(sed -n '/^function checkFileProtectionPostApply(/,/^}/p' "$helpers")
        if ! echo "$pre" | grep -q "protected_files_path_exclude"; then
            log_high "TYPE-014: Patch-time protected-file check does not apply exact-path exclusions"
            failed=1
        fi
        if ! echo "$post" | grep -q "protected_files_path_exclude"; then
            log_high "TYPE-014: Post-apply protected-file check does not apply exact-path exclusions"
            failed=1
        fi
        # allowed-files must be evaluated before (independently of) protected-file exclusions
        for fn_body in "$pre" "$post"; do
            local allow_line excl_line
            allow_line=$(echo "$fn_body" | grep -n "allowed_files" | head -1 | cut -d: -f1 || true)
            excl_line=$(echo "$fn_body" | grep -n "protected_files_path_exclude" | head -1 | cut -d: -f1 || true)
            if [ -z "$allow_line" ] || { [ -n "$excl_line" ] && [ "$allow_line" -gt "$excl_line" ]; }; then
                log_high "TYPE-014: allowed-files is not evaluated independently of protected-file exclusions"
                failed=1
                break
            fi
        done
        if ! grep -qE "require\(\"\./patch_path_helpers\.cjs\"\)" "$helpers"; then
            log_high "TYPE-014: File protection helpers do not normalize patch paths via patch_path_helpers.cjs"
            failed=1
        fi
    fi

    if [ ! -f "$patch_paths" ] || ! grep -qE "function decodeGitQuotedPath" "$patch_paths"; then
        log_high "TYPE-014: Git C-style quoted path decoding (including octal escapes) not implemented"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-014: Protected-file exact-path exclusions apply at patch-time and post-apply with independent allowed-files checks"
    fi
}
check_protected_file_exact_path_exclusions

# TYPE-015: resolve_pull_request_review_thread Operational Semantics (Section 7.3)
# Node lookup MUST verify PullRequestReviewThread/PullRequestReviewComment; target, repo
# allowlist, and label/title filters MUST be enforced before mutation; staged mode MUST NOT
# call resolveReviewThread; comment-ID lookup MUST paginate; integration-permission
# failures MUST be reported as skipped with github-token guidance.
echo "Running TYPE-015: resolve_pull_request_review_thread Operational Semantics..."
check_resolve_review_thread_semantics() {
    local handler="actions/setup/js/resolve_pr_review_thread.cjs"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-015: resolve_pull_request_review_thread handler missing: $handler"
        return
    fi

    if ! grep -q "PullRequestReviewThread" "$handler" || ! grep -q "PullRequestReviewComment" "$handler" || ! grep -qE "__typename !== \"PullRequestReviewThread\"" "$handler"; then
        log_high "TYPE-015: Handler does not verify thread_id node type (Operational Semantics 1)"
        failed=1
    fi

    if ! grep -qE "hasNextPage" "$handler" || ! grep -qE "endCursor" "$handler"; then
        log_high "TYPE-015: Comment-ID lookup does not follow GraphQL pagination cursors (Operational Semantics 4)"
        failed=1
    fi

    local mutation_line staged_line repo_line filter_line
    mutation_line=$(grep -n "await resolveReviewThreadAPI(" "$handler" | head -1 | cut -d: -f1 || true)
    staged_line=$(grep -nE "if \(isStaged\)" "$handler" | head -1 | cut -d: -f1 || true)
    repo_line=$(grep -nE "validateTargetRepo\(threadRepo" "$handler" | head -1 | cut -d: -f1 || true)
    filter_line=$(grep -nE "await checkRequiredFilter\(" "$handler" | head -1 | cut -d: -f1 || true)

    if [ -z "$mutation_line" ]; then
        log_high "TYPE-015: Handler does not call the resolveReviewThread mutation (Operational Semantics 3)"
        failed=1
    else
        if [ -z "$repo_line" ] || [ "$repo_line" -gt "$mutation_line" ]; then
            log_high "TYPE-015: Repository allowlist is not enforced on the resolved thread's repository before mutation (Operational Semantics 2)"
            failed=1
        fi
        if [ -z "$filter_line" ] || [ "$filter_line" -gt "$mutation_line" ]; then
            log_high "TYPE-015: required-labels/required-title-prefix filters are not enforced before mutation (Operational Semantics 2)"
            failed=1
        fi
        if [ -z "$staged_line" ] || [ "$staged_line" -gt "$mutation_line" ]; then
            log_high "TYPE-015: Staged mode does not preview before calling resolveReviewThread (Operational Semantics 3)"
            failed=1
        fi
    fi

    if ! grep -q "Resource not accessible by integration" "$handler" || ! grep -qE "resolve-pull-request-review-thread\.github-token" "$handler"; then
        log_medium "TYPE-015: Integration permission failures are not reported as skipped with github-token guidance (Operational Semantics 5)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-015: resolve_pull_request_review_thread verifies node type, enforces target/filters before mutation, paginates comment lookup, and handles staged/permission cases"
    fi
}
check_resolve_review_thread_semantics

# TYPE-016: add_comment Configurable Link Limit (Section 7.1 Enforced Constraints, Section 8.3 MCE5, v1.29.9)
# safe-outputs.add-comment.max-links accepts a positive integer (default 50), counts URL
# occurrences in agent content only (generated footer/metadata links excluded), and MUST be
# enforced at both tool invocation (MCP server) and posting time (handler) with E008.
echo "Running TYPE-016: add_comment Configurable Link Limit..."
check_add_comment_max_links() {
    local handler="actions/setup/js/add_comment.cjs"
    local mcp_handlers="actions/setup/js/safe_outputs_handlers.cjs"
    local helpers="actions/setup/js/comment_limit_helpers.cjs"
    local schema="pkg/parser/schemas/main_workflow_schema.json"
    local failed=0

    if [ ! -f "$helpers" ] \
        || ! grep -qE "function enforceCommentLimits\(body, \{[^}]*maxLinks = MAX_LINKS" "$helpers" \
        || ! grep -qE "function enforceCommentLimits\(body, \{[^}]*linkBody = body" "$helpers" \
        || ! grep -qE "function enforceCommentLimits\(body, \{[^}]*maxLength = MAX_COMMENT_LENGTH" "$helpers"; then
        log_high "TYPE-016: enforceCommentLimits does not accept a configurable maxLinks and agent-only linkBody (generated links must be excluded)"
        failed=1
    elif ! grep -qE "E008: Comment contains .* links, maximum is \\\$\{maxLinks\}" "$helpers"; then
        log_medium "TYPE-016: E008 link-limit error does not report the configured max-links value"
        failed=1
    fi

    if [ ! -f "$handler" ] || ! grep -qE "enforceCommentLimits\(processedBody, \{ maxLinks, linkBody \}\)" "$handler"; then
        log_high "TYPE-016: add_comment handler does not enforce max-links at posting time against agent content only"
        failed=1
    fi

    if [ ! -f "$mcp_handlers" ] || ! grep -qE "enforceCommentLimits\(body, \{ maxLinks: addCommentConfig\.max_links" "$mcp_handlers"; then
        log_high "TYPE-016: MCP server does not enforce configured max-links at tool invocation (Section 8.3 MCE4)"
        failed=1
    fi

    if [ ! -f "$schema" ] || ! python3 - "$schema" <<'PYEOF' > /dev/null 2>&1
import json, sys
s = json.load(open(sys.argv[1]))
v = s["properties"]["safe-outputs"]["properties"]["add-comment"]
alts = [v] + v.get("oneOf", []) + v.get("anyOf", [])
ml = next((a["properties"]["max-links"] for a in alts if "max-links" in a.get("properties", {})), None)
sys.exit(0 if ml and ml.get("type") == "integer" and ml.get("minimum") == 1 else 1)
PYEOF
    then
        log_medium "TYPE-016: Schema does not define safe-outputs.add-comment.max-links as a positive integer"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-016: add_comment max-links is configurable, excludes generated links, and is enforced at invocation and posting time"
    fi
}
check_add_comment_max_links

# TYPE-017: add_comment replace-older-comments (Section 7.1 Operational Semantics 8, v1.29.9)
# replace-older-comments MUST NOT be combined with hide-older-comments; matching is limited
# to comments by the authenticated identity (bot-only fallback) carrying the caller workflow
# marker; discussions are excluded; staged mode MUST NOT perform the lookup or update.
echo "Running TYPE-017: add_comment replace-older-comments..."
check_add_comment_replace_older() {
    local handler="actions/setup/js/add_comment.cjs"
    local schema="pkg/parser/schemas/main_workflow_schema.json"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-017: add_comment handler missing: $handler"
        return
    fi

    if ! grep -qE "replace-older-comments cannot be combined with hide-older-comments" "$handler"; then
        log_high "TYPE-017: Handler does not reject replace-older-comments combined with hide-older-comments"
        failed=1
    fi
    if ! grep -qE 'required": \["hide-older-comments", "replace-older-comments"\]' "$schema" 2>/dev/null; then
        log_medium "TYPE-017: Schema does not forbid combining hide-older-comments and replace-older-comments"
        failed=1
    fi

    if ! grep -qE 'comment\.user\.login === authenticatedLogin : comment\.user\.type === "Bot"' "$handler"; then
        log_high "TYPE-017: Replacement candidates are not restricted to the authenticated identity (bot-only fallback)"
        failed=1
    fi

    if ! grep -qE "replaceOlderCommentsEnabled && .*!isDiscussion && \(callerWorkflowId \|\| workflowId\)" "$handler"; then
        log_high "TYPE-017: Replacement is not limited to issue/PR comments with a caller/workflow ID marker"
        failed=1
    fi

    local staged_line replace_line
    staged_line=$(grep -nE "^\s*if \(isStaged\)" "$handler" | head -1 | cut -d: -f1 || true)
    replace_line=$(grep -nE "if \(replaceOlderCommentsEnabled" "$handler" | head -1 | cut -d: -f1 || true)
    if [ -z "$staged_line" ] || [ -z "$replace_line" ] || [ "$staged_line" -gt "$replace_line" ]; then
        log_high "TYPE-017: Staged mode does not return before the replace-older-comments lookup/update"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-017: replace-older-comments is exclusive with hide-older-comments, identity/marker scoped, and skipped in staged mode"
    fi
}
check_add_comment_replace_older

# SCD-001: Signed Commit Delivery (Section 7.3 Signed Commit Delivery Requirements SCD-001..003, v1.29.9)
# Stale-commit rebases MUST keep HEAD attached to the named delivery branch (no explicit
# "HEAD" branch argument), and allowGitPushFallback: false MUST refuse unsigned pushes.
echo "Running SCD-001: Signed Commit Delivery..."
check_signed_commit_delivery() {
    local helper="actions/setup/js/push_signed_commits.cjs"
    local failed=0

    if [ ! -f "$helper" ]; then
        log_high "SCD-001: Signed delivery helper missing: $helper"
        return
    fi

    local rebase_lines
    rebase_lines=$(grep -E '\["rebase", "--onto"' "$helper" || true)
    if [ -z "$rebase_lines" ]; then
        log_medium "SCD-001: Could not locate stale-commit rebase in $helper"
        failed=1
    elif echo "$rebase_lines" | grep -qE '"HEAD"\]'; then
        log_high "SCD-001: Rebase passes an explicit HEAD argument, detaching HEAD and leaving the named branch stale"
        failed=1
    fi

    if ! grep -qE "allowGitPushFallback = true" "$helper" || [ "$(grep -cE 'if \(allowGitPushFallback === false( \|\||\))' "$helper" || true)" -lt 1 ]; then
        log_high "SCD-003: allowGitPushFallback: false is not honored to refuse unsigned git-push fallback"
        failed=1
    fi

    if [ ! -f "actions/setup/js/push_signed_commits.test.cjs" ]; then
        log_medium "SCD-001: Real-git conformance evidence (push_signed_commits.test.cjs) missing"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SCD-001: Signed delivery rebases keep HEAD attached and honor allowGitPushFallback: false"
    fi
}
check_signed_commit_delivery

# PTI-001: Patch and Bundle Transport Integrity (Section 7.3 PTI-001..007, v1.29.12)
# Both PR handlers MUST resolve qualified transport paths, capture bytes with sha256 digest and
# dev/inode identity via nonblocking no-follow opens, consume private read-only snapshots,
# classify failures as ERR_TRANSPORT_INTEGRITY, reject that code before custom retry
# classifiers, and dispose snapshots.
echo "Running PTI-001: Patch and Bundle Transport Integrity..."
check_transport_integrity() {
    local ti="actions/setup/js/transport_integrity.cjs"
    local resolver="actions/setup/js/resolve_transport_paths.cjs"
    local recovery="actions/setup/js/error_recovery.cjs"
    local failed=0

    if [ ! -f "$ti" ] || [ ! -f "$resolver" ]; then
        log_critical "PTI-001: Transport integrity modules missing ($ti, $resolver)"
        return
    fi

    local h
    for h in actions/setup/js/create_pull_request.cjs actions/setup/js/push_to_pull_request_branch.cjs; do
        if ! grep -q 'require("./transport_integrity.cjs")' "$h" 2>/dev/null || ! grep -q 'require("./resolve_transport_paths.cjs")' "$h" 2>/dev/null; then
            log_critical "PTI-001: $h does not use transport integrity guard and trusted path resolution"
            failed=1
        fi
    done

    if ! grep -qE "O_NOFOLLOW" "$ti" || ! grep -qE "O_NONBLOCK" "$ti"; then
        log_high "PTI-001: Captures do not use nonblocking, no-follow opens (symlinks/FIFOs)"
        failed=1
    fi
    if ! grep -qE 'createHash\("sha256"\)' "$ti" || ! grep -qE "stat\.ino !== identity\.ino" "$ti"; then
        log_high "PTI-001: Captures do not bind content digest and device/inode identity"
        failed=1
    fi
    if ! grep -qE "isFile\(\)" "$ti"; then
        log_high "PTI-001: Nonregular transport artifacts are not rejected"
        failed=1
    fi

    if ! grep -qE "mkdtempSync" "$ti" || ! grep -qE "mode: 0o400" "$ti"; then
        log_high "PTI-002: Git does not consume private read-only snapshots"
        failed=1
    fi

    if ! grep -qE 'this\.code = "ERR_TRANSPORT_INTEGRITY"' "$ti"; then
        log_high "PTI-007: Integrity errors do not expose stable ERR_TRANSPORT_INTEGRITY classification"
        failed=1
    fi

    # Allow the deadline guard, but keep integrity first and both guards short-circuiting.
    local retry_guard='if \(error\?\.code === "ERR_TRANSPORT_INTEGRITY" \|\| (\(fullConfig\.deadline !== undefined && now\(\) >= fullConfig\.deadline\) \|\| )?!fullConfig\.shouldRetry\(error\)\) \{'
    if [ ! -f "$recovery" ] || ! grep -qE "$retry_guard" "$recovery"; then
        log_high "PTI-005: Retry loop does not reject integrity failures before invoking custom retry classifiers"
        failed=1
    fi

    if ! grep -qE "function dispose\(\)" "$ti" || ! grep -qE "rmSync\(directory" "$ti"; then
        log_high "PTI-006: Private snapshots are not disposed"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "PTI-001: Patch/bundle transport binds captured bytes, uses private snapshots, and fails permanently on integrity errors"
    fi
}
check_transport_integrity

# RCR-001: Runtime Repository-List Checkouts (Section 9.6.1 RCR8-RCR12, v1.29.10-1.29.12)
# Only literal multi: true enables list expansion; single-mode selectors MUST resolve to one
# repository; max-repos defaults to 10 and fails in full; private/internal targets require
# allow-private-repos: true; runtime lists MUST NOT fetch LFS or submodules.
echo "Running RCR-001: Runtime Repository-List Checkouts..."
check_runtime_repository_checkouts() {
    local parser="pkg/workflow/feature/checkout/checkout.go"
    local runtime="actions/setup/js/checkout_dynamic.cjs"
    local failed=0

    if [ ! -f "$parser" ] || ! grep -qE "checkout\.multi must be a literal boolean" "$parser"; then
        log_high "RCR-001: Compiler does not require checkout.multi to be a literal boolean (RCR8)"
        failed=1
    fi
    if [ -f "$parser" ] && ! grep -qE "must select a single repository unless checkout\.multi is true" "$parser"; then
        log_high "RCR-001: Single-mode repository selectors are not restricted to one repository (RCR8)"
        failed=1
    fi

    if [ ! -f "$runtime" ]; then
        log_high "RCR-001: Runtime checkout preparation missing: $runtime"
        return
    fi
    if ! grep -qE 'GH_AW_DYNAMIC_MAX_REPOS \?\? "10"' "$runtime" || ! grep -qE "exceeding checkout\.max-repos" "$runtime"; then
        log_high "RCR-001: max-repos (default 10) is not enforced before checkout (RCR9)"
        failed=1
    fi
    if ! grep -qE "requires checkout\.allow-private-repos: true" "$runtime" || ! grep -qE "allow-private-repos must be a literal boolean" "$runtime"; then
        log_critical "RCR-001: Private/internal runtime targets are not default-denied behind literal allow-private-repos (RCR9)"
        failed=1
    fi
    if ! grep -qE "isPublic && \(data\.private \|\| data\.visibility !== \"public\"\)" "$runtime"; then
        log_critical "RCR-001: Public hosting repositories are not prevented from checking out private/internal targets (RCR9)"
        failed=1
    fi
    if ! grep -qE "submodules: false" "$runtime" || ! grep -qE "lfs: false" "$runtime" || ! grep -qE '"--no-recurse-submodules"' "$runtime"; then
        log_high "RCR-001: Runtime lists do not hardcode lfs/submodules false and --no-recurse-submodules (RCR12)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "RCR-001: Runtime repository-list checkouts enforce explicit multi mode, bounded preflight, private opt-in, and no secondary fetches"
    fi
}
check_runtime_repository_checkouts

# BGO-001: Bundle Git Operations and Validation Baselines (Section 7.3 BGO-001..008, v1.29.13)
# Bundle inspection MUST be offline (GIT_ALLOW_PROTOCOL="" + GIT_NO_LAZY_FETCH=1);
# allow-full-history-fetch MUST be a literal boolean defaulting to false per handler and gate
# prerequisite recovery with a no-byte-limit warning; allow-merged-base-baseline MUST be a
# literal opt-in; optional discovery MUST be bounded (5s, 1 MiB, 100(+1) records, 4 REST calls,
# retries disabled).
echo "Running BGO-001: Bundle Git Operations and Validation Baselines..."
check_bundle_git_operations() {
    local helpers="actions/setup/js/git_helpers.cjs"
    local push="actions/setup/js/push_to_pull_request_branch.cjs"
    local create="actions/setup/js/create_pull_request.cjs"
    local schema="pkg/parser/schemas/main_workflow_schema.json"
    local failed=0

    if [ ! -f "$helpers" ] || ! grep -qE 'GIT_ALLOW_PROTOCOL: "", GIT_NO_LAZY_FETCH: "1"' "$helpers"; then
        log_critical "BGO-001: Bundle inspection does not deny all Git transports (GIT_ALLOW_PROTOCOL=\"\" and GIT_NO_LAZY_FETCH=1)"
        failed=1
    fi

    if [ -f "$helpers" ]; then
        if ! grep -qE "if \(allowFullHistoryFetch !== true\) throw" "$helpers"; then
            log_critical "BGO-002: Bundle prerequisite recovery is not gated on literal allow-full-history-fetch: true"
            failed=1
        fi
        if ! grep -qE "without a byte limit" "$helpers"; then
            log_medium "BGO-002: Opted-in recovery does not warn that downloads have no byte limit"
            failed=1
        fi
    fi

    if ! grep -qE "config\.allow_full_history_fetch === true" "$create" 2>/dev/null || ! grep -qE "allowFullHistoryFetch: config\.allow_full_history_fetch === true" "$push" 2>/dev/null; then
        log_high "BGO-002: Handlers do not scope allow-full-history-fetch to their own trusted configuration"
        failed=1
    fi

    if [ ! -f "$schema" ] || ! python3 - "$schema" <<'PYEOF' > /dev/null 2>&1
import json, sys
s = json.load(open(sys.argv[1]))
so = s["properties"]["safe-outputs"]["properties"]
for key in ("create-pull-request", "push-to-pull-request-branch"):
    v = so[key]
    alts = [v] + v.get("oneOf", []) + v.get("anyOf", [])
    p = next((a["properties"]["allow-full-history-fetch"] for a in alts if "allow-full-history-fetch" in a.get("properties", {})), None)
    if not p or p.get("type") != "boolean" or p.get("default") is not False:
        sys.exit(1)
PYEOF
    then
        log_high "BGO-002: Schema does not define allow-full-history-fetch as a boolean defaulting to false for both PR handlers"
        failed=1
    fi

    if [ ! -f "$push" ]; then
        log_high "BGO-004: push_to_pull_request_branch handler missing: $push"
        return
    fi
    if ! grep -qE "allowMergedBaseBaseline = config\.allow_merged_base_baseline === true" "$push"; then
        log_high "BGO-004: Older-ancestor baseline discovery is not disabled by default behind literal allow-merged-base-baseline: true"
        failed=1
    fi
    if ! grep -qE "MAX_BUNDLE_PARENT_COMPARISONS = 4;" "$push" || ! grep -qE "MAX_BUNDLE_HISTORY_COMMITS = 100;" "$push" || ! grep -qE "MAX_BUNDLE_HISTORY_COMMITS \+ 1" "$push"; then
        log_high "BGO-005: Discovery is not bounded to 4 REST comparisons and 100 records with 101st-record overflow detection"
        failed=1
    fi
    if ! grep -qE "BUNDLE_VALIDATION_TIMEOUT_MS = 5000;" "$push" || ! grep -qE "BUNDLE_VALIDATION_MAX_OUTPUT = 1024 \* 1024;" "$push"; then
        log_high "BGO-005: Optional discovery commands lack the 5-second timeout and 1 MiB output limit"
        failed=1
    fi
    if ! grep -qE "retries: 0, signal: AbortSignal\.timeout\(BUNDLE_VALIDATION_TIMEOUT_MS\)" "$push"; then
        log_high "BGO-005: REST comparisons do not disable retries and enforce a 5-second abort deadline"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "BGO-001: Bundle Git operations are offline by default, recovery is literal opt-in, and baseline discovery is bounded"
    fi
}
check_bundle_git_operations

# SEC-010: Invocation-Context Dispatch Target Authorization (Section 3 Cross-Repository Validation, 2026-10-21)
# When resolving a workflow_dispatch target repository, a non-empty GH_AW_ALLOWED_REPOS list
# MUST remain authoritative. Only when it is empty MAY the resolver fall back to per-handler
# allowed_repos entries and exact, trimmed, validated per-handler target-repo slugs (wildcards and
# malformed values ignored). Targets outside the workflow repo and effective list MUST be rejected.
echo "Running SEC-010: Invocation-Context Dispatch Target Authorization..."
check_invocation_context_authorization() {
    local resolver="actions/setup/js/invocation_context_helpers.cjs"
    local repo_helpers="actions/setup/js/repo_helpers.cjs"
    local failed=0

    if [ ! -f "$resolver" ]; then
        log_critical "SEC-010: Invocation-context resolver missing: $resolver"
        return
    fi

    if ! grep -qE 'parseAllowedRepos\(process\.env\.GH_AW_ALLOWED_REPOS\)' "$resolver" || ! grep -qE 'if \(allowedRepos\.size === 0\)' "$resolver"; then
        log_critical "SEC-010: GH_AW_ALLOWED_REPOS is not authoritative; handler configuration may extend a non-empty global allowlist"
        failed=1
    fi
    if ! grep -qE 'isExactRepoSlug\(handlerTargetRepo\)' "$resolver"; then
        log_high "SEC-010: Handler target-repo fallback values are not validated as exact repository slugs (wildcards must be ignored)"
        failed=1
    fi
    if ! grep -qF 'const trimmed = value.trim();' "$resolver"; then
        log_medium "SEC-010: Handler target-repo fallback values are not trimmed before validation"
        failed=1
    fi
    if ! grep -qE 'validateTargetRepo\(targetRepoSlug, defaultRepo, allowedRepos\)' "$resolver" || ! grep -qE 'throw .*ERR_VALIDATION' "$resolver"; then
        log_critical "SEC-010: workflow_dispatch target repositories outside the effective allowlist are not rejected"
        failed=1
    fi
    if [ ! -f "$repo_helpers" ] || ! grep -qF '/^[A-Za-z0-9_-]+$/.test(repo.owner) && /^[A-Za-z0-9_.-]+$/.test(repo.repo)' "$repo_helpers"; then
        log_medium "SEC-010: Exact fallback slug syntax does not match spec (owner: alphanumerics/-/_; repo: additionally dots)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-010: Invocation-context dispatch targets honor authoritative global allowlist with exact handler target-repo fallback"
    fi
}
check_invocation_context_authorization

# RPT-001: Issue-Body Provenance and Mandatory Rendering Redaction (Section 9 Issue-body tree provenance, 2026-10-19)
# Missing agentTainted provenance MUST be treated as agent-tainted; renderers MUST assert a private,
# non-serializable redaction proof and recheck all strings (including the concrete title/body) before
# publication; coarse content policies (redactReport) replace agent subtrees with "Content redacted."
# and are exposed only as the internal `redact` builder option.
echo "Running RPT-001: Issue-Body Provenance and Rendering Redaction..."
check_report_provenance_redaction() {
    local ast="actions/setup/js/report_ast.cjs"
    local redaction="actions/setup/js/report_redaction.cjs"
    local issue_report="actions/setup/js/issue_report.cjs"
    local issue_body="actions/setup/js/issue_body.cjs"
    local failed=0

    for f in "$ast" "$redaction" "$issue_report" "$issue_body"; do
        if [ ! -f "$f" ]; then
            log_high "RPT-001: Issue report module missing: $f"
            failed=1
        fi
    done
    if [ $failed -ne 0 ]; then
        return
    fi

    if ! grep -qE 'typeof node\.agentTainted !== "boolean"' "$ast"; then
        log_high "RPT-001: Report normalization does not validate agentTainted provenance as a boolean"
        failed=1
    fi
    if ! grep -qE 'const redactedReports = new WeakSet\(\)' "$ast" || ! grep -qE 'if \(!redactedReports\.has\(report\)\) throw' "$ast"; then
        log_critical "RPT-001: Rendering assertion does not require a private, non-serializable redaction proof"
        failed=1
    fi
    if ! awk '/^function assertRedactedReport/,/^}/' "$ast" | grep -q 'assertNoTaintedStrings(report)'; then
        log_critical "RPT-001: assertRedactedReport does not recheck every string against current secret masks"
        failed=1
    fi
    if ! awk '/^function renderReport/,/^}/' "$ast" | grep -q 'assertRedactedReport(redacted)' || ! awk '/^function renderReport/,/^}/' "$ast" | grep -q 'assertNoTaintedStrings(result)'; then
        log_critical "RPT-001: renderReport does not assert redaction before serialization and recheck the concrete title/body"
        failed=1
    fi
    if ! grep -qE 'if \(node\.agentTainted === false\) return false' "$redaction"; then
        log_high "RPT-001: Coarse redaction does not treat missing provenance as agent-tainted"
        failed=1
    fi
    if ! grep -qF '"Content redacted."' "$redaction"; then
        log_medium "RPT-001: Coarse redaction does not use the fixed framework notice 'Content redacted.'"
        failed=1
    fi
    if ! grep -qE 'redact \} = \{\}|, redact \}' "$issue_report" || ! grep -qE 'redactReport\(report, redact\)' "$issue_body"; then
        log_medium "RPT-001: buildIssueReport/buildIssueBodyReport do not accept the optional internal 'redact' predicate"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "RPT-001: Report provenance defaults to tainted and rendering requires a rechecked redaction proof"
    fi
}
check_report_provenance_redaction

# RPT-002: Automatic Publication Size Redaction (Section 9 Automatic publication size redaction, 2026-10-19)
# Bodies MUST be measured after rendering against 65,536 UTF-16 units; overflow replaces agent-origin
# subtrees with "Content redacted to fit size limit." while markers, expiration, closing references,
# and footers are never sliced. Protected-frame overflow MUST fail explicitly before an API write.
# Fitting Markdown MUST remain unchanged. Supported body inputs accept up to 524,288 units.
echo "Running RPT-002: Automatic Publication Size Redaction..."
check_report_size_redaction() {
    local size="actions/setup/js/report_size.cjs"
    local tools_json="actions/setup/js/safe_outputs_tools.json"
    local failed=0

    if [ ! -f "$size" ]; then
        log_high "RPT-002: Size-fitting module missing: $size"
        return
    fi
    if ! grep -qE 'MAX_BODY_LENGTH = 65536;' "$size"; then
        log_high "RPT-002: Publication size limit is not 65,536 units"
        failed=1
    fi
    if ! grep -qF 'SIZE_NOTICE = "Content redacted to fit size limit.";' "$size"; then
        log_medium "RPT-002: Size redaction does not use the framework notice 'Content redacted to fit size limit.'"
        failed=1
    fi
    if ! grep -qE 'PROTECTED_TYPES = new Set\(\[.*"xml_marker".*"json_marker".*"expiration".*"closing_reference"' "$size" || ! grep -qE 'node\.agentTainted === false \|\| node\.sizeProtected' "$size"; then
        log_critical "RPT-002: Markers, expiration, closing references, framework, or sizeProtected nodes may be size-redacted"
        failed=1
    fi
    if ! grep -qE 'fitted\.body\.length <= maxLength' "$size" || ! grep -qE 'throw new Error\(`\$\{ERR_VALIDATION\}: .*protected' "$size"; then
        log_critical "RPT-002: Final concrete length is not checked or protected-frame overflow does not fail explicitly"
        failed=1
    fi
    if ! grep -qE 'prefix\.length \+ body\.length \+ suffix\.length <= maxLength\) return prefix \+ body \+ suffix' "$size"; then
        log_medium "RPT-002: Markdown bodies that already fit are not preserved unchanged"
        failed=1
    fi
    for h in add_comment create_pr_review_comment; do
        if ! grep -qE 'fitMarkdownBody\(' "actions/setup/js/$h.cjs" 2>/dev/null; then
            log_high "RPT-002: $h does not fit the concrete published body with fitMarkdownBody"
            failed=1
        fi
    done
    if ! grep -qE 'renderSizedReport\(' actions/setup/js/issue_body.cjs 2>/dev/null; then
        log_high "RPT-002: Issue body publication does not use renderSizedReport"
        failed=1
    fi
    if [ ! -f "$tools_json" ] || ! python3 - "$tools_json" <<'PYEOF' > /dev/null 2>&1
import json, sys
tools = {t["name"]: t for t in json.load(open(sys.argv[1]))}
for name in ("add_comment", "create_issue"):
    if tools[name]["inputSchema"]["properties"]["body"].get("maxLength") != 524288:
        sys.exit(1)
PYEOF
    then
        log_medium "RPT-002: add_comment/create_issue body inputs do not accept bounded 524,288-unit source bodies"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "RPT-002: Published bodies are fitted by concrete length with protected frames preserved"
    fi
}
check_report_size_redaction

# RPT-003: HTML and Code Fidelity (Section 9 HTML and code fidelity, Excluded Content, 2026-10-19)
# Report text MUST remain escaped (no raw-HTML node). Backtick fence info strings MUST NOT contain
# backticks. Only single-line <img> with unique src/alt/width/height/align MAY become image nodes;
# sources MUST be credential-free HTTPS on the allowed-domain policy (no code-region exception,
# data URIs rejected); dimensions 1..10000; align left/right/center; attributes HTML-escaped.
echo "Running RPT-003: HTML and Code Fidelity..."
check_report_html_code_fidelity() {
    local md="actions/setup/js/report_markdown.cjs"
    local ast="actions/setup/js/report_ast.cjs"
    local failed=0

    if [ ! -f "$md" ] || [ ! -f "$ast" ]; then
        log_high "RPT-003: Report Markdown/AST modules missing"
        return
    fi
    if grep -qE 'type: "html"|"raw_html"|type: "raw"' "$ast" "$md"; then
        log_critical "RPT-003: Report AST introduces a raw-HTML node"
        failed=1
    fi
    if ! grep -qF 'match[1][0] !== "`" || !match[2].includes("`")' "$md"; then
        log_high "RPT-003: Backtick fence info strings may contain backticks"
        failed=1
    fi
    if ! grep -qE '\(src\|alt\|width\|height\|align\)' "$md" || ! grep -qE 'if \(attributes\.has\(name\)\) return undefined' "$md"; then
        log_high "RPT-003: <img> import does not restrict attributes to unique src/alt/width/height/align"
        failed=1
    fi
    if ! grep -qE 'align !== "left" && align !== "right" && align !== "center"' "$md" || ! grep -qE 'dimension < 1 \|\| dimension > 10000' "$ast"; then
        log_high "RPT-003: Image alignment or dimension bounds (1..10000) are not enforced"
        failed=1
    fi
    if ! awk '/^function normalizeReportImage/,/^}/' "$ast" | grep -q 'normalizeReportAllowedURL(node.url)'; then
        log_critical "RPT-003: Shared image normalizer does not enforce allowed-domain policy for all image provenances"
        failed=1
    fi
    if ! grep -qE 'url\.protocol !== "https:" \|\| url\.username \|\| url\.password' "$ast"; then
        log_critical "RPT-003: Report URLs are not restricted to credential-free HTTPS (data URIs must be rejected)"
        failed=1
    fi
    if ! grep -qE 'function escapeHTMLAttribute' "$ast"; then
        log_high "RPT-003: Image layout attributes are not HTML-attribute escaped on serialization"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "RPT-003: Report HTML stays escaped, code is literal, and image imports are policy-validated"
    fi
}
check_report_html_code_fidelity

# TYPE-018: merge_pull_request Hardened Policy Gates and Decision Audit (Section 7.3 merge_pull_request, 2026-11-02)
# Spec requires: revision binding (merge API receives evaluated head SHA), individual
# CHANGES_REQUESTED reviews block even without an approver allowlist, required-check-apps
# producer binding (validated at compile time), final revalidation before execution or
# staged preview, and a bounded, redacted merge-pull-request-decisions.jsonl audit artifact
# whose persistence failures are surfaced separately without retrying the merge.
echo "Running TYPE-018: merge_pull_request Hardened Policy Gates and Decision Audit..."
check_merge_pull_request_hardening() {
    local handler="actions/setup/js/merge_pull_request.cjs"
    local manifest="actions/setup/js/safe_output_manifest.cjs"
    local manager="actions/setup/js/safe_output_handler_manager.cjs"
    local go_config="pkg/workflow/merge_pull_request.go"
    local steps="pkg/workflow/compiler_safe_outputs_steps.go"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-018: merge_pull_request handler missing: $handler"
        return
    fi

    # Revision Binding: merge API MUST receive the evaluated head SHA as `sha`
    if ! grep -qE 'sha: pr\.head\.sha' "$handler"; then
        log_critical "TYPE-018: merge API call is not bound to the evaluated head SHA (Revision Binding)"
        failed=1
    fi

    # Complete Review Evidence: any reviewer's latest CHANGES_REQUESTED MUST block merging
    if ! grep -qE 'review\.state === "CHANGES_REQUESTED"' "$handler" || ! grep -qE 'blockingReviews' "$handler"; then
        log_critical "TYPE-018: Individual CHANGES_REQUESTED reviews are not evaluated independently of the aggregate review decision"
        failed=1
    fi

    # required-check-apps: observed check runs MUST match configured app IDs
    if ! grep -qE 'requiredCheckApps\[run\.name\]' "$handler"; then
        log_high "TYPE-018: required-check-apps app identity binding is not enforced for required check runs"
        failed=1
    fi
    if [ ! -f "$go_config" ] || ! grep -q 'required-check-apps contains check' "$go_config" || ! grep -q 'must be a positive GitHub App ID' "$go_config"; then
        log_high "TYPE-018: Compiler does not reject unknown required-check-apps names or invalid app IDs"
        failed=1
    fi

    # Final Revalidation before execution or staged preview
    if ! grep -qE 'phase = "revalidation"' "$handler" || ! grep -q 'revalidated_at' "$handler"; then
        log_high "TYPE-018: Final policy revalidation before merge/staged preview not detected"
        failed=1
    fi

    # Results carry data_trust: untrusted; staged preview returns staged: true without merging
    if ! grep -q 'data_trust: "untrusted"' "$handler"; then
        log_high "TYPE-018: merge_pull_request results do not carry data_trust: untrusted"
        failed=1
    fi

    # Decision Audit: bounded, redacted, untrusted-marked JSONL record
    if [ ! -f "$manifest" ] || ! grep -q 'merge-pull-request-decisions.jsonl' "$manifest"; then
        log_high "TYPE-018: merge-pull-request-decisions.jsonl decision audit writer missing"
        failed=1
    else
        if ! grep -q '65536' "$manifest"; then
            log_high "TYPE-018: Merge decision audit records are not bounded to 64 KiB"
            failed=1
        fi
        if ! sed -n '/^function writeMergePullRequestDecision/,/^}/p' "$manifest" | grep -q 'redactManifestValue'; then
            log_critical "TYPE-018: Merge decision audit records are not secret-redacted before persistence"
            failed=1
        fi
        # Capture first: with pipefail, grep -q exiting early can SIGPIPE sed and flip the result.
        merge_decision_body=$(sed -n '/^function writeMergePullRequestDecision/,/^}/p' "$manifest")
        if ! grep -q 'data_trust: "untrusted"' <<< "$merge_decision_body"; then
            log_high "TYPE-018: Merge decision audit records do not retain the untrusted-data marker"
            failed=1
        fi
    fi
    if [ ! -f "$manager" ] || ! grep -q 'audit_failed: true' "$manager"; then
        log_high "TYPE-018: Merge decision audit persistence failures are not surfaced separately from merge outcome"
        failed=1
    fi
    if [ ! -f "$steps" ] || ! grep -q 'merge-pull-request-decisions.jsonl' "$steps"; then
        log_high "TYPE-018: Merge decision audit file is not uploaded with the safe-output items artifact"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-018: merge_pull_request binds head SHA, blocks individual objections, enforces check producers, revalidates, and audits decisions"
    fi
}
check_merge_pull_request_hardening

# SEC-011: Resolved Issue Relationship Repository Authorization (Section 3 Resolved Issue Relationship Repositories, LSI-006, 2026-11-02)
# For create_issue.blocked_by and link_sub_issue, each effective repository resolved after
# temporary-ID resolution MUST match the default target-repo or allowed-repos before any API
# access (mention lookups, issue reads, dependency or sub-issue mutation).
echo "Running SEC-011: Resolved Issue Relationship Repository Authorization..."
check_issue_relationship_authorization() {
    local create_issue="actions/setup/js/create_issue.cjs"
    local link_sub="actions/setup/js/link_sub_issue.cjs"
    local failed=0

    if [ ! -f "$create_issue" ]; then
        log_high "SEC-011: create_issue handler missing: $create_issue"
        failed=1
    else
        local auth_line mention_line
        auth_line=$(grep -n 'resolveAndValidateRepo(blockedIssue' "$create_issue" | head -1 | cut -d: -f1)
        mention_line=$(grep -n 'await resolveMentionsForItem(' "$create_issue" | head -1 | cut -d: -f1)
        if [ -z "$auth_line" ]; then
            log_critical "SEC-011: create_issue does not authorize resolved blocked_by repositories against target-repo/allowed-repos"
            failed=1
        elif [ -n "$mention_line" ] && [ "$auth_line" -gt "$mention_line" ]; then
            log_critical "SEC-011: create_issue authorizes blocked_by repositories after per-item mention lookups (must precede all API access)"
            failed=1
        fi
        if ! grep -q 'blocked_by_errors' "$create_issue"; then
            log_medium "SEC-011: create_issue does not report best-effort blocked_by attachment failures via blocked_by_errors"
            failed=1
        fi
    fi

    if [ ! -f "$link_sub" ]; then
        log_high "SEC-011: link_sub_issue handler missing: $link_sub"
        failed=1
    else
        local effective_line read_line
        effective_line=$(grep -n 'const effectiveRepoResult = resolveAndValidateRepo(' "$link_sub" | head -1 | cut -d: -f1)
        read_line=$(grep -n 'githubClient\.rest\.issues\.get(' "$link_sub" | head -1 | cut -d: -f1)
        if [ -z "$effective_line" ]; then
            log_critical "SEC-011: link_sub_issue does not authorize the effective parent/sub-issue repository after temporary-ID resolution (LSI-006)"
            failed=1
        elif [ -n "$read_line" ] && [ "$effective_line" -gt "$read_line" ]; then
            log_critical "SEC-011: link_sub_issue authorizes the effective repository after issue reads (LSI-006 requires authorization before any API access)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-011: Resolved issue relationship repositories are authorized before API access"
    fi
}
check_issue_relationship_authorization

# SEC-012: Handler Tokens and Global App Permissions (Section GP5b, v1.29.14)
# Permissions used solely through a handler's own github-token or github-app MUST NOT contribute
# to the global App mint. This also applies to individual
# safe-outputs.dispatch-repository.<tool>.github-token overrides.
echo "Running SEC-012: Handler Tokens and Global App Permissions..."
check_handler_token_global_app_exclusion() {
    local perms="pkg/workflow/safeoutputs/safe_outputs_permissions.go"
    local handlers="pkg/workflow/safeoutputs/safe_outputs_access.go"
    local rules="pkg/workflow/safeoutputs/access.go"
    local dispatch_handler="actions/setup/js/dispatch_repository.cjs"
    local failed=0

    if [ ! -f "$perms" ] || [ ! -f "$handlers" ] || [ ! -f "$rules" ]; then
        log_high "SEC-012: Safe outputs permission computation missing"
        return
    fi

    if ! grep -qF 'target = SharedApp' "$perms" ||
        ! sed -n '/case SharedApp:/,/default:/p' "$rules" | grep -qE '^[[:space:]]*return !ownApp && !explicitToken$'; then
        log_high "SEC-012: Shared App grants must exclude both handler Apps and explicit tokens"
        failed=1
    fi

    # GP5b rule 1: handler github-token overrides are excluded from the global App mint
    if ! grep -qF 'HandlerGrants(safeOutputs, target)' "$perms" ||
        ! sed -n '/^func HandlerGrants(/,/^}/p' "$handlers" | grep -qF '!target.Includes(brokered, base.GitHubApp != nil, base.GitHubToken != "")'; then
        log_high "SEC-012: Handler github-token overrides are not excluded from the global App mint (GP5b rule 1)"
        failed=1
    fi

    # GP5b rule 1: dispatch-repository per-tool github-token overrides are excluded as well.
    # Excluding them is only safe when the runtime handler actually authenticates each tool with
    # its own per-tool credential (GP5b rule 4: an override alone MUST NOT remove permissions for
    # an operation that still uses the global credential), so both sides are checked.
    if ! grep -qF 'DispatchPermissions(safeOutputs, target)' "$perms" ||
        ! grep -qF 'DispatchToolPermissions(config, tool, target)' "$rules" ||
        ! sed -n '/^func DispatchToolPermissions(/,/^}/p' "$rules" | grep -qF '!target.Includes(config.TokenBroker, tool.GitHubApp != nil, tool.GitHubToken != "")'; then
        log_high "SEC-012: dispatch-repository.<tool>.github-token overrides still contribute to the global App mint (GP5b rule 1)"
        failed=1
    fi
    if [ -f "$dispatch_handler" ] && ! grep -qE 'createAuthenticatedGitHubClient\(toolConfig' "$dispatch_handler"; then
        log_high "SEC-012: dispatch_repository handler authenticates with the handler-level client and ignores per-tool github-token/github-app credentials; per-tool overrides cannot be excluded from the global App mint until they are used at runtime (GP5b rules 1 and 4)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-012: Handler and dispatch-repository token overrides are excluded from the global App mint"
    fi
}
check_handler_token_global_app_exclusion

# WTD-004: Enforceable Pull Request Merge Gate (Section 10.5 WTD4, create_pull_request item 16, T-WTD-004..006, v1.29.17)
# Detection caution or protected-files request-review MUST leave auto-merge disabled unless
# enforceable approval policy is verified; a failed required REQUEST_CHANGES review MUST NOT be
# downgraded to COMMENT, and independent-review guidance MUST be emitted.
echo "Running WTD-004: Enforceable Pull Request Merge Gate..."
check_wtd_auto_merge_gate() {
    local handler="actions/setup/js/create_pull_request.cjs"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "WTD-004: create_pull_request handler missing: $handler"
        return
    fi

    # WTD4: independent-review requirement must gate auto-merge enablement.
    if ! grep -qE 'requiresIndependentReview\s*=' "$handler" ||
        ! grep -qE 'autoMerge\s*&&\s*requiresIndependentReview' "$handler"; then
        log_high "WTD-004: Auto-merge is not withheld when detection caution or protected files require independent review (WTD4)"
        failed=1
    fi

    # T-WTD-005: never downgrade the only blocking review to COMMENT.
    if grep -qE 'event:\s*"COMMENT"' "$handler"; then
        log_high "WTD-004: create_pull_request may downgrade the required REQUEST_CHANGES review to COMMENT (T-WTD-005)"
        failed=1
    fi

    # T-WTD-005/006: independent-review guidance must be emitted.
    if ! grep -qi 'independent reviewer' "$handler"; then
        log_medium "WTD-004: create_pull_request does not emit independent-review guidance when auto-merge is withheld (T-WTD-005/006)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "WTD-004: Auto-merge is withheld for detection caution and independent-review requirements (WTD4)"
    fi
}
check_wtd_auto_merge_gate

# ART-001: Issue Artifacts (Section 7.3 create_issue artifacts, v1.29.18)
# The unprivileged MCP backend MUST read artifacts[].path into UTF-8 content through guarded,
# bounded reads before recording a body-only request; invalid UTF-8 and empty content MUST be
# rejected; the privileged issue processor MUST NOT read agent-supplied paths.
echo "Running ART-001: Issue Artifacts..."
check_issue_artifacts() {
    local artifacts="actions/setup/js/issue_artifacts.cjs"
    local backend="actions/setup/js/safe_outputs_handlers.cjs"
    local processor="actions/setup/js/create_issue.cjs"
    local failed=0

    if [ ! -f "$artifacts" ]; then
        log_high "ART-001: Issue artifact helper missing: $artifacts"
        return
    fi

    local resolver
    resolver=$(sed -n '/^function resolveIssueArtifactPaths/,/^}/p' "$artifacts")
    if [ -z "$resolver" ]; then
        log_high "ART-001: resolveIssueArtifactPaths not found; artifacts[].path cannot be read by the MCP backend"
        return
    fi

    # Shape/count validation before any file read, then guarded bounded reads.
    if ! echo "$resolver" | grep -qE 'normalizeIssueArtifactInputs\(' || ! echo "$resolver" | grep -qE 'readGuardedFile\(.*maxSizeBytes'; then
        log_high "ART-001: artifacts[].path reads are not preceded by input validation or are not guarded and size-bounded"
        failed=1
    fi

    # UTF-8 and empty-content rejection.
    if ! echo "$resolver" | grep -qE 'isUtf8\(' || ! echo "$resolver" | grep -qE '\.trim\(\)'; then
        log_high "ART-001: artifacts[].path content is not validated as non-empty UTF-8"
        failed=1
    fi

    # The unprivileged MCP backend must resolve paths before recording requests.
    if [ ! -f "$backend" ] || ! grep -qE 'resolveIssueArtifactPaths\(' "$backend"; then
        log_high "ART-001: Safe outputs MCP backend does not resolve artifacts[].path before recording requests"
        failed=1
    fi

    # The privileged processor must never read agent-supplied paths.
    if [ -f "$processor" ] && grep -qE 'resolveIssueArtifactPaths|readGuardedFile' "$processor"; then
        log_critical "ART-001: Privileged create_issue processor reads agent-supplied artifact paths"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "ART-001: Issue artifact paths are read by the MCP backend with guarded, bounded UTF-8 reads"
    fi
}
check_issue_artifacts

# SOF-001: Owner-Only Safeoutputs File Writes (Section 9 safeoutputs backend identity, v1.29.19)
# Generated safeoutputs config, tools, metadata, validation, and output files MUST use mode 0600
# on creation and replacement/append, and writes MUST reject symbolic links (O_NOFOLLOW).
echo "Running SOF-001: Owner-Only Safeoutputs File Writes..."
check_safeoutputs_private_writes() {
    local writer="actions/setup/js/create_files.cjs"
    local appender="actions/setup/js/safe_outputs_append.cjs"
    local tools_gen="actions/setup/js/generate_safe_outputs_tools.cjs"
    local failed=0

    local file
    for file in "$writer" "$appender"; do
        if [ ! -f "$file" ]; then
            log_high "SOF-001: Safeoutputs writer missing: $file"
            failed=1
            continue
        fi
        if ! grep -q 'O_NOFOLLOW' "$file"; then
            log_high "SOF-001: $file does not reject symbolic links with O_NOFOLLOW"
            failed=1
        fi
        # 0600 on creation and fchmod to 0600 when replacing or appending to existing files.
        if ! grep -qE 'openSync\(.*0o600' "$file" || ! grep -qE 'fchmodSync\(.*0o600' "$file"; then
            log_high "SOF-001: $file does not enforce mode 0600 on both creation and replacement"
            failed=1
        fi
    done

    # tools.json, tools_meta.json and validation.json must go through the guarded writer.
    if [ -f "$tools_gen" ]; then
        if ! grep -qE 'require\("\./create_files\.cjs"\)' "$tools_gen" || grep -qE 'fs\.writeFileSync\(' "$tools_gen"; then
            log_high "SOF-001: generate_safe_outputs_tools.cjs bypasses the owner-only no-follow writer"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SOF-001: Safeoutputs files are written owner-only (0600) with no-follow semantics"
    fi
}
check_safeoutputs_private_writes

# TID-001: Escaped Temporary-ID References (Section 7.3 create_issue Temporary ID Resolution, v1.29.20)
# Ordinary, Markdown-escaped, and partially escaped references (#aw_x, \#aw_x, #aw\_x) MUST be
# recognized; only backslashes immediately preceding # or _ are removed for lookup; unresolved
# references stay unchanged; a valid prefix of a longer identifier MUST NOT be replaced.
echo "Running TID-001: Escaped Temporary-ID References..."
check_escaped_temporary_ids() {
    local tid="actions/setup/js/temporary_id.cjs"
    local failed=0

    if [ ! -f "$tid" ]; then
        log_high "TID-001: Temporary ID helper missing: $tid"
        return
    fi

    local pattern
    pattern=$(grep -E '^const TEMPORARY_ID_PATTERN\s*=' "$tid" || true)
    if [ -z "$pattern" ]; then
        log_high "TID-001: TEMPORARY_ID_PATTERN not defined in $tid"
        return
    fi

    # Escaped hash and underscore forms must be matched.
    if ! echo "$pattern" | grep -qF '\\?#' || ! echo "$pattern" | grep -qF 'aw\\?_'; then
        log_high "TID-001: TEMPORARY_ID_PATTERN does not recognize Markdown-escaped '#' or '_' forms"
        failed=1
    fi

    # Complete-identifier requirement: a negative lookahead must prevent prefix matches.
    if ! echo "$pattern" | grep -qF '(?!'; then
        log_high "TID-001: TEMPORARY_ID_PATTERN lacks a boundary lookahead and may replace valid prefixes"
        failed=1
    fi

    # Normalization removes only escapes immediately preceding # or _.
    if ! sed -n '/^function normalizeTemporaryId/,/^}/p' "$tid" | grep -qF '.replace(/\\([#_])/g'; then
        log_high "TID-001: normalizeTemporaryId does not limit unescaping to backslashes before '#' or '_'"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TID-001: Temporary-ID resolution recognizes escaped forms and requires complete identifiers"
    fi
}
check_escaped_temporary_ids

# DEC-001: Invocation Decision Skips (Section 7 noop Invocation Decision Skips, v1.29.21)
# A deny aggregate MUST suppress the invocation without counting an attempt, append a noop only
# when no terminal output exists, and diagnose append failures without failing. Requests MUST be
# bounded to 400,000 UTF-8 bytes; secret matches MUST withhold questions with
# sensitive_content_blocked; outcomes MUST be recorded as harness.decision evidence.
echo "Running DEC-001: Invocation Decision Skips..."
check_invocation_decision_skips() {
    local decision="actions/setup/js/skip_if_decision.cjs"
    local runner="actions/setup/js/harness_retry_runner.cjs"
    local session="actions/setup/js/unified_session.cjs"
    local failed=0

    if [ ! -f "$decision" ]; then
        log_high "DEC-001: skip-if-decision evaluator missing: $decision"
        return
    fi

    # Conditional noop: only when no terminal output exists; failures diagnosed, not thrown.
    local skip
    skip=$(sed -n '/^function recordDecisionSkip/,/^}/p' "$decision")
    if ! echo "$skip" | grep -qE 'if \(!hasTerminalSafeOutput\(' || ! echo "$skip" | grep -qE 'type: "noop"'; then
        log_high "DEC-001: Decision skips do not append a noop conditionally on the absence of terminal outputs"
        failed=1
    fi
    if ! echo "$skip" | grep -qE 'catch'; then
        log_high "DEC-001: noop append failures are not diagnosed without failing the workflow"
        failed=1
    fi

    # Request budget: 400,000 UTF-8 bytes (100,000 tokens x 4 bytes).
    if ! grep -qE 'MAX_DECISION_INPUT_BYTES\s*=\s*(400000|400_000|100000 \* 4|100_000 \* 4)' "$decision"; then
        log_high "DEC-001: Decision request budget is not bounded to 400,000 UTF-8 bytes"
        failed=1
    fi

    # Secret screening withholds questions with sensitive_content_blocked.
    if ! grep -q 'containsSensitiveContent' "$decision" || ! grep -q 'sensitive_content_blocked' "$decision"; then
        log_high "DEC-001: Questions and file evidence are not screened for secrets before transmission"
        failed=1
    fi

    # A deny suppresses the invocation before the attempt counter advances.
    if [ -f "$runner" ]; then
        if ! awk '/decision\.outcome === "deny"/{d=NR} /attempts = attempt \+ 1/{if(!a)a=NR} END{exit !(d && a && d < a)}' "$runner"; then
            log_high "DEC-001: Denied invocations may be counted as executed attempts"
            failed=1
        fi
    else
        log_high "DEC-001: Harness retry runner missing: $runner"
        failed=1
    fi

    # Decision evidence is recorded separately as harness.decision.
    if [ ! -f "$session" ] || ! grep -q '"harness.decision"' "$session"; then
        log_medium "DEC-001: Decision outcomes are not recorded as separate harness.decision unified-session evidence"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "DEC-001: Invocation decision skips are bounded, screened, conditional, and separately recorded"
    fi
}
check_invocation_decision_skips

# TYPE-019: push_to_pull_request_branch Classic Protection via GraphQL Ref.refUpdateRule
# (Section 7.3 push_to_pull_request_branch Notes, v1.29.22)
# Classic protection MUST be confirmed through GraphQL Ref.refUpdateRule, not the REST
# classic-protection endpoint that requires Administration: read. Only an explicit null
# refUpdateRule may permit a protected-flagged non-default branch; a missing field or failed
# query MUST leave the push blocked, and a returned object MUST NOT be treated as absence.
echo "Running TYPE-019: push_to_pull_request_branch Classic Protection Confirmation..."
check_push_branch_ref_update_rule() {
    local helpers="actions/setup/js/pr_helpers.cjs"
    local handler="actions/setup/js/push_to_pull_request_branch.cjs"
    local failed=0

    if [ ! -f "$helpers" ]; then
        log_high "TYPE-019: Branch pushability helper missing: $helpers"
        return
    fi

    local fn
    fn=$(sed -n '/^async function checkBranchPushable/,/^}/p' "$helpers")
    if [ -z "$fn" ]; then
        log_high "TYPE-019: checkBranchPushable not found in $helpers"
        return
    fi

    if ! echo "$fn" | grep -q 'refUpdateRule' || ! echo "$fn" | grep -q 'graphql('; then
        log_high "TYPE-019: Classic branch protection is not confirmed through GraphQL Ref.refUpdateRule"
        failed=1
    fi
    if echo "$fn" | grep -qE 'getBranchProtection|/protection'; then
        log_high "TYPE-019: Classic protection uses the REST endpoint that requires Administration: read"
        failed=1
    fi
    # Missing field fails closed; only explicit null clears protection.
    if ! echo "$fn" | grep -qE '=== undefined' || ! echo "$fn" | grep -qE '=== null'; then
        log_high "TYPE-019: refUpdateRule absence is not distinguished from a missing field (explicit null required)"
        failed=1
    fi
    if ! echo "$fn" | grep -q 'hasOnlyNonBlockingRules'; then
        log_high "TYPE-019: Active rules are not inspected before considering a protected-branch exception"
        failed=1
    fi
    # Rules/GraphQL query failures MUST block the push.
    if ! echo "$fn" | grep -q 'catch (rulesError)' || ! echo "$fn" | grep -q 'Push blocked'; then
        log_high "TYPE-019: Rules or GraphQL query failures do not leave the push blocked"
        failed=1
    fi
    if [ ! -f "$handler" ] || ! grep -q 'checkBranchPushable' "$handler"; then
        log_high "TYPE-019: push_to_pull_request_branch does not use the shared checkBranchPushable pre-flight"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-019: Classic protection is confirmed via GraphQL Ref.refUpdateRule with explicit-null and fail-closed semantics"
    fi
}
check_push_branch_ref_update_rule

# TYPE-020: merge_pull_request Protected Changed Files (Section 7.3 merge_pull_request rule 11, v1.29.23)
# Unless trusted configuration sets protected-files: allowed, the handler MUST inspect the complete
# live changed-file list (including both rename paths) with the shared create-pull-request rules,
# block on missing/malformed/incomplete evidence or >3000 files, and re-check during final
# revalidation. Only blocked/allowed policies are supported (no creation-only fallbacks).
echo "Running TYPE-020: merge_pull_request Protected Changed Files..."
check_merge_pull_request_protected_files() {
    local handler="actions/setup/js/merge_pull_request.cjs"
    local go_config="pkg/workflow/merge_pull_request.go"
    local registry="pkg/workflow/safeoutputs/safe_outputs_handler_registry_pull_requests.go"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-020: merge_pull_request handler missing: $handler"
        return
    fi

    local fn
    fn=$(sed -n '/^async function evaluateProtectedFiles/,/^}/p' "$handler")
    if [ -z "$fn" ]; then
        log_critical "TYPE-020: merge_pull_request does not evaluate protected changed files"
        return
    fi

    if ! echo "$fn" | grep -q 'checkFileProtectionPostApply'; then
        log_high "TYPE-020: Protected-file evaluation does not reuse the shared create-pull-request protection rules"
        failed=1
    fi
    if ! echo "$fn" | grep -q 'protected_files_policy === "allowed"'; then
        log_high "TYPE-020: protected-files: allowed is not the only configuration that disables the changed-file gate"
        failed=1
    fi
    if ! echo "$fn" | grep -qE 'pr\.changed_files[[:space:]]*>[[:space:]]*3000'; then
        log_high "TYPE-020: Changed-file counts above GitHub's 3000-file listing limit are not rejected"
        failed=1
    fi
    if ! echo "$fn" | grep -q 'previous_filename'; then
        log_high "TYPE-020: Rename/copy source paths are not included in protected-file evaluation"
        failed=1
    fi
    if ! echo "$fn" | grep -qF 'files.length !== pr.changed_files' ||
        ! echo "$fn" | grep -qF 'new Set(files.map(file => file.filename)).size !== files.length'; then
        log_high "TYPE-020: Incomplete or duplicate changed-file evidence is not rejected"
        failed=1
    fi
    # Initial evaluation plus final revalidation.
    local calls
    calls=$(grep -c 'await evaluateProtectedFiles(' "$handler" || true)
    if [ "${calls:-0}" -lt 2 ]; then
        log_high "TYPE-020: Protected files are not re-checked during final revalidation"
        failed=1
    fi

    if [ ! -f "$go_config" ] || ! grep -q "must be 'blocked', 'allowed'" "$go_config"; then
        log_high "TYPE-020: Compiler does not restrict merge-pull-request protected-files to blocked/allowed"
        failed=1
    fi
    if [ ! -f "$registry" ] || ! grep -q 'AddDefault("protected_files_policy", "blocked")' "$registry"; then
        log_high "TYPE-020: merge-pull-request protected-files policy does not default to blocked"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-020: merge_pull_request blocks protected changed files by default with complete evidence and revalidation"
    fi
}
check_merge_pull_request_protected_files

# SEC-013: Authenticated Author and Bot Validation (Section 3 GP5d, v1.29.25)
# Automatic comment selection (add_comment replace-older-comments and comment_memory upserts)
# MUST validate API author metadata: resolve the login via the handler's effective client,
# lazily (only when candidates exist) with a shared cached lookup, require exact user.login
# matches, and fall back to API-identified user.type === "Bot" (not a [bot] suffix) when
# identity is unavailable, logging the fallback.
echo "Running SEC-013: Authenticated Author and Bot Validation..."
check_authenticated_author_validation() {
    local auth="actions/setup/js/handler_auth.cjs"
    local failed=0

    if [ ! -f "$auth" ]; then
        log_high "SEC-013: Handler auth module missing: $auth"
        return
    fi

    local resolver
    resolver=$(sed -n '/^function createAuthenticatedLoginResolver/,/^}/p' "$auth")
    if [ -z "$resolver" ]; then
        log_high "SEC-013: createAuthenticatedLoginResolver not found in $auth"
        return
    fi
    if ! echo "$resolver" | grep -q 'githubClient.rest.users.getAuthenticated'; then
        log_high "SEC-013: Authenticated login is not resolved through the handler's effective GitHub client"
        failed=1
    fi
    # Shared concurrent lookup with cached resolved/unavailable identity.
    if ! echo "$resolver" | grep -qE 'if \(!authenticatedLoginPromise\)' || ! echo "$resolver" | grep -q 'return null'; then
        log_high "SEC-013: Authenticated login lookup is not shared and cached (including unavailable identity)"
        failed=1
    fi
    if ! echo "$resolver" | grep -qi 'bot-authored'; then
        log_medium "SEC-013: Lookup failures do not log the fallback to bot-authored comments"
        failed=1
    fi

    local handler
    for handler in actions/setup/js/add_comment.cjs actions/setup/js/comment_memory.cjs; do
        if [ ! -f "$handler" ]; then
            log_high "SEC-013: Comment selection handler missing: $handler"
            failed=1
            continue
        fi
        if ! grep -q 'createAuthenticatedLoginResolver(' "$handler"; then
            log_high "SEC-013: $(basename "$handler") does not use the shared authenticated-author resolver"
            failed=1
        fi
        # Lazy lookup: only when matching candidates exist.
        if ! grep -qE 'length > 0 \? await getAuthenticatedLogin\(\) : null' "$handler"; then
            log_high "SEC-013: $(basename "$handler") does not limit the authenticated-user lookup to cases with candidates"
            failed=1
        fi
        # Exact login match or API-identified bot fallback; never github.actor/context.actor.
        if ! grep -qE 'authenticatedLogin \? comment\.user\.login === authenticatedLogin : comment\.user\.type === "Bot"' "$handler"; then
            log_critical "SEC-013: $(basename "$handler") does not require exact author login or API-identified bot fallback"
            failed=1
        fi
        if grep -qE '(context|github)\.actor[^A-Za-z_]*===?[^=]*user\.login|user\.login[^=]*===?[^=]*(context|github)\.actor' "$handler"; then
            log_critical "SEC-013: $(basename "$handler") substitutes the triggering actor for the publishing identity"
            failed=1
        fi
    done

    if [ $failed -eq 0 ]; then
        log_pass "SEC-013: Automatic comment selection validates authenticated author with lazy cached lookup and Bot-type fallback"
    fi
}
check_authenticated_author_validation

# CFG-001: Imported Safe-Output Configuration Precedence (Section 5, v1.29.24)
# Explicit local values MUST take precedence over imported values for safe-outputs.steer and
# create-pull-request fields; imported values apply only when the local field is omitted.
echo "Running CFG-001: Imported Safe-Output Configuration Precedence..."
check_imported_config_precedence() {
    local imports="pkg/workflow/imports.go"
    local failed=0

    if [ ! -f "$imports" ]; then
        log_high "CFG-001: Imported configuration merger missing: $imports"
        return
    fi

    # Explicit local steer (including false) removes the imported value before merging.
    if ! grep -A2 -E 'authored\.Keys\["steer"\]' "$imports" | grep -q 'delete(config, "steer")'; then
        log_high "CFG-001: Explicit local safe-outputs.steer does not take precedence over imported steer"
        failed=1
    fi
    # Imported create-pull-request fields apply only when the local field is omitted.
    if ! grep -qE 'if !authored\.PRExpires' "$imports"; then
        log_high "CFG-001: Imported create-pull-request.expires may override an explicit local value"
        failed=1
    fi
    if ! grep -qE 'if !authored\.PRDraft' "$imports"; then
        log_high "CFG-001: Imported create-pull-request.draft may override an explicit local value"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "CFG-001: Explicit local steer and create-pull-request values take precedence over imports"
    fi
}
check_imported_config_precedence

# TYPE-021: update_issue Workflow-Configured Body Operation (Section 7.3 update_issue, v1.29.26)
# safe-outputs.update-issue.operation MUST accept only replace/append/prepend/replace-island
# (invalid values rejected at configuration validation). The effective operation MUST be the
# agent operation, then the workflow default, then append; it applies only when body updates are
# enabled and a body is supplied.
echo "Running TYPE-021: update_issue Workflow-Configured Body Operation..."
check_update_issue_default_operation() {
    local go_config="pkg/workflow/safeoutputs/update_issue.go"
    local registry="pkg/workflow/safeoutputs/safe_outputs_handler_registry_issues.go"
    local schema="pkg/parser/schemas/main_workflow_schema.json"
    local handler="actions/setup/js/update_issue.cjs"
    local helpers="actions/setup/js/update_entity_helpers.cjs"
    local failed=0

    if [ ! -f "$go_config" ] || ! grep -qE 'configMap\["operation"\]' "$go_config"; then
        log_high "TYPE-021: Compiler does not parse safe-outputs.update-issue.operation"
        failed=1
    fi
    if [ ! -f "$registry" ] || ! grep -q 'AddStringPtr("default_operation", c.Operation)' "$registry"; then
        log_high "TYPE-021: update-issue operation is not emitted to the handler as default_operation"
        failed=1
    fi
    if [ -f "$schema" ] && command -v python3 >/dev/null 2>&1; then
        if ! python3 - "$schema" <<'PY'
import json, sys
schema = json.load(open(sys.argv[1]))
node = schema["properties"]["safe-outputs"]["properties"]["update-issue"]
found = []
def walk(o):
    if isinstance(o, dict):
        op = o.get("properties", {}).get("operation")
        if isinstance(op, dict):
            found.append(sorted(op.get("enum", [])))
        for v in o.values():
            walk(v)
    elif isinstance(o, list):
        for v in o:
            walk(v)
walk(node)
expected = sorted(["replace", "append", "prepend", "replace-island"])
sys.exit(0 if found and all(f == expected for f in found) else 1)
PY
        then
            log_high "TYPE-021: Schema does not restrict update-issue.operation to replace/append/prepend/replace-island"
            failed=1
        fi
    else
        log_high "TYPE-021: Cannot validate update-issue.operation schema enum ($schema)"
        failed=1
    fi
    if [ ! -f "$handler" ] || ! grep -q 'configDefaultOperation: config.default_operation' "$handler" || ! grep -q 'defaultOperation: "append"' "$handler"; then
        log_high "TYPE-021: update_issue does not pass the workflow default operation with an append fallback"
        failed=1
    fi
    if [ ! -f "$helpers" ] || ! grep -qE 'item\.operation \|\| configDefaultOperation \|\| defaultOperation' "$helpers"; then
        log_high "TYPE-021: Body operation precedence is not agent operation, then workflow default, then fallback"
        failed=1
    elif ! sed -n '/item\.body !== undefined && canUpdateBody/,+2p' "$helpers" | grep -q 'resolvedOperation'; then
        log_high "TYPE-021: Body operation is not limited to enabled body updates with a supplied body"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-021: update-issue operation is validated and resolved as agent, workflow default, then append"
    fi
}
check_update_issue_default_operation

# SEC-014: Fail-Closed Safe-Output Invocation Authorization (Section 5.2 "Safe-output invocation authorization", v1.30.0-1.31.0)
# `safe-outputs.authorization` requires an HTTPS endpoint (no credentials/query/fragment) and audience;
# conflicting authorities MUST fail compilation; builtin diagnostics are exempt from global inheritance only.
# Staged mode MUST short-circuit as `skipped_staged` before OIDC/authority requests. Requests are bounded
# (64 KiB request, 8 KiB response, 10 s per HTTP request, 20 s total, validity <= 30 s with >= 2 s remaining),
# redirects block execution, and the companion TypeSpec definition describes the decision endpoint.
# v1.31.0: top-level `job_id` sits outside `request_digest`; W3C `traceparent` and
# `baggage: cicd.pipeline.task.name=<encodeURIComponent(job)>` carry diagnostic correlation only.
echo "Running SEC-014: Fail-Closed Safe-Output Invocation Authorization..."
check_safe_output_invocation_authorization() {
    local spec="docs/src/content/docs/specs/safe-outputs-specification.md"
    local compiler="pkg/workflow/safeoutputs/safe_outputs_authorization.go"
    local rules="pkg/workflow/safeoutputs/authorization.go"
    local parser="pkg/workflow/safeoutputs/base.go"
    local client="actions/setup/js/safe_output_authorization.cjs"
    local gate="actions/setup/js/safe_output_authorization_gate.cjs"
    local correlation="actions/setup/js/service_correlation.cjs"
    local typespec="docs/src/content/docs/specs/safe-output-authorization.tsp"
    local failed=0
    local implementation_missing=0
    local f

    if ! grep -qF '#### Safe-output invocation authorization' "$spec"; then
        log_high "SEC-014: Specification is missing the safe-output invocation authorization section"
        failed=1
    fi
    for f in "$compiler" "$rules" "$parser" "$client" "$gate" "$correlation"; do
        if [ ! -f "$f" ]; then
            log_critical "SEC-014: Safe-output authorization implementation file missing: $f"
            failed=1
            implementation_missing=1
        fi
    done
    if [ ! -f "$typespec" ]; then
        log_medium "SEC-014: Companion TypeSpec definition for the authorization decision endpoint missing: $typespec"
        failed=1
    fi
    if [ $implementation_missing -ne 0 ]; then
        return
    fi

    # Compiler: HTTPS-only endpoint without credentials/query/fragment, conflicts fail compilation, builtin exemption
    if ! grep -qF 'u.Scheme != "https"' "$parser" || ! grep -qF 'u.User != nil' "$parser" || ! grep -qF 'u.Fragment != ""' "$parser"; then
        log_critical "SEC-014: Compiler does not reject non-HTTPS authorization endpoints or endpoints with credentials/fragments"
        failed=1
    fi
    if ! grep -qF 'conflicting safe-outputs authorization authorities across imports' "$compiler" || ! grep -qF 'local authorization conflicts with inherited global authority' "$rules"; then
        log_critical "SEC-014: Conflicting global/local/imported authorization authorities do not fail compilation"
        failed=1
    fi
    if ! grep -qF 'builtin-exempt' "$rules"; then
        log_high "SEC-014: Builtin diagnostics are not classified separately from global authorization inheritance"
        failed=1
    fi

    # Runtime client: staged isolation, fixed bounds, manual redirects (redirects block)
    local client_body gate_body
    client_body=$(sed -n '/^async function authorizePreparedInvocation(/,/^}/p' "$client")
    gate_body=$(sed -n '/^async function main(options = {})/,/^}/p' "$gate")
    if ! awk '
        /if \(staged === true\)/ { guard = NR }
        /return \{ state: "skipped_staged"/ { skipped = NR }
        /const config = configuration/ { config = NR }
        /buildServiceRequestHeaders/ { headers = NR }
        /await acquireToken/ { credential = NR }
        END { exit !(guard && skipped > guard && config > skipped && headers > config && credential > headers) }
    ' <<< "$client_body"; then
        log_critical "SEC-014: Authorization client does not short-circuit staged mode before correlation headers or credential requests"
        failed=1
    fi
    if ! awk '
        /if \(staged\)/ { guard = NR }
        /return \{ state: "skipped_staged"/ { skipped = NR }
        /const batch =/ { batch = NR }
        /claimIdentity\(/ { claim = NR }
        END { exit !(guard && skipped > guard && batch > skipped && claim > batch) }
    ' <<< "$gate_body"; then
        log_critical "SEC-014: Authorization gate does not short-circuit staged mode before loading invocations or Claims"
        failed=1
    fi
    local bound bound_name bound_value
    for bound in 'MAX_REQUEST_BYTES:65536' 'MAX_RESPONSE_BYTES:8192' 'HTTP_TIMEOUT_MS:10000' 'TOTAL_TIMEOUT_MS:20000' 'MIN_VALIDITY_MS:2000' 'MAX_VALIDITY_MS:30000'; do
        IFS=':' read -r bound_name bound_value <<< "$bound"
        if ! grep -qE "^[[:space:]]*const[[:space:]]+${bound_name}[[:space:]]*=[[:space:]]*${bound_value};[[:space:]]*$" "$client"; then
            log_high "SEC-014: Authorization client missing specified bound: ${bound_name} = ${bound_value}"
            failed=1
        fi
    done
    local oidc_request authority_request
    oidc_request=$(sed -n '/fetchImpl(url, { method: "GET"/,/);/p' "$client")
    authority_request=$(sed -n '/fetchImpl(config.endpoint, {/,/});/p' "$client")
    if ! grep -qF 'redirect: "manual"' <<< "$oidc_request"; then
        log_critical "SEC-014: OIDC credential request does not disable automatic redirects"
        failed=1
    fi
    if ! grep -qF 'redirect: "manual"' <<< "$authority_request"; then
        log_critical "SEC-014: Authorization decision request does not disable automatic redirects"
        failed=1
    fi
    if ! grep -qF 'response.redirected' "$client"; then
        log_critical "SEC-014: Authorization responses do not block on redirects"
        failed=1
    fi

    # v1.31.0: job_id outside request_digest, correlation headers
    if ! grep -qE 'request_digest: requestDigest, invocation, .*job_id: jobId' "$client"; then
        log_high "SEC-014: Authorization request does not carry top-level job_id outside the canonical invocation/request_digest"
        failed=1
    fi
    if ! grep -qF 'buildServiceRequestHeaders' "$client"; then
        log_medium "SEC-014: Authorization decision POST does not attach W3C trace correlation headers"
        failed=1
    fi
    if ! grep -qF 'cicd.pipeline.task.name' "$correlation" || ! grep -qF 'encodeURIComponent(jobId)' "$correlation"; then
        log_medium "SEC-014: Job baggage is not emitted as cicd.pipeline.task.name with encodeURIComponent sanitization"
        failed=1
    fi
    if ! grep -qF 'isValidTraceId(traceId) && isValidSpanId(spanId)' "$correlation"; then
        log_medium "SEC-014: traceparent is not omitted for invalid or incomplete trace context"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-014: Safe-output invocation authorization is HTTPS-only, conflict-checked, staged-isolated, bounded, redirect-blocking, and carries diagnostic-only job correlation"
    fi
}
check_safe_output_invocation_authorization

# IMP-006: Pull Request Review Target Authorization (Section 7.3 CRC-001-004, SPR-001-004, RRC-001-004)
# create_pull_request_review_comment, submit_pull_request_review and reply_to_pull_request_review_comment
# MUST default to target "triggering", ignore agent-supplied pull_request_number for triggering/fixed targets,
# and accept agent-selected pull requests only with target "*" (CRC/RRC: omission MUST fail the item).
echo "Running IMP-006: Pull Request Review Target Authorization..."
check_pr_review_target_authorization() {
    local spec="docs/src/content/docs/specs/safe-outputs-specification.md"
    local failed=0
    local entry type_name prefix handler target_var section n registry_path legacy_path triggering wildcard fixed

    for entry in \
        "create_pull_request_review_comment:CRC:actions/setup/js/create_pr_review_comment.cjs:commentTarget" \
        "submit_pull_request_review:SPR:actions/setup/js/submit_pr_review.cjs:targetConfig" \
        "reply_to_pull_request_review_comment:RRC:actions/setup/js/reply_to_pr_review_comment.cjs:replyTarget"; do
        IFS=':' read -r type_name prefix handler target_var <<< "$entry"
        section=$(awk -v hdr="#### Type: ${type_name}" '$0 == hdr {found=1; print; next} found && /^#### Type: / {exit} found {print}' "$spec")
        if [ -z "$section" ]; then
            log_high "IMP-006: Specification section missing for $type_name"
            failed=1
            continue
        fi
        if ! grep -qF '**Target Authorization**' <<< "$section"; then
            log_high "IMP-006: $type_name is missing a Target Authorization section"
            failed=1
        fi
        for n in 001 002 003 004; do
            if ! grep -qF "**${prefix}-${n}**" <<< "$section"; then
                log_high "IMP-006: $type_name is missing ${prefix}-${n} target authorization requirement"
                failed=1
            fi
        done
        if [ ! -f "$handler" ]; then
            log_high "IMP-006: Handler missing for $type_name: $handler"
            failed=1
            continue
        fi
        if ! grep -qE "^[[:space:]]*const ${target_var} = config\.target \|\| \"triggering\";[[:space:]]*$" "$handler"; then
            log_high "IMP-006: $handler does not default an omitted target to \"triggering\" (${prefix}-001)"
            failed=1
        fi
        if [ "$prefix" = "SPR" ]; then
            registry_path=$(sed -n '/async function handleWithRegistry/,/async function handleWithLegacyBuffer/p' "$handler")
            legacy_path=$(sed -n '/async function handleWithLegacyBuffer/,/async function setReviewContextOnBuffer/p' "$handler")
            if ! grep -qF 'const targetResult = resolveTarget({' <<< "$registry_path" ||
                ! grep -qF 'targetConfig,' <<< "$registry_path" ||
                ! grep -qF 'const prNum = targetResult.number;' <<< "$registry_path" ||
                ! grep -qF 'registry.getOrCreate(repo, prNum)' <<< "$registry_path" ||
                ! grep -qF 'pull_request_number: prNum' <<< "$registry_path"; then
                log_high "IMP-006: $handler does not resolve and propagate the configured target in the registry path (SPR-002-004)"
                failed=1
            fi
            if ! grep -qF 'const targetResult = resolveTarget({' <<< "$legacy_path" ||
                ! grep -qF 'targetConfig,' <<< "$legacy_path" ||
                ! grep -qF 'const prNum = targetResult.number;' <<< "$legacy_path" ||
                ! grep -qF 'setReviewContextOnBuffer(buffer, prNum, repo, repoParts, message)' <<< "$legacy_path"; then
                log_high "IMP-006: $handler does not resolve and propagate the configured target in the legacy path (SPR-002-004)"
                failed=1
            fi
        elif [ "$prefix" = "CRC" ]; then
            triggering=$(sed -n '/\/\/ Default behavior: use triggering PR/,/if (!pullRequestNumber)/p' "$handler")
            wildcard=$(sed -n '/if (commentTarget === "\*")/,/} else if (commentTarget && commentTarget !== "triggering")/p' "$handler")
            fixed=$(sed -n '/} else if (commentTarget && commentTarget !== "triggering")/,/\/\/ Default behavior: use triggering PR/p' "$handler")
            if ! grep -qF 'pullRequestNumber = effectivePayload.pull_request.number' <<< "$triggering" &&
                ! grep -qF 'pullRequestNumber = effectivePayload.issue.number' <<< "$triggering" ||
                grep -qF 'commentItem.pull_request_number' <<< "$triggering"; then
                log_high "IMP-006: $handler does not bind triggering targets to the triggering PR (CRC-001-003)"
                failed=1
            fi
            if ! grep -qF 'if (commentItem.pull_request_number)' <<< "$wildcard" ||
                ! grep -qF 'Target is "*" but no pull_request_number specified' <<< "$wildcard"; then
                log_high "IMP-006: $handler does not require pull_request_number for wildcard targets (CRC-004)"
                failed=1
            fi
            if ! grep -qF 'parseInt(commentTarget, 10)' <<< "$fixed" ||
                grep -qF 'commentItem.pull_request_number' <<< "$fixed"; then
                log_high "IMP-006: $handler does not bind fixed targets to configured target (CRC-002-003)"
                failed=1
            fi
        else
            triggering=$(sed -n '/if (replyTarget === "triggering")/,/} else if (replyTarget === "\*")/p' "$handler")
            wildcard=$(sed -n '/} else if (replyTarget === "\*")/,/\/\/ Explicit PR number in target/p' "$handler")
            fixed=$(sed -n '/\/\/ Explicit PR number in target/,/\/\/ Apply required-labels/p' "$handler")
            if ! grep -qF 'targetPRNumber = triggeringPRNumber' <<< "$triggering" ||
                grep -qF 'item.pull_request_number' <<< "$triggering"; then
                log_high "IMP-006: $handler does not bind triggering targets to the triggering PR (RRC-001-003)"
                failed=1
            fi
            if ! grep -qF 'targetPRNumber = item.pull_request_number' <<< "$wildcard" ||
                ! grep -qF 'if (!targetPRNumber)' <<< "$wildcard" ||
                ! grep -qF 'pull_request_number is required when target is' <<< "$wildcard"; then
                log_high "IMP-006: $handler does not require pull_request_number for wildcard targets (RRC-004)"
                failed=1
            fi
            if ! grep -qF 'targetPRNumber = parseInt(replyTarget, 10)' <<< "$fixed" ||
                grep -qF 'item.pull_request_number' <<< "$fixed"; then
                log_high "IMP-006: $handler does not bind fixed targets to configured target (RRC-002-003)"
                failed=1
            fi
        fi
    done

    if [ $failed -eq 0 ]; then
        log_pass "IMP-006: Pull request review handlers specify and enforce CRC/SPR/RRC target authorization"
    fi
}
check_pr_review_target_authorization

# INT-003: URL Redaction Contract (Section 9 T2/T3 "URL redaction", GP3 allowed-domains, S2-S3, 2026-11-30)
# Domain filtering is always active: the compiler passes the effective allowlist through
# GH_AW_ALLOWED_DOMAINS and the sanitizer falls back to GitHub defaults. In covered regions
# (allowed-only by default; allowed-or-code-region preserves code), userinfo MUST be removed
# before authorization, bracketed IPv6 literals MUST be compared canonically, and disallowed
# destinations MUST become non-linking markers ((host/redacted), (redacted), [redacted-url]).
# Redacted tokens are logged to /tmp/gh-aw/redacted-urls.log. The legacy
# "[URL redacted: unauthorized domain]" marker and redacted-domains.log path were removed.
echo "Running INT-003: URL Redaction Contract..."
check_url_redaction_contract() {
    local core="actions/setup/js/sanitize_content_core.cjs"
    local failed=0

    if [ ! -f "$core" ]; then
        log_high "INT-003: Core sanitizer missing: $core (Section 9 T3)"
        return
    fi

    if ! grep -qF '"allowed-only"' "$core" || ! grep -qF '"allowed-or-code-region"' "$core"; then
        log_high "INT-003: Sanitizer does not define allowed-only and allowed-or-code-region URL policies (Section 9 T3)"
        failed=1
    fi
    if ! grep -q 'process.env.GH_AW_ALLOWED_DOMAINS' "$core"; then
        log_high "INT-003: Sanitizer does not read the effective allowlist from GH_AW_ALLOWED_DOMAINS (Section GP3)"
        failed=1
    fi
    if ! grep -qE 'GH_AW_ALLOWED_DOMAINS' pkg/workflow/compiler_safe_outputs_steps.go 2>/dev/null; then
        log_high "INT-003: Compiler does not pass the effective allowed-domains union to the safe-output sanitizer (Section GP3)"
        failed=1
    fi
    local protocols domains
    protocols=$(sed -n '/^function sanitizeUrlProtocols(/,/^}/p' "$core")
    domains=$(sed -n '/^function sanitizeUrlDomains(/,/^}/p' "$core")
    if ! grep -qF 'let normalized = s;' <<< "$protocols" ||
        ! grep -qF 'const httpsUrlRegex =' <<< "$domains" ||
        ! sed '/let normalized = s;/,$d' <<< "$protocols" | grep -qE '^[[:space:]]*s = stripUrlUserinfo\(s\);' ||
        ! sed '/const httpsUrlRegex =/,$d' <<< "$domains" | grep -qE '^[[:space:]]*s = stripUrlUserinfo\(s\);' ||
        ! sed '/const httpsUrlRegex =/,$d' <<< "$domains" | grep -qE '^[[:space:]]*s = stripProtocolRelativeUserinfo\(s\);'; then
        log_critical "INT-003: Sanitizer does not remove URL userinfo before host authorization (Section 9 T3)"
        failed=1
    fi
    if ! grep -qE 'function normalizeIPv6Hostname' "$core"; then
        log_high "INT-003: Sanitizer does not canonicalize bracketed IPv6 literals before comparison (Section 9 T3)"
        failed=1
    fi
    if ! grep -qF '/redacted)`' "$core" || ! grep -qF '"(redacted)"' "$core" || ! grep -qF '[redacted-url]' "$core"; then
        log_high "INT-003: Sanitizer does not emit the (host/redacted), (redacted), and [redacted-url] non-linking markers (Section 9 T3)"
        failed=1
    fi
    if ! grep -qF '/tmp/gh-aw/redacted-urls.log' "$core"; then
        log_medium "INT-003: Redacted-URL log does not default to /tmp/gh-aw/redacted-urls.log (Section 9 T3)"
        failed=1
    fi
    if grep -rqF -e 'URL redacted: unauthorized' -e 'redacted-domains.log' --include='*.cjs' --exclude='*.test.cjs' actions/setup/js 2>/dev/null; then
        log_medium "INT-003: Legacy [URL redacted: ...] marker or redacted-domains.log path still used (removed from Section 9 T3)"
        failed=1
    fi
    local evidence
    for evidence in actions/setup/js/sanitize_content.test.cjs actions/setup/js/sanitize_content_url_boundaries.test.cjs; do
        if [ ! -f "$evidence" ]; then
            log_medium "INT-003: Conformance evidence test missing: $evidence (Section 9 T3)"
            failed=1
        fi
    done

    if [ $failed -eq 0 ]; then
        log_pass "INT-003: Sanitizer implements URL policies, userinfo removal, IPv6 canonicalization, and non-linking redaction markers"
    fi
}
check_url_redaction_contract

# TYPE-022: required-author Pull Request Filters (Section 7.3 update_pull_request item 7,
# push_to_pull_request_branch item 4, v1.35.0)
# Both handlers MUST fetch the live pull request and evaluate required-author before any
# mutation. Comparison is case-insensitive against user.login; app/<slug> MUST require
# API user.type === "Bot" and login "<slug>[bot]". Mismatches are skipped (update) or fail
# before push (push_to_pull_request_branch).
echo "Running TYPE-022: required-author Pull Request Filters..."
check_required_author_filters() {
    local helpers="actions/setup/js/safe_output_helpers.cjs"
    local failed=0

    local matcher
    matcher=$(sed -n '/^function matchesRequiredAuthor/,/^}/p' "$helpers" 2>/dev/null || true)
    if [ -z "$matcher" ]; then
        log_high "TYPE-022: matchesRequiredAuthor not found in $helpers (v1.35.0)"
        return
    fi
    if ! grep -q 'toLowerCase' <<< "$matcher"; then
        log_high "TYPE-022: required-author comparison is not case-insensitive (v1.35.0)"
        failed=1
    fi
    if ! grep -qF 'type === "Bot"' <<< "$matcher" || ! grep -qF '[bot]' <<< "$matcher"; then
        log_critical "TYPE-022: app/<slug> does not require API user type Bot and login <slug>[bot] (v1.35.0)"
        failed=1
    fi

    local handler
    for handler in actions/setup/js/update_pull_request.cjs actions/setup/js/push_to_pull_request_branch.cjs; do
        if [ ! -f "$handler" ]; then
            log_high "TYPE-022: Handler missing: $handler"
            failed=1
            continue
        fi
        if ! grep -q 'required_author' "$handler"; then
            log_high "TYPE-022: $(basename "$handler") does not read the required-author filter (v1.35.0)"
            failed=1
        fi
    done
    if ! grep -qE 'checkRequiredFilter\(.*requiredAuthor\)' actions/setup/js/update_pull_request.cjs 2>/dev/null; then
        log_high "TYPE-022: update_pull_request does not evaluate required-author against the live pull request (v1.35.0)"
        failed=1
    fi
    if ! sed -n '/^async function checkRequiredFilter(/,/^}/p' "$helpers" |
        grep -A 3 -F 'if (requiredAuthor && !matchesRequiredAuthor(item.user, requiredAuthor)) {' |
        grep -qF 'return { success: false, skipped: true,'; then
        log_critical "TYPE-022: checkRequiredFilter does not skip mismatched required-author values (v1.35.0)"
        failed=1
    fi
    if ! grep -qF 'matchesRequiredAuthor(pullRequest.user, requiredAuthor)' actions/setup/js/push_to_pull_request_branch.cjs 2>/dev/null; then
        log_critical "TYPE-022: push_to_pull_request_branch does not evaluate required-author before push (v1.35.0)"
        failed=1
    fi
    if [ "$(grep -c '"required-author"' pkg/parser/schemas/main_workflow_schema.json 2>/dev/null)" -lt 2 ]; then
        log_medium "TYPE-022: Workflow schema does not declare required-author for both update-pull-request and push-to-pull-request-branch"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-022: update_pull_request and push_to_pull_request_branch enforce live required-author filters"
    fi
}
check_required_author_filters

# TYPE-023: set_issue_status Schema and Security Requirements (Section 7.3 set_issue_status, v1.34.0-1.36.0)
# The MCP tool requires status and disallows additional properties. Lifecycle transitions
# MUST be rejected with ERR_PERMISSION unless allow-close/allow-reopen authorize them;
# failures carry ERR_VALIDATION/ERR_PERMISSION/ERR_API; staged mode MUST NOT mutate.
echo "Running TYPE-023: set_issue_status Schema and Security..."
check_set_issue_status() {
    local handler="actions/setup/js/set_issue_status.cjs"
    local tools="actions/setup/js/safe_outputs_tools.json"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-023: set_issue_status handler missing: $handler"
        return
    fi
    if ! python3 - "$tools" <<'PY' >/dev/null 2>&1
import json, sys
with open(sys.argv[1]) as f:
    tools = json.load(f)
matches = [t for t in tools if t.get("name") == "set_issue_status"]
if len(matches) != 1:
    sys.exit(1)
schema = matches[0]["inputSchema"]
if not isinstance(schema["required"], list) or "status" not in schema["required"] or schema["additionalProperties"] is not False:
    sys.exit(1)
PY
    then
        log_high "TYPE-023: Cannot validate set_issue_status MCP schema in $tools (status required, additionalProperties false)"
        failed=1
    fi
    local close_guard='if (expected.state === "closed" && (current.state === "open" || current.state_reason !== expected.state_reason) && config.allow_close !== true)'
    local reopen_guard='if (current.state === "closed" && (expected.state === "open" || current.state_reason !== expected.state_reason) && config.allow_reopen !== true)'
    if ! grep -qF "$close_guard" "$handler" || ! grep -qF "$reopen_guard" "$handler"; then
        log_critical "TYPE-023: set_issue_status lifecycle transitions are not gated by allow-close/allow-reopen"
        failed=1
    fi
    if ! grep -A 1 -F "$close_guard" "$handler" | grep -qF 'throw new Error(`${ERR_PERMISSION}: Closing' ||
        ! grep -A 1 -F "$reopen_guard" "$handler" | grep -qF 'throw new Error(`${ERR_PERMISSION}: Reopening'; then
        log_high "TYPE-023: Unauthorized lifecycle transitions are not rejected with ERR_PERMISSION"
        failed=1
    fi
    local code
    for code in ERR_VALIDATION ERR_PERMISSION ERR_API; do
        if ! grep -q "$code" "$handler"; then
            log_medium "TYPE-023: set_issue_status does not use standardized error code $code"
            failed=1
        fi
    done
    if ! grep -q 'isStagedMode' "$handler"; then
        log_high "TYPE-023: set_issue_status does not honor staged mode"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-023: set_issue_status schema, lifecycle permissions, error codes, and staged mode conform"
    fi
}
check_set_issue_status

# TYPE-024: Experimental Opt-In issue-intent (Section 7 Experimental caution, 2026-11-23)
# Issue-intent metadata is disabled by default. Handlers MUST enable it only when
# issue-intent is explicitly true, and the compiler MUST flag it as experimental.
echo "Running TYPE-024: Experimental Opt-In issue-intent..."
check_issue_intent_opt_in() {
    local failed=0
    local handler
    for handler in add_labels assign_to_user assign_to_agent set_issue_type set_issue_field close_issue; do
        local file="actions/setup/js/${handler}.cjs"
        [ -f "$file" ] || continue
        if ! grep -qF 'config.issue_intent === true' "$file"; then
            log_high "TYPE-024: ${handler}.cjs does not require explicit issue-intent: true opt-in"
            failed=1
        fi
    done
    if grep -rqE 'issue_intent !== false|issue_intent \?\? true' --include='*.cjs' --exclude='*.test.cjs' actions/setup/js 2>/dev/null; then
        log_high "TYPE-024: A handler still treats issue-intent as enabled by default"
        failed=1
    fi
    if ! grep -qF '{"issue-intent", hasIssueIntentEnabled(' pkg/workflow/compiler_validators.go 2>/dev/null; then
        log_medium "TYPE-024: Compiler does not register issue-intent as an experimental feature warning"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-024: issue-intent is opt-in and flagged as experimental"
    fi
}
check_issue_intent_opt_in

# TYPE-025: create_project_status_update Default Max (Section 7.3 create_project_status_update, v1.33.0)
# The default max is 1 across configuration parsing, runtime validation, and handler execution.
echo "Running TYPE-025: create_project_status_update Default Max..."
check_project_status_update_default_max() {
    local failed=0
    if ! grep -qF 'config.Max = DefaultIntStr(1)' pkg/workflow/safeoutputs/create_project_status_update.go 2>/dev/null ||
        ! grep -qF 'ParseBase(configMap, &config.BaseSafeOutputConfig, 1)' pkg/workflow/safeoutputs/create_project_status_update.go 2>/dev/null; then
        log_medium "TYPE-025: Config parser does not default create-project-status-update max to 1"
        failed=1
    fi
    if ! awk '/"create_project_status_update"/{f=1} f&&/DefaultMax:/{print; exit}' pkg/workflow/safeoutputs/validation.go 2>/dev/null | grep -qE 'DefaultMax: 1,'; then
        log_medium "TYPE-025: Runtime validation config does not default create_project_status_update max to 1"
        failed=1
    fi
    if ! grep -qE 'config\.max \|\| 1[[:space:]]*;' actions/setup/js/create_project_status_update.cjs 2>/dev/null; then
        log_medium "TYPE-025: Handler does not default create_project_status_update max to 1"
        failed=1
    fi
    if [ $failed -eq 0 ]; then
        log_pass "TYPE-025: create_project_status_update defaults to max 1 in parser, validator, and handler"
    fi
}
check_project_status_update_default_max

# EXEC-003: Missing-Terminal report_incomplete Suppression Scope (Section 7.2 report_incomplete, v1.36.0)
# Conclusion MAY suppress a collector-synthesized report_incomplete only when it is the sole
# output, trusted collector metadata names missing_terminal_safe_output, the agent job
# succeeded (confirmed by job diagnostics without redaction failure), and PR closure plus
# head deletion are confirmed during the run. Agent-emitted reports MUST still fail.
echo "Running EXEC-003: Missing-Terminal report_incomplete Suppression Scope..."
check_missing_terminal_suppression() {
    local file="actions/setup/js/handle_agent_failure.cjs"
    local failed=0

    if [ ! -f "$file" ]; then
        log_high "EXEC-003: Conclusion failure handler missing: $file"
        return
    fi
    local block
    block=$(awk '/let deletedPRHeadMissingCompletion = false/{f=1} f{print} f&&/skipping missing completion failure/{exit}' "$file")
    if [ -z "$block" ]; then
        log_low "EXEC-003: No missing-terminal suppression found (suppression is optional; failure handling is preserved)"
        return
    fi
    if ! python3 -c '
import re, sys
block = sys.stdin.read()
outer = r"""agentConclusion === "success" &&
collectorEmptyOutputCause === "missing_terminal_safe_output" &&
agentOutputResult.collectorFailureCause === "missing_terminal_safe_output" &&
agentOutputResult.items?.length === 1 &&
reportIncompleteItems.length === 1 &&
reportIncompleteItems[0].reason === collectorEmptyOutputCause &&
!modelEndpointMismatchError &&
!modelNotSupportedError &&
(await isDeletedPRHeadDuringRun())"""
inner = """!failureDiagnostics.attributionUnavailable && failureDiagnostics.agentConclusion === "success" && !failureDiagnostics.secretRedactionFailed"""
pattern = r"if\s*\(\s*" + r"\s+".join(map(re.escape, outer.split())) + r"\s*\)\s*\{\s*failureDiagnostics \?\?= await getFailedAgentDiagnostics\(\);\s*if\s*\(\s*" + r"\s+".join(map(re.escape, inner.split())) + r"\s*\)\s*\{\s*deletedPRHeadMissingCompletion = true;"
sys.exit(0 if re.search(pattern, block) else 1)
' <<< "$block"; then
        log_critical "EXEC-003: Missing-terminal suppression does not require the complete collector, success, diagnostics and PR-deletion predicate (v1.36.0)"
        failed=1
    fi
    if ! grep -qF 'head_ref_deleted' "$file"; then
        log_high "EXEC-003: PR head deletion is not confirmed from head_ref_deleted events (v1.36.0)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "EXEC-003: Missing-terminal report_incomplete suppression is narrowly scoped to confirmed PR head deletion"
    fi
}
check_missing_terminal_suppression

# TYPE-026: create_issue_artifact Handler (Section 7.3 create_issue_artifact, v1.39.4)
# Experimental opt-in handler: registered and Abort-classified, max bounded to 1-5,
# issue-only target (no pull requests), POST /issues/{n}/artifacts with API version
# 2026-03-10, no retry of an indeterminate POST, and compiler-required AI threat detection.
echo "Running TYPE-026: create_issue_artifact Handler..."
check_create_issue_artifact_handler() {
    local handler="actions/setup/js/create_issue_artifact.cjs"
    local helper="actions/setup/js/issue_artifacts.cjs"
    local manager="actions/setup/js/safe_output_handler_manager.cjs"
    local constants="actions/setup/js/constants.cjs"
    local validators="pkg/workflow/compiler_validators.go"
    local failed=0

    if [ ! -f "$handler" ] || [ ! -f "$helper" ]; then
        log_high "TYPE-026: create_issue_artifact handler or helper missing ($handler, $helper)"
        return
    fi

    if [ ! -f "$manager" ] || ! grep -qE 'create_issue_artifact: "\./create_issue_artifact\.cjs"' "$manager"; then
        log_high "TYPE-026: create_issue_artifact is not registered in the handler manager"
        failed=1
    elif ! sed -n '/THREAT_WARNING_ABORT_TYPES = new Set(\[/,/\]);/p' "$manager" | grep -q '"create_issue_artifact"'; then
        log_high "TYPE-026: create_issue_artifact is not classified as an Abort type for warn-mode threat detection"
        failed=1
    fi

    if ! grep -qE 'max < 1 \|\| max > 5' "$helper"; then
        log_high "TYPE-026: create_issue_artifact max is not bounded to 1-5"
        failed=1
    fi

    if ! grep -qE 'issue\.pull_request' "$handler"; then
        log_critical "TYPE-026: create_issue_artifact does not reject pull request targets before attaching artifacts"
        failed=1
    fi

    if ! grep -qF 'POST /repos/{owner}/{repo}/issues/{issue_number}/artifacts' "$helper" || ! grep -qE 'X-GitHub-Api-Version.*GITHUB_API_VERSION' "$helper" || ! grep -qE 'GITHUB_API_VERSION = "2026-03-10"' "$constants"; then
        log_high "TYPE-026: Issue artifact creation does not POST to /issues/{n}/artifacts with API version 2026-03-10"
        failed=1
    fi

    local create_fn
    create_fn=$(sed -n '/^async function createIssueArtifact(/,/^}/p' "$helper")
    if [ -z "$create_fn" ] || echo "$create_fn" | grep -q 'withRetry'; then
        log_critical "TYPE-026: Indeterminate create_issue_artifact POST may be retried"
        failed=1
    fi
    if ! grep -qE 'operation_outcome: "indeterminate"' "$handler"; then
        log_medium "TYPE-026: create_issue_artifact does not report indeterminate POST outcomes"
        failed=1
    fi

    if [ ! -f "$validators" ] || ! grep -qF 'create-issue-artifact requires threat detection with an AI engine' "$validators"; then
        log_high "TYPE-026: Compiler does not require AI-engine threat detection when create-issue-artifact is enabled"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-026: create_issue_artifact is registered, Abort-classified, issue-only, bounded, non-retrying, and gated on threat detection"
    fi
}
check_create_issue_artifact_handler

# TYPE-027: approve_workflow_run Revision-Bound Protected-File Validation (Section 7.3, v1.39.2)
# Approval MUST require a nonempty run.head_sha, bind every associated PR head to it
# before reading changed files, fail closed on incomplete or truncated evidence, and
# re-fetch each PR head after reading files and before the protection decision.
echo "Running TYPE-027: approve_workflow_run Revision-Bound Protected Files..."
check_approve_workflow_run_revision_binding() {
    local handler="actions/setup/js/approve_workflow_run.cjs"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-027: approve_workflow_run handler missing: $handler"
        return
    fi

    if ! grep -qE 'typeof runHeadSha !== "string" \|\| runHeadSha === ""' "$handler"; then
        log_critical "TYPE-027: approve_workflow_run does not require a nonempty run.head_sha"
        failed=1
    fi

    if ! grep -qE 'headSha !== runHeadSha' "$handler"; then
        log_critical "TYPE-027: approve_workflow_run does not bind pull request heads to run.head_sha before file validation"
        failed=1
    fi

    if ! grep -qE 'verifiedHeadSha !== runHeadSha' "$handler"; then
        log_critical "TYPE-027: approve_workflow_run does not re-fetch pull request heads after reading files"
        failed=1
    fi

    # Completeness: either a paginated listing checked against changed_files with
    # rename sources, or pinned recursive trees that reject truncated results.
    if ! { grep -qE 'previous_filename' "$handler" && grep -qE 'changed_files' "$handler"; } && ! grep -qE 'truncated !== false' "$handler"; then
        log_critical "TYPE-027: approve_workflow_run does not fail closed on incomplete or truncated changed-file evidence"
        failed=1
    fi

    local verify_line protect_line
    verify_line=$(grep -nE 'verifiedHeadSha !== runHeadSha' "$handler" | head -1 | cut -d: -f1)
    protect_line=$(grep -nE 'checkFileProtectionPostApply\(files' "$handler" | head -1 | cut -d: -f1)
    if [ -z "$verify_line" ] || [ -z "$protect_line" ] || [ "$verify_line" -gt "$protect_line" ]; then
        log_high "TYPE-027: approve_workflow_run head re-verification does not precede the protected-file decision"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-027: approve_workflow_run binds protected-file validation to run.head_sha and fails closed on incomplete evidence"
    fi
}
check_approve_workflow_run_revision_binding

# TYPE-028: add_labels Additive Issue-Intent Mutation (Section 7.3 add_labels, v1.39.1)
# Issue-intent label metadata MUST use the additive GraphQL addLabelsToLabelable mutation,
# not updateIssue with label merge/recovery.
echo "Running TYPE-028: add_labels Additive Issue-Intent Mutation..."
check_add_labels_additive_intent() {
    local handler="actions/setup/js/add_labels.cjs"

    if [ ! -f "$handler" ]; then
        log_high "TYPE-028: add_labels handler missing: $handler"
        return
    fi
    if ! grep -qE 'addLabelsToLabelable\(input:' "$handler"; then
        log_high "TYPE-028: add_labels issue-intent metadata does not use the additive addLabelsToLabelable mutation"
    elif grep -qE '\bupdateIssue\(input:' "$handler"; then
        log_high "TYPE-028: add_labels still applies labels through the non-additive updateIssue mutation"
    else
        log_pass "TYPE-028: add_labels issue-intent metadata uses the additive addLabelsToLabelable mutation"
    fi
}
check_add_labels_additive_intent

# SEC-015: Discussion Target Policy (Section 7.3 update_discussion/close_discussion, v1.39.4)
# Only target "*" honors message discussion_number (and temporary-ID deferral);
# triggering targets use the shared invocation-context resolver and are frozen
# before external authorization; egress rejects triggering ops without context.
echo "Running SEC-015: Discussion Target Policy..."
check_discussion_target_policy() {
    local helpers="actions/setup/js/update_context_helpers.cjs"
    local manager="actions/setup/js/safe_output_handler_manager.cjs"
    local backend="actions/setup/js/safe_outputs_handlers.cjs"
    local failed=0

    local resolver
    resolver=$(sed -n '/^function resolveDiscussionTarget(/,/^}/p' "$helpers" 2>/dev/null)
    if [ -z "$resolver" ]; then
        log_critical "SEC-015: Shared resolveDiscussionTarget missing from $helpers"
        return
    fi

    # discussion_number may only be read in the wildcard branch.
    local non_wildcard
    non_wildcard=$(echo "$resolver" | awk '/if \(target === "\*"\)/{skip=1} skip&&/^  }$/{skip=0; next} !skip{print}')
    if echo "$non_wildcard" | grep -q 'discussion_number'; then
        log_critical "SEC-015: Fixed or triggering discussion targets honor message discussion_number"
        failed=1
    fi
    if ! echo "$resolver" | grep -q 'resolveInvocationContext(' || ! echo "$resolver" | grep -q 'discussionTarget'; then
        log_high "SEC-015: Triggering discussion target does not use the shared invocation-context resolver and frozen snapshot"
        failed=1
    fi

    local h
    for h in update_discussion close_discussion; do
        if ! grep -q 'resolveDiscussionTarget(' "actions/setup/js/$h.cjs" 2>/dev/null; then
            log_high "SEC-015: $h does not use the shared discussion target policy"
            failed=1
        fi
    done

    if ! grep -qE 'if \(configuredTarget !== "\*"\) return \[\];' "$manager" || ! grep -qE 'discussion_target: discussionTarget' "$manager"; then
        log_high "SEC-015: Handler manager does not restrict discussion temporary-ID deferral to wildcard targets or freeze triggering resolution"
        failed=1
    fi

    if ! grep -qE "configure (update|close)-discussion: target: '\*'" "$backend"; then
        log_medium "SEC-015: MCP egress does not reject triggering discussion operations without discussion context"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-015: Discussion handlers honor message targets only for wildcard and freeze triggering resolution"
    fi
}
check_discussion_target_policy

# SEC-016: dispatch_repository Destination Authorization (Section 7.3 dispatch_repository, v1.39.4)
# Destinations MUST be concrete owner/repo slugs authorized case-insensitively against the
# configured repository plus allowed_repositories, failing closed with E001/E004; aw_context
# MUST be compiler-managed and not replaceable by agent inputs.
echo "Running SEC-016: dispatch_repository Destination Authorization..."
check_dispatch_repository_authorization() {
    local handler="actions/setup/js/dispatch_repository.cjs"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "SEC-016: dispatch_repository handler missing: $handler"
        return
    fi
    if ! grep -qE 'validateTargetRepo\(targetRepoSlug\.toLowerCase\(\)' "$handler"; then
        log_critical "SEC-016: dispatch_repository does not authorize destinations case-insensitively before dispatch"
        failed=1
    fi
    if ! grep -qE 'E004: \$\{repoValidation\.error\}' "$handler"; then
        log_high "SEC-016: Unauthorized dispatch destinations do not fail with E004"
        failed=1
    fi
    if ! grep -qE 'Invalid repository slug' "$handler"; then
        log_high "SEC-016: Malformed dispatch destination slugs are not rejected with E001"
        failed=1
    fi
    if ! grep -qE 'clientPayload\["aw_context"\] = buildAwContext\(\)' "$handler"; then
        log_high "SEC-016: dispatch_repository does not inject compiler-managed aw_context over agent inputs"
        failed=1
    fi

    local auth_line dispatch_line
    auth_line=$(grep -nE 'validateTargetRepo\(' "$handler" | head -1 | cut -d: -f1)
    dispatch_line=$(grep -nE 'createDispatchEvent' "$handler" | head -1 | cut -d: -f1)
    if [ -z "$auth_line" ] || [ -z "$dispatch_line" ] || [ "$auth_line" -gt "$dispatch_line" ]; then
        log_critical "SEC-016: dispatch_repository repository authorization does not precede createDispatchEvent"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-016: dispatch_repository authorizes concrete destinations case-insensitively and fails closed"
    fi
}
check_dispatch_repository_authorization

# SEC-017: Runtime Secret Publication Boundary (Section 9, v1.39.0)
# Covered reports, manifests, summaries, and diagnostics MUST reuse redact_secrets.cjs,
# which MUST treat GitHub App installation tokens as variable-length (classic and
# stateless ghs_ forms with dots, underscores, and hyphens).
echo "Running SEC-017: Runtime Secret Publication Boundary..."
check_runtime_secret_publication_boundary() {
    local shared="actions/setup/js/redact_secrets.cjs"
    local failed=0

    if [ ! -f "$shared" ]; then
        log_critical "SEC-017: Shared redaction runtime missing: $shared"
        return
    fi
    if ! grep -qE 'ghs_\[0-9A-Za-z\._-\]' "$shared"; then
        log_high "SEC-017: Shared redaction does not cover stateless GitHub App installation tokens"
        failed=1
    fi

    local consumer
    for consumer in safe_output_manifest safe_output_summary diagnostic_sanitization pi_provider_error durable_files; do
        if [ -f "actions/setup/js/$consumer.cjs" ] && ! grep -qF 'require("./redact_secrets.cjs")' "actions/setup/js/$consumer.cjs"; then
            log_high "SEC-017: $consumer.cjs does not reuse the shared redact_secrets.cjs matcher"
            failed=1
        fi
    done

    if [ $failed -eq 0 ]; then
        log_pass "SEC-017: Covered publication paths reuse the shared redaction runtime, including stateless installation tokens"
    fi
}
check_runtime_secret_publication_boundary

# INT-004: Email Autolink Neutralization (Section 9 S2-S3, v1.38.1)
# Sanitization MUST replace @ with (at) in bare and angle-bracketed email autolinks,
# regardless of mention mode or domain allowlist, preserving HTTPS destinations.
echo "Running INT-004: Email Autolink Neutralization..."
check_email_autolink_neutralization() {
    local core="actions/setup/js/sanitize_content_core.cjs"
    local failed=0

    if [ ! -f "$core" ]; then
        log_high "INT-004: Sanitizer core missing: $core"
        return
    fi
    if ! grep -qF '"(at)"' "$core"; then
        log_critical "INT-004: Sanitizer does not neutralize email autolinks by replacing @ with (at)"
        failed=1
    fi
    if ! grep -qE 'function (isEmailAutolinkAt|angleBracketEmailStart)\(' "$core"; then
        log_high "INT-004: Sanitizer does not detect bare and angle-bracketed GFM email autolinks"
        failed=1
    fi
    if ! grep -rqE 'example\.(com|invalid)' actions/setup/js/sanitize_content*.test.cjs 2>/dev/null || ! grep -rqF '(at)' actions/setup/js/sanitize_content*.test.cjs 2>/dev/null; then
        log_medium "INT-004: No sanitizer regression tests cover email autolink neutralization"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "INT-004: Bare and angle-bracketed email autolinks are neutralized with (at)"
    fi
}
check_email_autolink_neutralization

# CFG-002: create-pull-request Caution Review Credentials (Section 7.3 create_pull_request, v1.39.4)
# Optional review credentials MUST configure exactly one of github-token or github-app and
# be used only for the automated REQUEST_CHANGES caution review; unavailable configured
# credentials MUST fail rather than fall back silently.
echo "Running CFG-002: create-pull-request Caution Review Credentials..."
check_caution_review_credentials() {
    local validation="pkg/workflow/safe_outputs_validation.go"
    local handler="actions/setup/js/create_pull_request.cjs"
    local failed=0

    if [ ! -f "$validation" ] || ! grep -qE 'hasToken == \(review\.GitHubApp != nil\)' "$validation"; then
        log_high "CFG-002: Compiler does not require exactly one of review.github-token or review.github-app"
        failed=1
    fi
    if [ ! -f "$handler" ] || ! grep -qF 'Configured caution review credentials are unavailable' "$handler"; then
        log_high "CFG-002: Configured caution review credentials do not fail closed when unavailable"
        failed=1
    elif ! grep -qE 'reviewClient\.rest\.pulls\.createReview\(requestChangesParams\)' "$handler"; then
        log_high "CFG-002: Caution REQUEST_CHANGES review is not published with the review identity"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "CFG-002: Caution review credentials are exclusive, scoped to REQUEST_CHANGES, and fail closed"
    fi
}
check_caution_review_credentials

# TYPE-029: Opt-In Fresh Review Snapshot (Section 7.0.4 RFS-001..RFS-012, v1.40.0)
# require-fresh-snapshot MUST default to false, bind head/base SHAs to the triggering
# pull_request/pull_request_target event, reject conflicting commit-id pins, reread the PR
# with no-cache semantics before every publication attempt, skip stale/duplicate snapshots
# with stale_review_snapshot/duplicate_review_snapshot, bound duplicate lookup to ten pages,
# sanitize lookalike markers, and reject jobs.agent.continue-on-error: true.
echo "Running TYPE-029: Opt-In Fresh Review Snapshot..."
check_fresh_review_snapshot() {
    local snapshot="actions/setup/js/pr_review_snapshot.cjs"
    local buffer="actions/setup/js/pr_review_buffer.cjs"
    local augmentation="pkg/workflow/compiler_builtin_job_augmentation.go"
    local schema="pkg/parser/schemas/main_workflow_schema.json"
    local failed=0

    if [ ! -f "$snapshot" ]; then
        log_high "TYPE-029: Fresh review snapshot helper missing: $snapshot"
        return
    fi

    # RFS-001: opt-in configuration for both review handlers
    for cfg in pkg/workflow/safeoutputs/create_pr_review_comment.go pkg/workflow/safeoutputs/submit_pr_review.go; do
        if [ ! -f "$cfg" ] || ! grep -q 'require-fresh-snapshot' "$cfg"; then
            log_medium "TYPE-029: $cfg does not parse require-fresh-snapshot (RFS-001)"
            failed=1
        fi
    done
    if [ ! -f "$schema" ] || [ "$(grep -c '"require-fresh-snapshot"' "$schema")" -lt 2 ]; then
        log_medium "TYPE-029: Schema does not declare require-fresh-snapshot for both review handlers (RFS-001)"
        failed=1
    fi
    # RFS-002: event-derived binding
    if ! grep -q '"pull_request", "pull_request_target"' "$snapshot" || ! grep -q 'base?.sha' "$snapshot"; then
        log_high "TYPE-029: Snapshot is not bound to triggering pull_request event head/base SHAs (RFS-002)"
        failed=1
    fi
    # RFS-003: commit-id consistency
    if ! grep -q 'commit-id does not match the triggering head SHA' "$snapshot"; then
        log_high "TYPE-029: Conflicting commit-id does not fail closed (RFS-003)"
        failed=1
    fi
    # RFS-004: no-cache last read before publication
    if ! sed -n '/^  async function assertFresh()/,/^  }/p' "$snapshot" | grep -qE 'cache-control.*no-cache'; then
        log_high "TYPE-029: Pull request is not reread with no-cache semantics before publication (RFS-004)"
        failed=1
    fi
    if ! sed -n '/^  async function assertPublishable()/,/^  }/p' "$snapshot" | grep -qF 'await assertFresh();'; then
        log_high "TYPE-029: Publication check does not reread snapshot freshness (RFS-004)"
        failed=1
    fi
    if [ ! -f "$buffer" ] || ! sed -n '/^    async function writeReviewWithRetry(/,/^    }/p' "$buffer" | grep -qF 'await snapshot.assertPublishable();'; then
        log_high "TYPE-029: Review buffer does not verify snapshot freshness before publication (RFS-004)"
        failed=1
    fi
    # RFS-005/RFS-008: stale and duplicate outcomes
    if ! grep -q 'stale_review_snapshot' "$snapshot" || ! grep -q 'duplicate_review_snapshot' "$snapshot"; then
        log_high "TYPE-029: Missing stale_review_snapshot or duplicate_review_snapshot outcome (RFS-005/RFS-008)"
        failed=1
    fi
    # RFS-007: bounded duplicate detection with submitted states and authenticated identity
    if ! grep -qE 'MAX_REVIEW_PAGES = 10\b' "$snapshot" || ! grep -q 'DISMISSED' "$snapshot" || ! grep -q 'submitted_at' "$snapshot" || ! grep -qE 'getAuthenticated|viewer \{ login \}' "$snapshot"; then
        log_high "TYPE-029: Duplicate detection is not bounded to ten pages or does not check submitted state/identity (RFS-007)"
        failed=1
    fi
    # RFS-009: lookalike marker sanitization
    if ! grep -q 'stripReviewSnapshotMarkers' "$snapshot" || [ ! -f "$buffer" ] || ! grep -q 'stripReviewSnapshotMarkers(' "$buffer"; then
        log_high "TYPE-029: Agent-supplied lookalike snapshot markers are not sanitized (RFS-009)"
        failed=1
    fi
    # RFS-012: continue-on-error incompatibility
    if [ ! -f "$augmentation" ] || ! grep -q 'incompatible with require-fresh-snapshot' "$augmentation"; then
        log_high "TYPE-029: Compiler does not reject jobs.agent.continue-on-error with require-fresh-snapshot (RFS-012)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-029: Fresh review snapshot is opt-in, event-bound, rereads before publish, and reports stale/duplicate outcomes"
    fi
}
check_fresh_review_snapshot

# TYPE-030: comment_memory Code-Fence Marker with Legacy Reader (Section 7.3 comment_memory, v1.40.0)
# Persisted memory MUST use a code fence with info string gh-aw-comment-memory:<memory_id>;
# readers MUST also accept the legacy <gh-aw-comment-memory id="..."> wrapper. Only content
# within the fence or legacy wrapper is editable memory.
echo "Running TYPE-030: comment_memory Code-Fence Marker..."
check_comment_memory_code_fence() {
    local helpers="actions/setup/js/comment_memory_helpers.cjs"
    local writer="actions/setup/js/comment_memory.cjs"
    local setup="actions/setup/js/setup_comment_memory_files.cjs"
    local failed=0

    if [ ! -f "$helpers" ]; then
        log_high "TYPE-030: comment_memory helpers missing: $helpers"
        return
    fi
    if ! grep -qE 'function buildCodeFenceOpener' "$helpers" || ! grep -qF '${tag}:${memoryId}' "$helpers"; then
        log_high "TYPE-030: Managed comment memory discovery does not use a gh-aw-comment-memory:<memory_id> code fence"
        failed=1
    fi
    if [ ! -f "$writer" ] || ! sed -n '/^function buildCollapsedMemorySection(/,/^}/p' "$writer" | grep -qF 'type: "code_block", language: `${memoryTag}:${memoryID}`'; then
        log_high "TYPE-030: Managed comment memory is not written as a gh-aw-comment-memory:<memory_id> code fence"
        failed=1
    fi
    if ! grep -qF '<${tag} id="' "$helpers"; then
        log_high "TYPE-030: Reader does not accept the legacy <gh-aw-comment-memory id=...> wrapper"
        failed=1
    fi
    if [ ! -f "$setup" ] || ! grep -q 'extractCommentMemoryEntries' "$setup"; then
        log_medium "TYPE-030: Setup does not extract memory via the shared fence/legacy-aware helper"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-030: comment_memory writes code-fence markers and reads legacy wrappers"
    fi
}
check_comment_memory_code_fence

# TYPE-031: report_incomplete Canonical reason Field (Section 7.2 report_incomplete, v1.44.1)
# reason is the canonical required field; message is accepted only as an internal legacy
# synonym normalized to reason, with canonical reason taking precedence when both are supplied.
# x-synonyms is internal schema metadata and MUST NOT be exposed in public schemas.
echo "Running TYPE-031: report_incomplete Canonical reason Field..."
check_report_incomplete_reason_synonym() {
    local tools_json="actions/setup/js/safe_outputs_tools.json"
    local args_helper="actions/setup/js/safe_outputs_mcp_arguments.cjs"
    local failed=0

    if [ ! -f "$tools_json" ] || [ ! -f "$args_helper" ]; then
        log_high "TYPE-031: Missing $tools_json or $args_helper"
        return
    fi
    if ! python3 - "$tools_json" >/dev/null 2>&1 <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as schema_file:
    tools = json.load(schema_file)
tool = next(tool for tool in tools if tool.get("name") == "report_incomplete")
schema = tool["inputSchema"]
properties = schema["properties"]
required = schema.get("required", [])
assert "reason" in properties and "reason" in required
assert "message" not in properties and "message" not in required
assert "message" in properties["reason"].get("x-synonyms", [])
PY
    then
        log_high "TYPE-031: report_incomplete must require reason and expose message only as an internal x-synonyms alias"
        failed=1
    fi
    # Canonical precedence: a synonym MUST NOT overwrite an already supplied canonical field.
    if ! grep -qF 'if (remappedArgs[mappedName] === undefined)' "$args_helper"; then
        log_high "TYPE-031: Synonym normalization may overwrite the canonical field (canonical reason must take precedence)"
        failed=1
    fi
    # x-synonyms MUST be stripped from public tool schemas served by both MCP transports.
    if ! sed -n '/^function stripInternalSafeOutputSchemaMetadata(/,/^}/p' "$args_helper" | grep -qF 'key === "x-synonyms"'; then
        log_high "TYPE-031: x-synonyms is not stripped from public safe-output tool schemas"
        failed=1
    fi
    for server in actions/setup/js/safe_outputs_mcp_server.cjs actions/setup/js/safe_outputs_mcp_server_http.cjs; do
        if [ ! -f "$server" ] || ! grep -q 'publicSafeOutputToolSchema(tool.name' "$server"; then
            log_high "TYPE-031: $server does not publish tools through publicSafeOutputToolSchema (x-synonyms exposure risk)"
            failed=1
        fi
    done

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-031: report_incomplete uses canonical reason with internal-only message synonym"
    fi
}
check_report_incomplete_reason_synonym

# TYPE-032: create_pull_request Inline Artifacts (Section 7.3 create_pull_request, v1.44.0)
# max-artifacts (0-5, default 0) gates the artifacts field; non-empty artifacts MUST be rejected
# when disabled. Compilation MUST require AI threat detection for opt-in inline artifacts.
# Publication MUST require a success detection conclusion, the workflow repository, and a
# confirmed head SHA; failures are isolated per artifact; staged runs MUST NOT publish.
echo "Running TYPE-032: create_pull_request Inline Artifacts..."
check_create_pull_request_inline_artifacts() {
    local handler="actions/setup/js/create_pull_request.cjs"
    local validators="pkg/workflow/compiler_validators.go"
    local registry="pkg/workflow/safeoutputs/safe_outputs_handler_registry_pull_requests.go"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-032: create_pull_request handler missing: $handler"
        return
    fi
    if [ ! -f "$registry" ] || ! grep -q 'EffectiveMaxArtifacts()' "$registry"; then
        log_high "TYPE-032: Handler config does not emit effective max-artifacts limit"
        failed=1
    fi
    if ! grep -q 'artifacts are disabled by max-artifacts' "$handler" || ! grep -q 'length > maxArtifacts' "$handler"; then
        log_high "TYPE-032: create_pull_request does not reject artifacts exceeding max-artifacts (or when disabled)"
        failed=1
    fi
    if [ ! -f "$validators" ] || ! grep -A2 'EffectiveMaxArtifacts() > 0' "$validators" | grep -q 'requires threat detection'; then
        log_high "TYPE-032: Compiler does not require AI threat detection for opt-in inline pull request artifacts"
        failed=1
    fi
    local publisher
    publisher=$(sed -n '/^async function publishCreatedPullRequestArtifacts(/,/^}/p' "$handler")
    if [ -z "$publisher" ]; then
        log_high "TYPE-032: publishCreatedPullRequestArtifacts not found in $handler"
        failed=1
    else
        if ! echo "$publisher" | grep -qF 'detectionConclusion !== "success"'; then
            log_critical "TYPE-032: Inline artifact publication does not require a success threat detection conclusion"
            failed=1
        fi
        if ! echo "$publisher" | grep -q 'only supported in the workflow repository'; then
            log_high "TYPE-032: Inline artifact publication is not restricted to the workflow repository"
            failed=1
        fi
        if ! echo "$publisher" | grep -q 'head commit is unavailable'; then
            log_high "TYPE-032: Inline artifact publication does not require a confirmed pull request head"
            failed=1
        fi
        if ! echo "$publisher" | grep -qF 'results.push({ name, success: false, error: "artifact publication failed" });'; then
            log_medium "TYPE-032: Inline artifact failures may not be isolated per artifact"
            failed=1
        fi
    fi
    if ! python3 - "$handler" >/dev/null 2>&1 <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
start = source.find("// If in staged mode, emit step summary instead of creating PR")
end = source.find("// Extract title, body", start)
if start < 0 or end < 0:
    raise SystemExit(1)
preview = source[start:end]
staged_return = preview.find("return { success: true, staged: true")
create = source.find("createOrUpdatePullRequest(", start)
publish = source.find("publishCreatedPullRequestArtifacts(", start)
if "if (isStaged)" not in preview or staged_return < 0:
    raise SystemExit(1)
if create < 0 or publish < 0 or staged_return >= create - start or staged_return >= publish - start:
    raise SystemExit(1)
PY
    then
        log_high "TYPE-032: Normal staged preview does not return before pull request creation and artifact publication"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-032: create_pull_request inline artifacts are opt-in, detection-gated, and isolated per artifact"
    fi
}
check_create_pull_request_inline_artifacts

# SEC-018: Unsigned Pushes from Runtime Checkouts (Section 7.3 "Unsigned Pushes from Runtime Checkouts", v1.44.0)
# With signed-commits: false, pushes from manifest-identified runtime checkouts MUST use the PR
# API credential unless an explicit or destination-scoped checkout credential exists; MUST verify
# selected path and effective fetch/push origin; MUST fail closed without a PR credential; MUST
# disable HTTP redirects; MUST NOT persist Git configuration; MUST reject LFS-enabled checkouts.
echo "Running SEC-018: Unsigned Pushes from Runtime Checkouts..."
check_runtime_checkout_unsigned_push() {
    local helper="actions/setup/js/git_auth_helpers.cjs"
    local signed="actions/setup/js/push_signed_commits.cjs"
    local failed=0

    if [ ! -f "$helper" ]; then
        log_high "SEC-018: Git auth helper missing: $helper"
        return
    fi
    local fn
    fn=$(sed -n '/^async function pushWithRuntimeCheckoutToken(/,/^}/p' "$helper")
    if [ -z "$fn" ]; then
        log_high "SEC-018: pushWithRuntimeCheckoutToken not found in $helper"
        return
    fi
    if ! echo "$fn" | grep -q 'runtime_selected' || ! echo "$fn" | grep -q 'scoped_push_credential' || ! echo "$fn" | grep -q 'explicit_push_credential'; then
        log_high "SEC-018: Runtime checkout push does not respect manifest runtime/explicit/scoped credential flags"
        failed=1
    fi
    if ! echo "$fn" | grep -qF 'fs.realpathSync(path.resolve(workspace, entry.path)) !== fs.realpathSync(cwd)' ||
        ! echo "$fn" | grep -qF 'resolveMappedCheckout(repo, entry.path)'; then
        log_high "SEC-018: Runtime checkout push does not verify that the manifest checkout maps to the selected working directory"
        failed=1
    fi
    if ! echo "$fn" | grep -qF '![destination, `${destination}.git`].includes(url.toLowerCase())' ||
        ! echo "$fn" | grep -qF -- '"--push"'; then
        log_high "SEC-018: Runtime checkout push does not verify selected path and effective fetch/push origin URLs"
        failed=1
    fi
    if ! echo "$fn" | grep -q 'if (!token) throw'; then
        log_critical "SEC-018: Missing PR API credential does not fail closed for runtime checkout pushes"
        failed=1
    fi
    if ! echo "$fn" | grep -q 'followRedirects=false'; then
        log_critical "SEC-018: Runtime checkout push does not disable HTTP redirects for the PR credential"
        failed=1
    fi
    if ! echo "$fn" | grep -q 'entry.lfs) throw'; then
        log_high "SEC-018: LFS-enabled runtime checkouts are not rejected when using the PR credential"
        failed=1
    fi
    if ! echo "$fn" | grep -q 'GIT_CONFIG_COUNT' || echo "$fn" | grep -qE '"config",[[:space:]]*"--(local|global)"'; then
        log_high "SEC-018: PR credential may be persisted to Git configuration (must be push-scoped via GIT_CONFIG_* env)"
        failed=1
    fi
    for consumer in "$signed" actions/setup/js/push_to_pull_request_branch.cjs; do
        if [ ! -f "$consumer" ] || ! grep -qE 'pushWithRuntimeCheckoutToken[[:space:]]*\(' "$consumer"; then
            log_high "SEC-018: $consumer does not route unsigned runtime checkout pushes through pushWithRuntimeCheckoutToken"
            failed=1
        fi
    done

    if [ $failed -eq 0 ]; then
        log_pass "SEC-018: Unsigned runtime checkout pushes verify origin, disable redirects, reject LFS, and fail closed"
    fi
}
check_runtime_checkout_unsigned_push

# TYPE-033: allowed-branches Path-Segment Glob Semantics (Sections 7.1/7.3, v1.43.1)
# Matching MUST be case-sensitive; * MUST NOT match "/", while ** MAY match across "/".
echo "Running TYPE-033: allowed-branches Path-Segment Glob Semantics..."
check_allowed_branches_glob_semantics() {
    local glob_helper="actions/setup/js/glob_pattern_helpers.cjs"
    local failed=0

    if [ ! -f "$glob_helper" ] || ! grep -q 'pathMode = true' "$glob_helper"; then
        log_high "TYPE-033: Glob helper missing or path mode is not the default: $glob_helper"
        return
    fi
    if ! grep -qF 'pathMode: true, caseSensitive: true' actions/setup/js/safe_outputs_handlers.cjs 2>/dev/null; then
        log_high "TYPE-033: create_pull_request allowed-branches matching is not case-sensitive path-segment glob"
        failed=1
    fi
    if ! grep -qF 'pathMode: true, caseSensitive: true' actions/setup/js/merge_pull_request.cjs 2>/dev/null; then
        log_high "TYPE-033: merge_pull_request allowed-branches matching is not case-sensitive path-segment glob"
        failed=1
    fi
    if command -v node >/dev/null 2>&1; then
        if ! node -e '
            const { globPatternToRegex } = require("./actions/setup/js/glob_pattern_helpers.cjs");
            const m = (p, s) => globPatternToRegex(p, { pathMode: true, caseSensitive: true }).test(s);
            const ok = m("*", "fix-foo") && !m("*", "fix/foo") && m("**", "fix/foo") && !m("fix-*", "FIX-foo");
            process.exit(ok ? 0 : 1);
        ' 2>/dev/null; then
            log_high "TYPE-033: Glob semantics violate spec (* must not cross /, ** may, matching case-sensitive)"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-033: allowed-branches uses case-sensitive path-segment glob semantics"
    fi
}
check_allowed_branches_glob_semantics

# TYPE-034: create_issue Initial Planning Status and Draft (Section 7.3 CIS1-CIS4, v1.43.0)
# Draft requires features.draft-issues: true; draft: true enforces Draft; draft: false rejects
# Draft; configured planning-status conflicting with draft policy MUST be rejected at compile time;
# only open categories (backlog/planned/started) are valid initial statuses; Draft MUST be backlog;
# allowed-statuses enforced; ID 0 only valid for Draft.
echo "Running TYPE-034: create_issue Initial Planning Status and Draft..."
check_create_issue_planning_status() {
    local handler="actions/setup/js/create_issue.cjs"
    local helper="actions/setup/js/planning_status.cjs"
    local compiler="pkg/workflow/set_issue_status.go"
    local failed=0

    if [ ! -f "$handler" ] || [ ! -f "$helper" ]; then
        log_high "TYPE-034: Missing $handler or $helper"
        return
    fi
    if ! grep -qF 'config.draft === true ? "Draft"' "$handler"; then
        log_high "TYPE-034: draft: true does not enforce Draft over the agent selector (CIS1)"
        failed=1
    fi
    if ! grep -q 'Draft is not allowed with safe-outputs.create-issue.draft: false' "$handler"; then
        log_high "TYPE-034: draft: false does not reject a selected Draft status (CIS1)"
        failed=1
    fi
    if ! grep -q 'Draft requires features.draft-issues: true' "$helper"; then
        log_high "TYPE-034: Draft selection does not require features.draft-issues opt-in (CIS1)"
        failed=1
    fi
    if ! grep -qF 'new Set(["backlog", "planned", "started"])' "$helper" || ! grep -q 'initial && !OPEN_CATEGORIES.has' "$helper"; then
        log_high "TYPE-034: Initial planning status is not restricted to open categories (CIS2)"
        failed=1
    fi
    if ! grep -q 'must belong to the backlog category' "$helper"; then
        log_high "TYPE-034: Draft status is not required to belong to the backlog category (CIS2)"
        failed=1
    fi
    if ! grep -q 'not in the allowed list' "$helper"; then
        log_high "TYPE-034: allowed-statuses is not enforced against the resolved status (CIS2)"
        failed=1
    fi
    if ! grep -qF 'status.id === 0 && !draft' "$helper"; then
        log_medium "TYPE-034: Native ID 0 is not restricted to Draft (CIS2)"
        failed=1
    fi
    if [ ! -f "$compiler" ] || ! grep -q 'planning-status conflicts with draft' "$compiler"; then
        log_high "TYPE-034: Compiler does not reject planning-status conflicting with draft policy (CIS1)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-034: create_issue planning status enforces Draft opt-in, open categories, and allowlists"
    fi
}
check_create_issue_planning_status

# SCD-002: Confirmed Recovery of Unacknowledged Signed Publication (Section 7.3 SCD-004, v1.42.0)
# New signed GraphQL branch publications MUST carry a unique GH-AW-Publication-ID marker; only
# ambiguous (timeout/5xx/network) failures are reconciled; recovery MUST verify single exact
# parent, verified signature, and exact message; otherwise the outcome MUST be
# operation_outcome: "indeterminate" and the PR MUST NOT be created.
echo "Running SCD-002: Signed Publication Recovery (SCD-004)..."
check_signed_publication_recovery() {
    local signed="actions/setup/js/push_signed_commits.cjs"
    local handler="actions/setup/js/create_pull_request.cjs"
    local failed=0

    if [ ! -f "$signed" ]; then
        log_high "SCD-002: Signed commit helper missing: $signed"
        return
    fi
    if ! grep -qF 'GH-AW-Publication-ID ${randomUUID()}' "$signed"; then
        log_high "SCD-002: New signed publications do not include a unique GH-AW-Publication-ID marker (SCD-004)"
        failed=1
    fi
    if ! grep -q '^function isAmbiguousPublicationError(' "$signed"; then
        log_high "SCD-002: Recovery is not restricted to ambiguous publication errors (SCD-004)"
        failed=1
    fi
    if ! grep -qF 'const acknowledgmentLost = isAmbiguousPublicationError(error);' "$signed" ||
        ! grep -qF 'if (!canReconcile || !acknowledgmentLost) throw error;' "$signed"; then
        log_high "SCD-002: Recovery is not gated on an ambiguous publication error (SCD-004)"
        failed=1
    fi
    if ! grep -qF 'commit.parents?.length !== 1' "$signed" || ! grep -qF 'commit.verification?.verified !== true' "$signed" || ! grep -qF 'commit.message?.trimEnd() !== message' "$signed"; then
        log_critical "SCD-002: Recovery does not verify single exact parent, verified signature, and exact message (SCD-004 1-4)"
        failed=1
    fi
    if ! grep -qF 'commit.parents[0]?.sha !== parent' "$signed"; then
        log_critical "SCD-002: Recovery does not verify the exact expected parent SHA (SCD-004 2)"
        failed=1
    fi
    if ! grep -qF 'operation_outcome = "indeterminate"' "$signed"; then
        log_high "SCD-002: Unconfirmed publication is not reported as operation_outcome indeterminate (SCD-004)"
        failed=1
    fi
    if [ ! -f "$handler" ] || ! grep -q 'SignedCommitPublicationUnconfirmed' "$handler" || ! grep -q 'signed_commit_publication_indeterminate' "$handler"; then
        log_high "SCD-002: create_pull_request does not handle indeterminate signed publication distinctly (SCD-004)"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SCD-002: Signed publication recovery is marker-based, fully verified, and indeterminate otherwise"
    fi
}
check_signed_publication_recovery

# TYPE-035: Maintainer Editability for Credentialed Forks (Section 7.3 create_pull_request item 13, v1.42.0)
# When head-repo differs and a head-repository credential is effective, new PR creation MUST set
# maintainer_can_modify: false; updates of existing PRs MUST NOT set the field.
echo "Running TYPE-035: Maintainer Editability for Credentialed Forks..."
check_fork_maintainer_edits() {
    local creator="actions/setup/js/create_or_update_pull_request.cjs"
    local handler="actions/setup/js/create_pull_request.cjs"
    local failed=0

    if [ ! -f "$creator" ]; then
        log_high "TYPE-035: PR creation helper missing: $creator"
        return
    fi
    if ! grep -qF 'disableMaintainerEdits ? { maintainer_can_modify: false }' "$creator"; then
        log_high "TYPE-035: New fork-backed PR creation does not set maintainer_can_modify: false"
        failed=1
    fi
    local update_call
    update_call=$(python3 - "$creator" <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
start = source.find("pulls.update(")
if start < 0:
    raise SystemExit(1)
depth = 0
quote = None
escaped = False
for index in range(start, len(source)):
    char = source[index]
    if quote:
        if escaped:
            escaped = False
        elif char == "\\":
            escaped = True
        elif char == quote:
            quote = None
        continue
    if char in "'\"`":
        quote = char
    elif char == "(":
        depth += 1
    elif char == ")":
        depth -= 1
        if depth == 0:
            print(source[start:index + 1])
            break
else:
    raise SystemExit(1)
PY
    ) || update_call=""
    if [ -z "$update_call" ]; then
        log_high "TYPE-035: Existing pull request update call is missing or malformed"
        failed=1
    elif echo "$update_call" | grep -q 'maintainer_can_modify'; then
        log_high "TYPE-035: Existing PR updates must not change maintainer_can_modify"
        failed=1
    fi
    if [ ! -f "$handler" ] || ! grep -qF 'disableMaintainerEdits: Boolean(headRepo && headGitHubToken)' "$handler"; then
        log_high "TYPE-035: maintainer_can_modify restriction is not scoped to credentialed cross-repository creation"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-035: Credentialed fork PR creation disables maintainer edits only on new PRs"
    fi
}
check_fork_maintainer_edits

# TYPE-036: create_pull_request_artifact Handler (Section 7.3 create_pull_request_artifact, experimental)
# Opt-in handler with max 1-5; names <= 231 chars, not digit-only; publish via PUT by name with
# commit_oid; never replay indeterminate writes; missing/degraded/unsuccessful detection MUST
# prevent publication; compile requires AI threat detection; staged previews do not mutate.
echo "Running TYPE-036: create_pull_request_artifact Handler..."
check_create_pull_request_artifact_handler() {
    local handler="actions/setup/js/create_pull_request_artifact.cjs"
    local manager="actions/setup/js/safe_output_handler_manager.cjs"
    local validators="pkg/workflow/compiler_validators.go"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-036: create_pull_request_artifact handler missing: $handler"
        return
    fi
    if ! grep -qF 'max < 1 || max > 5' "$handler"; then
        log_high "TYPE-036: max is not bounded to 1-5"
        failed=1
    fi
    if ! grep -qF 'Array.from(name).length > 231' "$handler" || ! grep -qF '/^\d+$/.test(name)' "$handler"; then
        log_high "TYPE-036: Artifact name length/digit-only constraints not enforced"
        failed=1
    fi
    if ! grep -qF 'PUT /repos/{owner}/{repo}/pulls/{pull_number}/artifacts/{identifier}' "$handler" || ! grep -q 'commit_oid: oid' "$handler"; then
        log_high "TYPE-036: Publication does not PUT by name with commit_oid"
        failed=1
    fi
    if ! grep -q 'Never replay an ambiguous write' "$handler"; then
        log_medium "TYPE-036: No evidence that indeterminate writes are not replayed"
        failed=1
    fi
    local publisher
    publisher=$(sed -n '/^async function publishPullRequestArtifact(/,/^}/p' "$handler")
    if [ -z "$publisher" ]; then
        log_high "TYPE-036: publishPullRequestArtifact not found in $handler"
        failed=1
    elif echo "$publisher" | grep -q 'withRetry(' ||
        ! echo "$publisher" | grep -qF 'request: { retries: 0, redirect: "error" }'; then
        log_high "TYPE-036: Artifact PUT may be retried after an ambiguous write"
        failed=1
    elif ! python3 - "$handler" >/dev/null 2>&1 <<'PY'
import pathlib
import sys

source = pathlib.Path(sys.argv[1]).read_text(encoding="utf-8")
start = source.find("async function publishPullRequestArtifact(")
end = source.find("\n}", start)
if start < 0 or end < 0:
    raise SystemExit(1)
publisher = source[start:end]
staged_return = publisher.find("return { success: true, staged: true, target: targetInfo, artifact };")
upload = publisher.find("uploadImage(client")
put = publisher.find('client.request("PUT /repos/{owner}/{repo}/pulls/{pull_number}/artifacts/{identifier}"')
if staged_return < 0 or upload < 0 or put < 0 or not staged_return < upload < put:
    raise SystemExit(1)
PY
    then
        log_high "TYPE-036: Staged mode does not return before attachment uploads and the artifact PUT"
        failed=1
    fi
    if [ ! -f "$manager" ] || ! grep -qF '["create_issue_artifact", "create_pull_request_artifact"].includes(messageType) && detectionConclusion !== "success"' "$manager"; then
        log_critical "TYPE-036: Missing/unsuccessful threat detection does not block create_pull_request_artifact"
        failed=1
    fi
    if ! sed -n '/^const THREAT_WARNING_ABORT_TYPES = new Set(\[/,/^\]);/p' "$manager" | grep -q '"create_pull_request_artifact"'; then
        log_critical "TYPE-036: create_pull_request_artifact is not Abort-classified under degraded (warning) detection"
        failed=1
    fi
    if [ ! -f "$validators" ] || ! grep -q 'create-pull-request-artifact requires threat detection' "$validators"; then
        log_high "TYPE-036: Compiler does not require AI threat detection for create-pull-request-artifact"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-036: create_pull_request_artifact is bounded, detection-gated, and non-replaying"
    fi
}
check_create_pull_request_artifact_handler

# PTI-002: Incremental Bundle Previews and Merge Patch Diagnostics (Section 7.3 push_to_pull_request_branch items 6-8, PTI-002, v1.41.0)
# Merge-containing incremental ranges emit "GH-AW incremental bundle preview v1"; a compact
# preview MUST NOT be applied with git am and MUST be rejected when the bundle is absent;
# incremental ENOBUFS failures MUST produce the distinct patch_too_large diagnostic.
echo "Running PTI-002: Incremental Bundle Previews and Diagnostics..."
check_incremental_bundle_preview() {
    local utils="actions/setup/js/git_patch_utils.cjs"
    local generator="actions/setup/js/generate_git_patch.cjs"
    local push_handler="actions/setup/js/push_to_pull_request_branch.cjs"
    local failed=0

    if [ ! -f "$utils" ] || ! grep -qF 'BUNDLE_PREVIEW_HEADER = "GH-AW incremental bundle preview v1"' "$utils"; then
        log_high "PTI-002: Versioned incremental bundle preview marker not defined"
        failed=1
    fi
    if [ ! -f "$generator" ] || ! grep -qF 'return `${BUNDLE_PREVIEW_HEADER}\n${preview}`;' "$generator"; then
        log_high "PTI-002: Patch generator does not emit the versioned bundle preview marker in its return value"
        failed=1
    fi
    if [ ! -f "$push_handler" ] || ! grep -q 'cannot be applied with git am' "$push_handler"; then
        log_critical "PTI-002: Compact bundle preview without its bundle is not rejected (must not be applied with git am)"
        failed=1
    fi
    if [ ! -f "$generator" ] || ! grep -q 'ENOBUFS' "$generator" || ! grep -qF 'errorCode: "patch_too_large"' "$generator"; then
        log_high "PTI-002: Incremental ENOBUFS failures do not produce the patch_too_large diagnostic"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "PTI-002: Incremental bundle previews are versioned, never applied as patches, and ENOBUFS is distinct"
    fi
}
check_incremental_bundle_preview

# TYPE-037: recreate-ref Guarded In-Place Replacement (Section 7.3 create_pull_request, v1.41.0)
# recreate-ref MUST replace a colliding remote ref in place (no DELETE of the ref); unsigned
# replacements use an explicit Git lease; protected-file fallback MUST NOT replace a branch.
echo "Running TYPE-037: recreate-ref Guarded In-Place Replacement..."
check_recreate_ref_in_place() {
    local handler="actions/setup/js/create_pull_request.cjs"
    local signed="actions/setup/js/push_signed_commits.cjs"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-037: create_pull_request handler missing: $handler"
        return
    fi
    if grep -qE 'DELETE /repos/\{owner\}/\{repo\}/git/refs|git\.deleteRef' "$handler"; then
        log_critical "TYPE-037: create_pull_request still deletes remote refs for recreate-ref"
        failed=1
    fi
    if ! grep -q 'expectedRemoteHead' "$handler"; then
        log_high "TYPE-037: recreate-ref replacement is not bound to the observed remote head"
        failed=1
    fi
    if [ ! -f "$signed" ] || ! grep -qF -- '--force-with-lease=refs/heads/${branch}:${expectedRemoteHead}' "$signed"; then
        log_high "TYPE-037: Unsigned replacements do not use an explicit Git lease"
        failed=1
    fi
    if ! grep -q 'Protected changes cannot replace an existing branch' "$handler"; then
        log_medium "TYPE-037: Protected-file fallback may replace an existing branch"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-037: recreate-ref performs guarded in-place replacement with a lease"
    fi
}
check_recreate_ref_in_place

# SEC-019: Built-in MCP Backend Identity on Rootless Docker (Section 9 safeoutputs backend identity, v1.41.0)
# Rootless detection MUST query the resolved backend Docker socket; rootless uses 0:0 with
# --cap-drop ALL and --security-opt no-new-privileges; rootful/failed detection uses the runner
# UID:GID; missing/invalid runner identity MUST fail startup.
echo "Running SEC-019: Built-in MCP Backend Rootless Identity..."
check_builtin_backend_rootless_identity() {
    local gateway="actions/setup/js/start_mcp_gateway.cjs"
    local failed=0

    if [ ! -f "$gateway" ]; then
        log_high "SEC-019: MCP gateway startup script missing: $gateway"
        return
    fi
    if ! grep -qF 'function isRootlessDockerDaemon(runDockerInfo, dockerHost = `unix://${process.env.DOCKER_SOCK_PATH' "$gateway"; then
        log_high "SEC-019: Rootless detection does not query the resolved backend Docker socket"
        failed=1
    fi
    if ! sed -n '/^function isRootlessDockerDaemon(/,/^}/p' "$gateway" | grep -qF 'execFileSync("docker", ["--host", dockerHost, "info"'; then
        log_high "SEC-019: docker info does not use the resolved backend Docker host"
        failed=1
    fi
    if ! grep -qF '["--user", "0:0", "--cap-drop", "ALL", "--security-opt", "no-new-privileges"]' "$gateway"; then
        log_critical "SEC-019: Rootless built-in backends do not drop all capabilities with no-new-privileges"
        failed=1
    fi
    if ! grep -qF '["--user", `${uid}:${gid}`]' "$gateway"; then
        log_high "SEC-019: Rootful built-in backends do not use the runner UID:GID"
        failed=1
    fi
    if ! sed -n '/^function applyBuiltinMCPRunnerIdentity(/,/^}/p' "$gateway" | grep -q 'uid < 0 || gid < 0'; then
        log_high "SEC-019: Missing or invalid runner identity does not fail startup"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "SEC-019: Built-in MCP backends use rootless-aware hardened identity"
    fi
}
check_builtin_backend_rootless_identity

# TYPE-038: File-Selection Zero-Directory Glob Semantics and Pathspec Bound (Section 5.4, v1.44.2-1.44.3)
# A whole "**/" segment MUST match zero or more directories for allowed-files, excluded-files,
# repo-memory file-glob, upload_artifact filters, and memory schema targets; generated
# excluded-files Git pathspecs MUST cover the same paths, add no variant for a trailing "**/",
# and fail closed (no truncation) when more than 64 variants are needed.
echo "Running TYPE-038: File-Selection Zero-Directory Glob Semantics..."
check_file_selection_glob_semantics() {
    local glob_helper="actions/setup/js/glob_pattern_helpers.cjs"
    local failed=0

    if [ ! -f "$glob_helper" ]; then
        log_high "TYPE-038: Glob helper missing: $glob_helper"
        return
    fi
    if ! grep -qE 'MAX_PATHSPEC_VARIANTS = 64;' "$glob_helper"; then
        log_high "TYPE-038: excluded-files pathspec expansion is not bounded to 64 variants (Section 5.4 v1.44.3)"
        failed=1
    fi
    if ! grep -qF 'excludePathspecs(' actions/setup/js/git_patch_utils.cjs 2>/dev/null; then
        log_high "TYPE-038: Patch generation does not use zero-directory excluded-files pathspecs"
        failed=1
    fi
    local linearization
    linearization=$(sed -n '/^async function linearizeRangeAsCommit(/,/^}/p' actions/setup/js/git_helpers.cjs 2>/dev/null || true)
    if ! grep -qF 'const excludedPathspecs = zeroDirectoryPathspecs(excludedFiles);' <<< "$linearization" ||
        ! grep -qF '["diff", "--cached", "--name-only", "--", ...excludedPathspecs]' <<< "$linearization" ||
        ! grep -qF '["reset", "HEAD", "--", ...excludedPathspecs]' <<< "$linearization" ||
        ! grep -qF '["diff", "--name-only", "--", ...excludedPathspecs]' <<< "$linearization"; then
        log_high "TYPE-038: Commit linearization does not apply zero-directory excluded-files pathspecs"
        failed=1
    fi
    local manifest="actions/setup/js/manifest_file_helpers.cjs"
    local check_allowed post_apply schema_files memory_files
    check_allowed=$(sed -n '/^function checkAllowedFiles(/,/^}/p' "$manifest" 2>/dev/null || true)
    post_apply=$(sed -n '/^function checkFileProtectionPostApply(/,/^}/p' "$manifest" 2>/dev/null || true)
    schema_files=$(sed -n '/^function findMemorySchemaFiles(/,/^}/p' actions/setup/js/memory_custom_validation.cjs 2>/dev/null || true)
    memory_files=$(sed -n '/^function compileFileGlobPatterns(/,/^}/p' actions/setup/js/memory_file_eligibility.cjs 2>/dev/null || true)
    if ! grep -qF 'globPatternToRegex(p, { zeroDirectorySegments: true })' <<< "$check_allowed"; then
        log_high "TYPE-038: Manifest patch allowlist does not use zero-directory **/ semantics"
        failed=1
    fi
    if ! grep -qF 'globPatternToRegex(p, { zeroDirectorySegments: true })' <<< "$post_apply"; then
        log_high "TYPE-038: Post-apply file protection does not use zero-directory **/ semantics"
        failed=1
    fi
    if ! grep -qF 'globPatternToRegex(pattern, { zeroDirectorySegments: true })' <<< "$schema_files"; then
        log_high "TYPE-038: Memory schema file matcher does not use zero-directory **/ semantics"
        failed=1
    fi
    if ! grep -qF 'globPatternToRegex(pattern, { zeroDirectorySegments: true })' <<< "$memory_files"; then
        log_high "TYPE-038: Memory persistence file matcher does not use zero-directory **/ semantics"
        failed=1
    fi
    if ! grep -qF 'const filterOptions = { zeroDirectorySegments: true };' actions/setup/js/upload_artifact.cjs 2>/dev/null ||
        ! grep -qF 'matchesAnyPattern(f, include, filterOptions)' actions/setup/js/upload_artifact.cjs 2>/dev/null ||
        ! grep -qF 'matchesAnyPattern(f, exclude, filterOptions)' actions/setup/js/upload_artifact.cjs 2>/dev/null; then
        log_high "TYPE-038: upload_artifact filters do not use zero-directory **/ semantics"
        failed=1
    fi
    if ! grep -qF 'globPatternToRegex(p, { zeroDirectorySegments: true })' actions/setup/js/safe_outputs_handlers.cjs 2>/dev/null; then
        log_high "TYPE-038: Incremental push allowed-files matcher does not use zero-directory **/ semantics"
        failed=1
    fi
    local schema_matcher
    schema_matcher=$(sed -n '/^func schemaFileMatchesGlob(/,/^}/p' pkg/workflow/feature/memory/validation.go 2>/dev/null || true)
    if ! grep -qF 'schemaFileMatchesGlob(declaration.File, pattern)' pkg/workflow/feature/memory/validation.go 2>/dev/null ||
        ! grep -qF 'case strings.HasPrefix(glob[index:], "**/"):' <<< "$schema_matcher" ||
        ! grep -qF 'pattern.WriteString(`(?:.*/)?`)' <<< "$schema_matcher"; then
        log_high "TYPE-038: Compiler memory schema matcher does not implement zero-directory **/ semantics"
        failed=1
    fi

    if command -v node >/dev/null 2>&1; then
        if ! node -e '
            const g = require("./actions/setup/js/glob_pattern_helpers.cjs");
            const m = (p, s) => g.globPatternToRegex(p, { zeroDirectorySegments: true }).test(s);
            let ok = m("**/package.json", "package.json") && m("**/package.json", "src/package.json") &&
                m("src/**/*.go", "src/main.go") && m("src/**/*.go", "src/pkg/main.go") && !m("docs**/x", "docsx");
            const specs = g.zeroDirectoryPathspecs(["src/**/*.lock", "a/**/"]);
            ok = ok && specs.includes("src/*.lock") && specs.includes("a/**/") && !specs.includes("a/");
            ok = ok && g.zeroDirectoryPathspecs(["a/**/b/**/c/**/d/**/e/**/f/**/g"]).length === 64;
            let threw = false;
            try { g.zeroDirectoryPathspecs(["a/**/b/**/c/**/d/**/e/**/f/**/g/**/h"]); } catch { threw = true; }
            process.exit(ok && threw ? 0 : 1);
        ' 2>/dev/null; then
            log_high "TYPE-038: Zero-directory **/ semantics or 64-variant fail-closed bound violate Section 5.4"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-038: File-selection **/ matches zero directories and excluded-files pathspecs fail closed above 64 variants"
    fi
}
check_file_selection_glob_semantics

# USE-004: Queue Attribution Footer (Section 6 FA8-FA11, v1.45.0)
# Outside a native Claim, nonblank GH_AW_WORK_QUEUE_WORK_ID and GH_AW_WORK_QUEUE_CLAIM_ID add
# one inert "Work `id` · Claim `id`" line; native Claim identity takes precedence; both IDs
# MUST be nonblank; footer: false suppresses attribution (FA6/FA11).
echo "Running USE-004: Queue Attribution Footer..."
check_queue_attribution_footer() {
    local footer="actions/setup/js/messages_footer.cjs"
    local failed=0

    local fn
    fn=$(sed -n '/^function buildWorkQueueClaimFooter(/,/^}/p' "$footer" 2>/dev/null || true)
    if [ -z "$fn" ]; then
        log_high "USE-004: buildWorkQueueClaimFooter missing from $footer (FA8)"
        return
    fi
    if ! grep -qF 'handle ? claimIdentity(handle) :' <<< "$fn"; then
        log_high "USE-004: Native Claim identity does not take precedence over environment IDs (FA9)"
        failed=1
    fi
    if ! grep -qF 'GH_AW_WORK_QUEUE_WORK_ID?.trim()' <<< "$fn" || ! grep -qF 'GH_AW_WORK_QUEUE_CLAIM_ID?.trim()' <<< "$fn"; then
        log_high "USE-004: Environment Work/Claim IDs are not trimmed before the nonblank check (FA8/FA10)"
        failed=1
    fi
    if ! grep -qF 'if (!work_id || !claim_id) return [];' <<< "$fn"; then
        log_high "USE-004: Queue attribution is not omitted when either identifier is blank (FA10)"
        failed=1
    fi
    if [ "$(grep -cE 'type: "code", value: (work_id|claim_id)' <<< "$fn")" -ne 2 ]; then
        log_high "USE-004: Work and Claim identifiers are not rendered as inert code spans (FA8)"
        failed=1
    fi
    if [ ! -f actions/setup/js/messages_footer_work_queue.test.cjs ]; then
        log_medium "USE-004: Missing queue attribution conformance tests (Section 6 Test Cases 4-7)"
        failed=1
    fi
    if command -v node >/dev/null 2>&1; then
        if ! node -e '
            const { getFooterMessage } = require("./actions/setup/js/messages_footer.cjs");
            const { withClaimExecution } = require("./actions/setup/js/work_queue_client.cjs");
            const { formatIssueBody } = require("./actions/setup/js/issue_body.cjs");
            const footerContext = { workflowName: "Worker", runUrl: "https://github.com/owner/repo/actions/runs/1" };
            const issueOptions = { repo: { owner: "owner", repo: "repo" }, runUrl: footerContext.runUrl };
            const assignment = { dispatch_id: "dispatch", claims: [{ handle: "handle", claim_id: "native-claim", work_id: "native-work", work: {}, result_refs: [] }] };
            Object.assign(process.env, {
                GITHUB_REPOSITORY: "owner/repo",
                GITHUB_REPOSITORY_ID: "1",
                GITHUB_RUN_ID: "2",
                GITHUB_RUN_ATTEMPT: "1",
                GITHUB_JOB: "safe_outputs",
                GH_AW_JOB_CHECK_RUN_ID: "3",
                GH_AW_WORKFLOW_ID: "test",
            });
            process.env.GH_AW_WORK_QUEUE_WORK_ID = "env-work";
            process.env.GH_AW_WORK_QUEUE_CLAIM_ID = "env-claim";
            const environmentFooter = getFooterMessage(footerContext);
            const environmentIssue = formatIssueBody("Issue content", { ...issueOptions, footer: true });
            const environmentDisabled = formatIssueBody("Issue content", { ...issueOptions, footer: false });
            const nativeFooter = withClaimExecution({ assignment, claim_handle: "handle" }, () => getFooterMessage(footerContext));
            const nativeIssue = withClaimExecution({ assignment, claim_handle: "handle" }, () => formatIssueBody("Issue content", { ...issueOptions, footer: true }));
            const nativeDisabled = withClaimExecution({ assignment, claim_handle: "handle" }, () => formatIssueBody("Issue content", { ...issueOptions, footer: false }));
            const includes = (body, work, claim) => body.includes(`Work \`${work}\` · Claim \`${claim}\``);
            const ok = includes(environmentFooter, "env-work", "env-claim") && includes(environmentIssue, "env-work", "env-claim") &&
                !environmentDisabled.includes("> Work") && includes(nativeFooter, "native-work", "native-claim") &&
                includes(nativeIssue, "native-work", "native-claim") && !nativeDisabled.includes("> Work");
            process.exit(ok ? 0 : 1);
        ' 2>/dev/null; then
            log_high "USE-004: Queue attribution output is missing when enabled or remains when footer is disabled"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "USE-004: Queue attribution footer follows FA8-FA11"
    fi
}
check_queue_attribution_footer

# TYPE-039: Agent Label Filtering with allowed-labels (Section 7.3 create_issue item 4a,
# create_pull_request item 18, create_discussion item 7, v1.46.0)
# Each agent label is matched independently (exact or simple glob); unmatched labels are logged
# and skipped; workflow/framework labels are unaffected; creation continues; an empty list permits
# none; omission permits any; staged previews report the filtered set.
echo "Running TYPE-039: Agent Label Filtering with allowed-labels..."
check_allowed_labels_filtering() {
    local validator="actions/setup/js/safe_output_validator.cjs"
    local failed=0

    if ! grep -q '^function creationLabels(' "$validator" 2>/dev/null; then
        log_high "TYPE-039: Shared creationLabels filter missing from $validator"
        return
    fi
    local h
    for h in create_issue create_discussion create_pull_request; do
        if ! grep -qE "creationLabels\([^)]*\"$h\"\)" "actions/setup/js/$h.cjs" 2>/dev/null; then
            log_high "TYPE-039: $h does not apply the shared allowed-labels filter"
            failed=1
        fi
    done
    if ! grep -qF 'previewInfo: { labels: creationLabels(' actions/setup/js/safe_output_handler_manager.cjs 2>/dev/null; then
        log_medium "TYPE-039: Staged previews do not report the filtered label set"
        failed=1
    fi
    for h in issues discussions pull_requests; do
        if ! grep -qF 'AddCreateAllowedLabels(c.AllowedLabels)' "pkg/workflow/safeoutputs/safe_outputs_handler_registry_$h.go" 2>/dev/null; then
            log_high "TYPE-039: Compiler does not propagate allowed-labels for the $h creation handler"
            failed=1
        fi
    done

    if command -v node >/dev/null 2>&1; then
        if ! node -e '
            global.core = { info() {} };
            const { creationLabels } = require("./actions/setup/js/safe_output_validator.cjs");
            const eq = (a, b) => JSON.stringify(a) === JSON.stringify(b);
            process.env.GH_AW_DETECTION_CONCLUSION = "success";
            const ok = eq(creationLabels({ labels: ["wf"], allowed_labels: ["team-*", "bug"] }, ["team-a", "bug", "x"], "create_issue"), ["wf", "team-a", "bug"]) &&
                eq(creationLabels({ labels: ["wf"], allowed_labels: [] }, ["x"], "create_discussion"), ["wf"]) &&
                eq(creationLabels({}, ["x"], "create_pull_request"), ["x"]);
            process.exit(ok ? 0 : 1);
        ' 2>/dev/null; then
            log_high "TYPE-039: allowed-labels filtering violates exact/glob, empty-list, or omission semantics"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-039: allowed-labels filters only agent-supplied labels for create_issue/discussion/pull_request"
    fi
}
check_allowed_labels_filtering

# TYPE-040: close_discussion required-category (Section 7.3 close_discussion items 7-8, v1.46.0)
# Category MUST match by exact ID or case-insensitive name/slug before commenting or closing,
# including staged mode; staged validation MUST be read-only.
echo "Running TYPE-040: close_discussion required-category..."
check_close_discussion_required_category() {
    local handler="actions/setup/js/close_discussion.cjs"
    local failed=0

    if ! grep -qF 'const requiredCategory = config.required_category;' "$handler" 2>/dev/null; then
        log_high "TYPE-040: close_discussion does not read required_category"
        return
    fi
    if ! grep -qF 'category?.id !== requiredCategory && category?.name?.toLowerCase() !== expected && category?.slug?.toLowerCase() !== expected' "$handler"; then
        log_high "TYPE-040: Category match is not exact ID or case-insensitive name/slug"
        failed=1
    fi
    local category_query
    category_query=$(sed -n '/^[[:space:]]*category {/,/^[[:space:]]*}/p' "$handler" 2>/dev/null || true)
    if ! grep -qE '^[[:space:]]+id$' <<< "$category_query" ||
        ! grep -qE '^[[:space:]]+name$' <<< "$category_query" ||
        ! grep -qE '^[[:space:]]+slug$' <<< "$category_query"; then
        log_high "TYPE-040: Discussion query does not fetch category id, name, and slug"
        failed=1
    fi
    local check_line preview_line comment_line close_line
    check_line=$(grep -n 'if (requiredCategory) {' "$handler" | head -1 | cut -d: -f1 || true)
    preview_line=$(grep -n 'if (preview) {' "$handler" | head -1 | cut -d: -f1 || true)
    comment_line=$(grep -n 'await addDiscussionComment(' "$handler" | head -1 | cut -d: -f1 || true)
    close_line=$(grep -n 'await closeDiscussion(' "$handler" | head -1 | cut -d: -f1 || true)
    if [ -z "$check_line" ] || [ -z "$preview_line" ] || [ -z "$comment_line" ] || [ -z "$close_line" ] ||
        [ "$check_line" -ge "$preview_line" ] || [ "$check_line" -ge "$comment_line" ] ||
        [ "$check_line" -ge "$close_line" ] || [ "$preview_line" -ge "$comment_line" ] ||
        [ "$preview_line" -ge "$close_line" ]; then
        log_critical "TYPE-040: Category and preview guards do not precede both discussion mutations"
        failed=1
    fi
    if ! grep -qF 'type === "close_discussion" && config[type]?.required_category' actions/setup/js/safe_output_handler_manager.cjs 2>/dev/null; then
        log_medium "TYPE-040: Staged previews do not perform read-only required-category validation"
        failed=1
    fi
    local close_handler
    close_handler=$(sed -n '/^var closeDiscussionHandler =/,/^}.descriptor()/p' pkg/workflow/safeoutputs/safe_outputs_handler_registry_discussions.go 2>/dev/null || true)
    if ! grep -qF 'AddIfNotEmpty("required_category", c.RequiredCategory)' <<< "$close_handler"; then
        log_high "TYPE-040: Compiler does not propagate required-category to discussion handlers"
        failed=1
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-040: close_discussion validates required-category before any comment or close"
    fi
}
check_close_discussion_required_category

# TYPE-041: create_check_run Captured Revision Binding (Section 7.3 create_check_run, v1.46.1)
# A configured target MUST be fetched from the Pulls API; matching triggering PRs MUST use the
# event-captured revision (review commit_id, workflow_run.head_sha, router snapshot) and fail
# closed when missing; workflow_run without PR association and floating-head checkout fail closed.
echo "Running TYPE-041: create_check_run Captured Revision Binding..."
check_create_check_run_captured_revision() {
    local handler="actions/setup/js/create_check_run.cjs"
    local failed=0

    if [ ! -f "$handler" ]; then
        log_high "TYPE-041: create_check_run handler missing: $handler"
        return
    fi
    if ! grep -qF 'GH_AW_PULL_REQUEST_FLOATING_HEAD === "true"' "$handler"; then
        log_critical "TYPE-041: Floating-head checkout does not fail closed for PR-bound check runs"
        failed=1
    fi
    if ! grep -qF 'githubClient.rest.pulls.get(' "$handler"; then
        log_high "TYPE-041: Configured target is not fetched from the Pulls API"
        failed=1
    fi
    if ! grep -qF 'workflow_run has no trusted pull request association' "$handler"; then
        log_critical "TYPE-041: workflow_run without PR association does not fail closed"
        failed=1
    fi
    local src
    for src in 'context.payload?.workflow_run?.head_sha' 'context.payload?.review?.commit_id' 'context.payload?.comment?.commit_id' 'routerSnapshot(context)'; do
        if ! grep -qF "$src" "$handler"; then
            log_high "TYPE-041: Captured revision source missing: $src"
            failed=1
        fi
    done
    if ! grep -qF 'triggering pull request has no captured head SHA' "$handler"; then
        log_critical "TYPE-041: Missing captured head SHA does not fail closed"
        failed=1
    fi
    if ! grep -qF 'head_sha: headSha' "$handler"; then
        log_high "TYPE-041: Checks API is not bound to the resolved captured head SHA"
        failed=1
    fi
    if command -v node >/dev/null 2>&1; then
        if ! node -e '
            const { main } = require("./actions/setup/js/create_check_run.cjs");
            const writes = [];
            global.core = { debug() {}, error() {}, info() {}, warning() {} };
            const currentHeadSha = "current-head-sha";
            global.github = {
                rest: {
                    checks: { create: async params => { writes.push(params); return { data: { id: 1, html_url: "https://example.test/check/1" } }; } },
                    pulls: { get: async () => ({ data: { head: { sha: currentHeadSha } } }) },
                },
            };
            global.context = {
                eventName: "pull_request",
                repo: { owner: "owner", repo: "repo" },
                sha: "context-sha",
                payload: { pull_request: { number: 7, head: { sha: "captured-head-sha" } } },
            };
            const message = { conclusion: "success", title: "Check", summary: "Passed" };
            (async () => {
                process.env.GH_AW_PULL_REQUEST_FLOATING_HEAD = "true";
                const floatingHandler = await main({ target: "triggering" });
                const floatingResult = await floatingHandler(message, {});
                if (floatingResult.success || writes.length !== 0) process.exit(1);

                delete process.env.GH_AW_PULL_REQUEST_FLOATING_HEAD;
                global.context.payload.pull_request.head.sha = "";
                const missingHandler = await main({ target: "triggering" });
                const missingResult = await missingHandler(message, {});
                if (missingResult.success || !missingResult.error.includes("no captured head SHA") || writes.length !== 0) process.exit(1);

                global.context.payload.pull_request.head.sha = "captured-head-sha";
                const capturedHandler = await main({ target: "triggering" });
                const capturedResult = await capturedHandler(message, {});
                if (!capturedResult.success || writes.length !== 1 || writes[0].head_sha !== "captured-head-sha" || writes[0].head_sha === currentHeadSha || writes[0].head_sha === global.context.sha) process.exit(1);
            })().catch(() => process.exit(1));
        ' 2>/dev/null; then
            log_critical "TYPE-041: PR-bound check runs publish without a trusted SHA or ignore the captured revision"
            failed=1
        fi
    fi

    if [ $failed -eq 0 ]; then
        log_pass "TYPE-041: create_check_run binds triggering PR targets to captured revisions and fails closed"
    fi
}
check_create_check_run_captured_revision

# Summary
echo ""
echo "=================================================="
echo "Conformance Check Summary"
echo "=================================================="
echo -e "${RED}Critical Failures:${NC} $CRITICAL_FAILURES"
echo -e "${RED}High Failures:${NC} $HIGH_FAILURES"
echo -e "${YELLOW}Medium Failures:${NC} $MEDIUM_FAILURES"
echo -e "${BLUE}Low Failures:${NC} $LOW_FAILURES"
echo ""

# Exit code based on failures
if [ $CRITICAL_FAILURES -gt 0 ]; then
    echo -e "${RED}FAIL:${NC} Critical conformance issues found"
    exit 2
elif [ $HIGH_FAILURES -gt 0 ]; then
    echo -e "${RED}FAIL:${NC} High priority conformance issues found"
    exit 1
elif [ $MEDIUM_FAILURES -gt 0 ]; then
    echo -e "${YELLOW}WARN:${NC} Medium priority conformance issues found"
    exit 0
else
    echo -e "${GREEN}PASS:${NC} All checks passed"
    exit 0
fi
