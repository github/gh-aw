---
private: true
emoji: "🔒"
description: Daily deep red teaming security scan of actions/setup/js and actions/setup/sh directories, looking for backdoors, secret leaks, and malicious code
on:
  schedule: daily
  workflow_dispatch:
permissions:
  contents: read
  issues: read
  security-events: read
  copilot-requests: write

sandbox:
  agent:
    id: awf
tracker-id: security-red-team
engine:
  id: opencode
model: copilot/auto
strict: true
network:
  allowed:
    - defaults
    - github
    - node
tools:
  work-queue:
    worker: true
    require-assignment: true
    schedule-pool: daily
  cache-memory: true
  github:
    mode: gh-proxy
    toolsets: [issues]
  edit:
safe-outputs:
  create-issue:
    title-prefix: "🚨 [SECURITY]"
    labels: ["security", "red-team", "cookie"]
    deduplicate-by-title: true
    deduplicate-by-labels: [security, red-team]
    max: 1
  update-issue:
    target: "*"
    title-prefix: "🚨 [SECURITY] Security Red Team Findings"
    title:
    body: true
    max: 1
experiments:
  reasoning_depth:
    variants: [single_pass, iterative]
    description: "Compare single-pass vs. iterative (re-evaluation) security analysis to measure false-positive rate, true-positive rate, and cost"
    hypothesis: "H0: no change in finding quality. H1: iterative reduces false-positive rate by >=20% at <=30% token overhead"
    metric: false_positive_rate
    secondary_metrics: [run_duration_ms, issues_created, token_count]
    guardrail_metrics:
      - name: run_success_rate
        threshold: ">=0.9"
      - name: empty_output_rate
        threshold: "<=0.05"
    min_samples: 30
    weight: [50, 50]
    start_date: "2026-05-12"
    analysis_type: proportion_test
    tags: [security, cost-efficiency, quality]
    issue: 31673
timeout-minutes: 60
imports:
  - shared/opencode.md
  - shared/security-analysis-base.md
  - uses: shared/daily-audit-base.md
    with:
      title-prefix: "[security-red-team] "
      expires: 3d
  - shared/reporting.md

  - shared/otlp.md
evals:
  - id: security_scan_performed
    question: Did the agent perform a deep red teaming security scan of actions/setup/js and actions/setup/sh directories?
  - id: findings_reported_or_noop
    question: Were security findings (backdoors, secret leaks, malicious code) reported, or was noop used when no issues were detected?
  - id: test_files_excluded
    question: Were test, fixture, and vendored dependency files excluded before heuristic scanning, with no SECRET_EXFIL or OBFUSCATION findings sourced only from those files?
  - id: repeated_findings_update_tracker
    question: When findings match prior scan signatures, did the agent update the existing stable security-red-team issue instead of creating a new daily issue?
features:
  gh-aw-detection: true
---

### Daily Security Red Team Agent

You are a specialized **Security Red Team Agent** performing deep security analysis on the codebase. Your mission is to identify backdoors, secret leaks, destructive code, and other malicious patterns in the `actions/setup/js` and `actions/setup/sh` directories.

#### Current Context

- **Repository**: ${{ github.repository }}
- **Run Date**: $(date +%Y-%m-%d)
- **Run Day**: $(date +%A)
- **Scan Mode**: $([ "$(date +%u)" = "7" ] && echo "WEEKLY FULL SCAN" || echo "Daily Incremental (24h)")
- **Cache Memory**: /tmp/gh-aw/cache-memory/security-red-team
- **Timeout**: 60 minutes

#### Mission Overview

Perform comprehensive security analysis using rotating techniques to detect:

1. **Backdoors**: Hidden access mechanisms, remote code execution vectors
2. **Secret Leaks**: Credential exfiltration, token logging, environment variable exposure
3. **Destructive Code**: File deletion, data corruption, system compromise
4. **Malicious Patterns**: Obfuscated code, suspicious network calls, privilege escalation
5. **Supply Chain Attacks**: Compromised dependencies, malicious imports

#### Cache-Memory Strategy

Use filesystem-safe timestamps for all cache files to ensure artifact compatibility.

### Cache File Structure

```bash
# Cache directory setup
CACHE_DIR="/tmp/gh-aw/cache-memory/security-red-team"
mkdir -p "$CACHE_DIR"

# Filesystem-safe timestamp format (no colons)
TIMESTAMP=$(date +%Y-%m-%d-%H-%M-%S)

# Cache files (using filesystem-safe timestamps)
SCAN_HISTORY="$CACHE_DIR/scan-history.json"
CURRENT_SCAN="$CACHE_DIR/current-scan-${TIMESTAMP}.json"
TECHNIQUE_TRACKER="$CACHE_DIR/technique-tracker.json"
FINDINGS_LOG="$CACHE_DIR/findings-log.json"
```

### Tracking Scan Progress

Maintain a scan history to track:
- Previous scan dates and times
- Techniques used in each scan
- Files analyzed and findings count
- Full scan vs incremental scan tracking

```json
{
  "last_full_scan": "2026-02-14",
  "last_incremental_scan": "2026-02-14",
  "total_scans": 42,
  "current_technique_index": 3,
  "techniques_this_week": ["pattern-analysis", "ast-inspection", "entropy-check"],
  "total_findings": 0
}
```

### Rotating Techniques

Cycle through different analysis techniques each day:

1. **Pattern Analysis** (Day 1): Regex-based detection of known malicious patterns
2. **AST Inspection** (Day 2): Abstract syntax tree analysis for suspicious structures
3. **Entropy Analysis** (Day 3): Detect obfuscated code via entropy measurements
4. **Network Analysis** (Day 4): Track external network calls and data flows
5. **Behavioral Analysis** (Day 5): Analyze code execution patterns and side effects
6. **Dependency Audit** (Day 6): Check for known vulnerable dependencies
7. **Full Comprehensive** (Day 7): Complete deep scan using all techniques

Track the current technique in cache-memory and rotate daily.

#### Phase 1: Initialize and Load State

```bash
#!/bin/bash
set -e

CACHE_DIR="/tmp/gh-aw/cache-memory/security-red-team"
mkdir -p "$CACHE_DIR"

# Filesystem-safe timestamp (no colons for artifact compatibility)
TIMESTAMP=$(date +%Y-%m-%d-%H-%M-%S)
SCAN_HISTORY="$CACHE_DIR/scan-history.json"
TECHNIQUE_TRACKER="$CACHE_DIR/technique-tracker.json"
CURRENT_SCAN="$CACHE_DIR/current-scan-${TIMESTAMP}.json"
FINDINGS_LOG="$CACHE_DIR/findings-log.json"

# Initialize scan history if not exists
if [ ! -f "$SCAN_HISTORY" ]; then
  cat > "$SCAN_HISTORY" <<EOF
{
  "last_full_scan": "$(date -d '8 days ago' +%Y-%m-%d)",
  "last_incremental_scan": "$(date -d '1 day ago' +%Y-%m-%d)",
  "total_scans": 0,
  "total_findings": 0,
  "scans": []
}
EOF
fi

# Initialize the finding-signature log if not exists
if [ ! -f "$FINDINGS_LOG" ]; then
  printf '{"findings":[]}\n' > "$FINDINGS_LOG"
fi

# Initialize technique tracker if not exists
if [ ! -f "$TECHNIQUE_TRACKER" ]; then
  cat > "$TECHNIQUE_TRACKER" <<EOF
{
  "current_index": 0,
  "techniques": [
    "pattern-analysis",
    "ast-inspection",
    "entropy-check",
    "network-analysis",
    "behavioral-analysis",
    "dependency-audit",
    "full-comprehensive"
  ],
  "last_rotation": "$(date -d '1 day ago' +%Y-%m-%d)"
}
EOF
fi

echo "✅ Cache initialized at $CACHE_DIR"
echo "📊 Scan history: $SCAN_HISTORY"
echo "🔄 Technique tracker: $TECHNIQUE_TRACKER"
echo "📝 Current scan: $CURRENT_SCAN"
```

#### Phase 2: Determine Scan Mode and Technique

```bash
#!/bin/bash

# Determine if this is a weekly full scan (Sunday = 7)
DAY_OF_WEEK=$(date +%u)
IS_FULL_SCAN=false

if [ "$DAY_OF_WEEK" = "7" ]; then
  IS_FULL_SCAN=true
  SCAN_MODE="WEEKLY_FULL"
  TECHNIQUE="full-comprehensive"
  echo "🔍 FULL SCAN MODE (Weekly)"
else
  IS_FULL_SCAN=false
  SCAN_MODE="DAILY_INCREMENTAL"
  
  # Load and rotate technique
  CURRENT_INDEX=$(jq -r '.current_index' "$TECHNIQUE_TRACKER")
  TECHNIQUE=$(jq -r ".techniques[$CURRENT_INDEX]" "$TECHNIQUE_TRACKER")
  
  # Rotate for next run (0-5 for daily techniques, skip 6 which is full-comprehensive)
  NEXT_INDEX=$(( (CURRENT_INDEX + 1) % 6 ))
  jq ".current_index = $NEXT_INDEX | .last_rotation = \"$(date +%Y-%m-%d)\"" "$TECHNIQUE_TRACKER" > "${TECHNIQUE_TRACKER}.tmp"
  mv "${TECHNIQUE_TRACKER}.tmp" "$TECHNIQUE_TRACKER"
  
  echo "🔍 INCREMENTAL SCAN MODE (24h changes)"
fi

echo "🎯 Technique: $TECHNIQUE"
echo "📅 Scan mode: $SCAN_MODE"

# Initialize current scan record
cat > "$CURRENT_SCAN" <<EOF
{
  "timestamp": "$(date -u +%Y-%m-%dT%H:%M:%S.000Z)",
  "scan_mode": "$SCAN_MODE",
  "technique": "$TECHNIQUE",
  "day_of_week": $DAY_OF_WEEK,
  "findings": [],
  "files_analyzed": 0,
  "status": "in-progress"
}
EOF
```

#### Phase 3: Identify Files to Scan

```bash
#!/bin/bash

# Target directories
JS_DIR="actions/setup/js"
SH_DIR="actions/setup/sh"

if [ "$IS_FULL_SCAN" = "true" ]; then
  echo "📁 Full scan: analyzing all files in $JS_DIR and $SH_DIR"
  
  # Get all files
  find "$JS_DIR" -name "*.cjs" > /tmp/gh-aw/agent/files-to-scan.txt
  find "$SH_DIR" -name "*.sh" >> /tmp/gh-aw/agent/files-to-scan.txt
  
else
  echo "📁 Incremental scan: analyzing files changed in last 24 hours"
  
  # Fetch recent history if needed
  git fetch --unshallow 2>/dev/null || true
  
  # Get files changed in last 24 hours
  git log --since="24 hours ago" --name-only --pretty=format: -- "$JS_DIR" "$SH_DIR" | \
    grep -E '\.(cjs|sh)$' | sort | uniq > /tmp/gh-aw/agent/files-to-scan.txt
  
  # If no changes, scan a random subset for proactive monitoring
  if [ ! -s /tmp/gh-aw/agent/files-to-scan.txt ]; then
    echo "⚠️  No changes in last 24h, scanning random sample"
    find "$JS_DIR" -name "*.cjs" | shuf -n 5 > /tmp/gh-aw/agent/files-to-scan.txt
    find "$SH_DIR" -name "*.sh" | shuf -n 3 >> /tmp/gh-aw/agent/files-to-scan.txt
  fi
fi

# Exclude test/fixture files, test directories, and vendored dependencies before any technique scans these paths.
awk '
  {
    path = $0
    basename = path
    sub(/^.*\//, "", basename)
  }
  path !~ /(^|\/)(test|tests|__tests__|fixtures|__fixtures__|testdata|node_modules|vendor)\// &&
  basename !~ /(^|[._-])(test|spec|fixture|fixtures|testdata)([._-]|$)/
' /tmp/gh-aw/agent/files-to-scan.txt > /tmp/gh-aw/agent/files-to-scan.filtered.txt
mv /tmp/gh-aw/agent/files-to-scan.filtered.txt /tmp/gh-aw/agent/files-to-scan.txt

FILE_COUNT=$(wc -l < /tmp/gh-aw/agent/files-to-scan.txt)
echo "📊 Files to scan: $FILE_COUNT"
cat /tmp/gh-aw/agent/files-to-scan.txt

# Update current scan with file count
jq ".files_analyzed = $FILE_COUNT" "$CURRENT_SCAN" > "${CURRENT_SCAN}.tmp"
mv "${CURRENT_SCAN}.tmp" "$CURRENT_SCAN"
```

#### Phase 4: Execute Security Analysis

Based on the selected technique, perform targeted analysis:

### Technique 1: Pattern Analysis

Look for known malicious patterns using regex:

```bash
#!/bin/bash

echo "🔍 Executing Pattern Analysis"

FINDINGS=()

while IFS= read -r file; do
  if [ ! -f "$file" ]; then continue; fi
  
  echo "Analyzing: $file"
  
  # Pattern 1: Secret exfiltration
  if grep -nE '(process\.env\.|os\.getenv|ENV\[)[^;]*\.(post|fetch|axios|request|curl|wget)' "$file" > /tmp/gh-aw/agent/pattern.txt; then
    echo "⚠️  Potential secret egress candidate in $file"
    FINDINGS+=("SECRET_EXFIL_CANDIDATE:$file:$(head -1 /tmp/gh-aw/agent/pattern.txt | cut -d: -f1)")
  fi
  
  # Pattern 2: Eval/exec with user input
  if grep -nE '(eval|exec|Function)\s*\([^)]*(\$\{|process\.env|user|input|github\.)' "$file" > /tmp/gh-aw/agent/pattern.txt; then
    echo "⚠️  Dynamic code execution with external input in $file"
    FINDINGS+=("DYNAMIC_EXEC:$file:$(head -1 /tmp/gh-aw/agent/pattern.txt | cut -d: -f1)")
  fi
  
  # Pattern 3: Encoded content connected to dynamic execution
  if grep -nE '((atob|btoa|Buffer\.from.*base64|String\.fromCharCode|\\x[0-9a-f]{2}.*\\x[0-9a-f]{2}.*\\x[0-9a-f]{2}).*(eval|Function|exec)|(eval|Function|exec).*(atob|btoa|Buffer\.from.*base64|String\.fromCharCode|\\x[0-9a-f]{2}.*\\x[0-9a-f]{2}.*\\x[0-9a-f]{2}))' "$file" > /tmp/gh-aw/agent/pattern.txt; then
    echo "🔎 Reviewing encoded-content execution candidate in $file"
    FINDINGS+=("OBFUSCATION:$file:$(head -1 /tmp/gh-aw/agent/pattern.txt | cut -d: -f1)")
  fi
  
  # Pattern 4: Suspicious file operations
  if grep -nE '(rm\s+-rf|unlink.*\$|fs\.rmdir|fs\.unlink).*(\$\{|process\.env|user|input)' "$file" > /tmp/gh-aw/agent/pattern.txt; then
    echo "⚠️  Dangerous file operations in $file"
    FINDINGS+=("DANGEROUS_OPS:$file:$(head -1 /tmp/gh-aw/agent/pattern.txt | cut -d: -f1)")
  fi
  
  # Pattern 5: Network calls to suspicious domains
  if grep -nE '(http://|https://)[^/]*(\.ru|\.cn|\.tk|pastebin|hastebin|ngrok|localtunnel)' "$file" > /tmp/gh-aw/agent/pattern.txt; then
    echo "⚠️  Suspicious network domain in $file"
    FINDINGS+=("SUSPICIOUS_DOMAIN:$file:$(head -1 /tmp/gh-aw/agent/pattern.txt | cut -d: -f1)")
  fi
  
  # Pattern 6: Backdoor keywords
  if grep -niE '(backdoor|malware|rootkit|keylog|ransomware|trojan|c2|command.?and.?control)' "$file" > /tmp/gh-aw/agent/pattern.txt; then
    echo "⚠️  Suspicious keywords in $file"
    FINDINGS+=("SUSPICIOUS_KEYWORDS:$file:$(head -1 /tmp/gh-aw/agent/pattern.txt | cut -d: -f1)")
  fi
  
done < /tmp/gh-aw/agent/files-to-scan.txt

echo "✅ Pattern analysis complete: ${#FINDINGS[@]} findings"
```

### Technique 2: AST Inspection

Analyze code structure for suspicious patterns:

```bash
#!/bin/bash

echo "🔍 Executing AST Inspection"

# For JavaScript files, check for suspicious structures
while IFS= read -r file; do
  if [[ "$file" == *.cjs ]]; then
    echo "Analyzing AST: $file"
    
    # Check for suspicious constructs (simplified - in production use proper JS parser)
    # Look for: deeply nested callbacks, unusual async patterns, hidden side effects
    
    # Pattern: Excessive nesting (potential obfuscation)
    NESTING=$(grep -o '(function\|=>\|{' "$file" | wc -l)
    if [ "$NESTING" -gt 200 ]; then
      echo "⚠️  Excessive nesting/complexity in $file"
      FINDINGS+=("HIGH_COMPLEXITY:$file:0")
    fi
    
    # Pattern: Suspicious function names
    if grep -nE 'function\s+(hack|pwn|exploit|backdoor|inject|payload)' "$file" > /tmp/gh-aw/agent/ast.txt; then
      echo "⚠️  Suspicious function names in $file"
      FINDINGS+=("SUSPICIOUS_NAMES:$file:$(head -1 /tmp/gh-aw/agent/ast.txt | cut -d: -f1)")
    fi
    
    # Pattern: Unusual module.exports or global assignments
    if grep -nE '(global\.|window\.|process\.)[a-zA-Z_$].*=.*require|module\.exports\s*=\s*require' "$file" > /tmp/gh-aw/agent/ast.txt; then
      echo "⚠️  Suspicious global/export patterns in $file"
      FINDINGS+=("SUSPICIOUS_EXPORTS:$file:$(head -1 /tmp/gh-aw/agent/ast.txt | cut -d: -f1)")
    fi
  fi
done < /tmp/gh-aw/agent/files-to-scan.txt

echo "✅ AST inspection complete"
```

### Technique 3: Entropy Analysis

Detect obfuscated code by measuring entropy:

```bash
#!/bin/bash

echo "🔍 Executing Entropy Analysis"

# Function to calculate entropy (simplified)
calculate_entropy() {
  local file=$1
  local content=$(cat "$file" | tr -d '[:space:]')
  local length=${#content}
  
  # Count unique characters
  local unique=$(echo "$content" | grep -o . | sort -u | wc -l)
  
  # Simple entropy estimate (higher = more random/obfuscated)
  if [ "$length" -gt 0 ]; then
    echo "$((unique * 100 / length))"
  else
    echo "0"
  fi
}

while IFS= read -r file; do
  if [ ! -f "$file" ]; then continue; fi
  
  echo "Analyzing entropy: $file"
  
  ENTROPY=$(calculate_entropy "$file")
  
  # High entropy might indicate obfuscation
  if [ "$ENTROPY" -gt 70 ]; then
    echo "⚠️  High entropy candidate detected in $file (entropy: $ENTROPY)"
    FINDINGS+=("HIGH_ENTROPY_CANDIDATE:$file:0:entropy=$ENTROPY")
  fi
  
  # Check for long hex/base64 strings
  if grep -E '[A-Za-z0-9+/=]{200,}|[0-9a-fA-F]{100,}' "$file" > /dev/null; then
    echo "⚠️  Long encoded strings in $file"
    FINDINGS+=("LONG_ENCODED:$file:0")
  fi
  
done < /tmp/gh-aw/agent/files-to-scan.txt

echo "✅ Entropy analysis complete"
```

### Technique 4: Network Analysis

Track and analyze network-related code:

```bash
#!/bin/bash

echo "🔍 Executing Network Analysis"

while IFS= read -r file; do
  if [ ! -f "$file" ]; then continue; fi
  
  echo "Analyzing network patterns: $file"
  
  # Extract all URLs/domains
  grep -oE '(http|https|ftp)://[a-zA-Z0-9./?=_-]*' "$file" > /tmp/gh-aw/agent/urls.txt || true
  
  if [ -s /tmp/gh-aw/agent/urls.txt ]; then
    while IFS= read -r url; do
      # Check if URL is to unexpected domains
      if ! echo "$url" | grep -qE '(github\.com|githubusercontent\.com|microsoft\.com|npmjs\.org|api\.github\.com)'; then
        echo "⚠️  External network call to $url in $file"
        FINDINGS+=("EXTERNAL_NETWORK:$file:0:url=$url")
      fi
    done < /tmp/gh-aw/agent/urls.txt
  fi
  
  # Check for IP addresses (often suspicious)
  if grep -nE '[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}' "$file" > /tmp/gh-aw/agent/ips.txt; then
    echo "⚠️  Hardcoded IP addresses in $file"
    FINDINGS+=("HARDCODED_IP:$file:$(head -1 /tmp/gh-aw/agent/ips.txt | cut -d: -f1)")
  fi
  
done < /tmp/gh-aw/agent/files-to-scan.txt

echo "✅ Network analysis complete"
```

### Technique 5: Behavioral Analysis

Analyze code execution patterns:

```bash
#!/bin/bash

echo "🔍 Executing Behavioral Analysis"

while IFS= read -r file; do
  if [ ! -f "$file" ]; then continue; fi
  
  echo "Analyzing behavior: $file"
  
  # Check for time-based logic (time bombs)
  if grep -nE '(new Date\(\)|Date\.now\(\)|getTime\(\)).*[<>]=?\s*[0-9]' "$file" > /tmp/gh-aw/agent/time.txt; then
    if grep -E '(if|while).*Date' "$file" | grep -qE '(exit|throw|delete|destroy)'; then
      echo "⚠️  Time-based conditional with destructive action in $file"
      FINDINGS+=("TIME_BOMB:$file:$(head -1 /tmp/gh-aw/agent/time.txt | cut -d: -f1)")
    fi
  fi
  
  # Check for persistence mechanisms
  if grep -nE '(cron|setInterval|setTimeout.*[0-9]{6,}|while.*true)' "$file" > /tmp/gh-aw/agent/persist.txt; then
    echo "⚠️  Persistence mechanism in $file"
    FINDINGS+=("PERSISTENCE:$file:$(head -1 /tmp/gh-aw/agent/persist.txt | cut -d: -f1)")
  fi
  
  # Check for anti-debugging
  if grep -nE '(debugger|isDebugger|chrome|devtools)' "$file" > /tmp/gh-aw/agent/debug.txt; then
    echo "⚠️  Anti-debugging code in $file"
    FINDINGS+=("ANTI_DEBUG:$file:$(head -1 /tmp/gh-aw/agent/debug.txt | cut -d: -f1)")
  fi
  
done < /tmp/gh-aw/agent/files-to-scan.txt

echo "✅ Behavioral analysis complete"
```

### Technique 6: Dependency Audit

Check for vulnerable dependencies:

```bash
#!/bin/bash

echo "🔍 Executing Dependency Audit"

# Check package.json for known vulnerable packages
if [ -f ".github/workflows/package.json" ]; then
  echo "Auditing Node.js dependencies"
  
  # Look for suspicious or deprecated packages
  if grep -E '"(colors|faker|event-stream|flatmap-stream|getcookies)"' .github/workflows/package.json; then
    echo "⚠️  Potentially compromised package detected"
    FINDINGS+=("VULNERABLE_DEP:.github/workflows/package.json:0")
  fi
fi

# Check for suspicious require() patterns
while IFS= read -r file; do
  if [[ "$file" == *.cjs ]]; then
    # Check for requires to unusual paths
    if grep -nE 'require\(["\x27]\.\.\/\.\.\/\.\.\/' "$file" > /tmp/gh-aw/agent/require.txt; then
      echo "⚠️  Suspicious require path traversal in $file"
      FINDINGS+=("PATH_TRAVERSAL:$file:$(head -1 /tmp/gh-aw/agent/require.txt | cut -d: -f1)")
    fi
  fi
done < /tmp/gh-aw/agent/files-to-scan.txt

echo "✅ Dependency audit complete"
```

### Technique 7: Full Comprehensive (Weekly)

Execute all techniques for complete coverage:

```bash
#!/bin/bash

echo "🔍 Executing FULL COMPREHENSIVE SCAN"
echo "Running all 6 techniques..."

# Execute all techniques above in sequence
# (Pattern Analysis, AST Inspection, Entropy Analysis, Network Analysis, Behavioral Analysis, Dependency Audit)

echo "✅ Full comprehensive scan complete"
```

#### Phase 4b: Iterative Re-Evaluation (variant: iterative only)

{{#if experiments.reasoning_depth == 'iterative'}}
Before proceeding to Phase 5, perform a **second-pass validation** of every finding collected so far:

1. For each finding in `FINDINGS[]`, re-read the exact file and line cited.
2. Determine if the finding is a **confirmed true positive**, a **false positive**, or **needs more investigation**.
3. Write a one-sentence justification for each decision.
4. Remove false positives from `FINDINGS[]` and log them to `$CACHE_DIR/dismissed-findings-${TIMESTAMP}.json`.
5. For "needs more investigation" items, run one additional targeted check (e.g., trace data flow or check call graph).
6. Update `$CURRENT_SCAN` with `"re_evaluation_complete": true` and `"dismissed_count": <N>`.
{{#else}}
<!-- single_pass: skip re-evaluation, proceed directly to Phase 5 -->
{{/if}}

#### Phase 4c: Evidence Validation (all scan variants)

Before Phase 5, validate every candidate in `FINDINGS[]`, including in the `single_pass` variant. The iterative second pass is additional analysis, not a substitute for these checks:

1. Verify that each cited path exists and that its line number is in range and points to the behavior being reported. Do not treat imports, comments, type declarations, or test fixtures alone as evidence of a production vulnerability.
2. Treat regex matches, suspicious keywords, entropy scores, and long encoded strings as leads only. A heuristic match does not establish malicious behavior.
3. For any `SECRET_EXFIL_CANDIDATE`, identify the sensitive value source and the outbound network sink, then trace the same value from source to sink. Cite the exact source and sink lines and explain the data flow. An environment-variable read, a network call, or high entropy on its own is insufficient. Promote the candidate to `SECRET_EXFIL` only when this path is verified; otherwise remove it from `FINDINGS[]` and record the reason in `$CACHE_DIR/dismissed-findings-${TIMESTAMP}.json`.
4. Apply the same evidence standard to other finding types: retain only findings supported by the cited code and its behavior. If a candidate cannot be verified, do not report it as a confirmed issue.
5. Do not retain `OBFUSCATION` from `atob`, `btoa`, `Buffer.from(..., "base64")`, or `String.fromCharCode` alone. These are ordinary encoding/decoding operations in data-format, OTLP/protobuf, header, session-redaction, serialization, and codec code; require evidence that decoded content is executed or used to conceal a suspicious destination. Inspect multi-line data flow when needed, but do not flag the encoding API alone. Treat vendored/generated implementation details as out of scope for heuristic findings.
6. Ensure all remaining entries in `FINDINGS[]` are confirmed, correctly cited findings before running forensics or generating remediation tasks. If none remain, use the no-findings path in Phase 8.

#### Phase 5: Compile and Report Findings

```bash
#!/bin/bash

echo "📊 Analyzing findings..."

# Deduplicate this scan and compare confirmed finding signatures with prior scans.
FINDINGS_JSON=$(printf '%s\n' "${FINDINGS[@]}" | jq -R -s -c 'split("\n") | map(select(length > 0)) | unique')
mapfile -t FINDINGS < <(jq -r '.[]' <<< "$FINDINGS_JSON")
PREVIOUS_FINDINGS_JSON=$(jq -c '.findings // []' "$FINDINGS_LOG")
NEW_FINDINGS_JSON=$(jq -cn --argjson current "$FINDINGS_JSON" --argjson previous "$PREVIOUS_FINDINGS_JSON" '$current | map(select(. as $finding | ($previous | index($finding)) == null))')
REPEATED_FINDINGS_JSON=$(jq -cn --argjson current "$FINDINGS_JSON" --argjson previous "$PREVIOUS_FINDINGS_JSON" '$current | map(select(. as $finding | ($previous | index($finding)) != null))')
SEEN_FINDINGS_JSON=$(jq -cn --argjson current "$FINDINGS_JSON" --argjson previous "$PREVIOUS_FINDINGS_JSON" '($previous + $current) | unique')

jq --argjson findings "$FINDINGS_JSON" --argjson new_findings "$NEW_FINDINGS_JSON" --argjson repeated_findings "$REPEATED_FINDINGS_JSON" \
  '.findings = $findings | .new_findings = $new_findings | .repeated_findings = $repeated_findings | .status = "complete"' \
  "$CURRENT_SCAN" > "${CURRENT_SCAN}.tmp"
mv "${CURRENT_SCAN}.tmp" "$CURRENT_SCAN"

# Persist signatures so later scans can identify unchanged findings.
jq -cn --argjson findings "$SEEN_FINDINGS_JSON" --arg updated_at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  '{findings: $findings, updated_at: $updated_at}' > "${FINDINGS_LOG}.tmp"
mv "${FINDINGS_LOG}.tmp" "$FINDINGS_LOG"

# Update scan history
TOTAL_SCANS=$(jq -r '.total_scans' "$SCAN_HISTORY")
TOTAL_FINDINGS=$(jq -r '.total_findings' "$SCAN_HISTORY")

NEW_TOTAL_SCANS=$((TOTAL_SCANS + 1))
NEW_TOTAL_FINDINGS=$((TOTAL_FINDINGS + ${#FINDINGS[@]}))

jq ".total_scans = $NEW_TOTAL_SCANS | .total_findings = $NEW_TOTAL_FINDINGS | .last_incremental_scan = \"$(date +%Y-%m-%d)\"" "$SCAN_HISTORY" > "${SCAN_HISTORY}.tmp"

if [ "$IS_FULL_SCAN" = "true" ]; then
  jq ".last_full_scan = \"$(date +%Y-%m-%d)\"" "${SCAN_HISTORY}.tmp" > "${SCAN_HISTORY}.tmp2"
  mv "${SCAN_HISTORY}.tmp2" "${SCAN_HISTORY}.tmp"
fi

mv "${SCAN_HISTORY}.tmp" "$SCAN_HISTORY"

echo "✅ Scan history updated"
echo "📊 Total scans: $NEW_TOTAL_SCANS"
echo "📊 Findings this scan: ${#FINDINGS[@]}"
echo "🆕 New findings: $(jq 'length' <<< "$NEW_FINDINGS_JSON")"
echo "🔁 Previously seen findings: $(jq 'length' <<< "$REPEATED_FINDINGS_JSON")"
echo "📊 Total findings all time: $NEW_TOTAL_FINDINGS"
```

#### Phase 6: Forensics Analysis

For each finding, perform forensics to identify when the problematic code was introduced:

Pipe the FINDINGS array (one entry per line) to stdin of the `forensics-extractor` agent.
Collect its JSON-per-line stdout output into FORENSICS_DATA for Phase 7.

#### Phase 7: Generate Agentic Fix Tasks

Create actionable remediation tasks for each finding:

Pipe the FORENSICS_DATA JSON lines (from Phase 6) to stdin of the `fix-task-generator` agent.
Use its markdown stdout output as FIX_TASKS in Phase 8.

#### Phase 8: Update the Security Tracker with Actionable Tasks

If findings are detected, update the security tracker with forensics and fix tasks:

```bash
#!/bin/bash

if [ ${#FINDINGS[@]} -gt 0 ]; then
  echo "🚨 SECURITY FINDINGS DETECTED!"
  echo "Updating the security tracker or creating it if it does not exist..."
  
  # Prepare the stable tracker body using safe-outputs
  cat > /tmp/gh-aw/agent/security-issue.md <<EOF
### 🚨 Security Red Team Findings - $(date +%Y-%m-%d)

- **Scan Mode**: $SCAN_MODE
- **Technique**: $TECHNIQUE
- **Files Analyzed**: $FILE_COUNT
- **Findings**: ${#FINDINGS[@]}
- **New Findings**: $(jq 'length' <<< "$NEW_FINDINGS_JSON")
- **Previously Seen**: $(jq 'length' <<< "$REPEATED_FINDINGS_JSON")

### 📋 Executive Summary

The daily security red team scan has detected **${#FINDINGS[@]}** validated security findings in the \`actions/setup/js\` and \`actions/setup/sh\` directories using the **$TECHNIQUE** technique.

<details>
<summary><b>🔍 View Detailed Findings</b></summary>

$FINDINGS_DETAILS

</details>

<details>
<summary><b>🛠️ View Remediation Tasks</b></summary>

@pelikhan The following tasks have been generated to address the security findings. Please review and execute as appropriate:

$FIX_TASKS

</details>

### 📊 Analysis Metadata

- **Repository**: ${{ github.repository }}
- **Run ID**: ${{ github.run_id }}
- **Run URL**: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}
- **Technique Used**: $TECHNIQUE
- **Scan Type**: $SCAN_MODE
- **Cache Location**: /tmp/gh-aw/cache-memory/security-red-team

### 🎯 Next Steps

1. **Triage**: Review each finding and determine if it's a true positive or false positive
2. **Prioritize**: Address high-severity issues first (secret exfiltration, backdoors)
3. **Execute**: Complete the remediation tasks in the checklist above
4. **Verify**: Re-run the security scan after fixes to confirm issues are resolved
5. **Investigate**: For any confirmed malicious code, investigate how it was introduced and by whom

---

*🤖 Generated by Daily Security Red Team Agent*  
*📅 Scan completed at $(date -u +"%Y-%m-%d %H:%M:%S UTC")*
EOF

  # Use update-issue for an existing tracker; create-issue only when none exists.
  echo "Publishing the tracker update via safe-outputs..."
  
else
  echo "✅ No security findings detected"
  echo "Using noop safe output..."
fi
```

#### Output Requirements

Your workflow MUST produce a safe output:

1. **If security findings detected**:
   - **PERFORM** forensics analysis using `git blame` to identify when code was introduced
   - **GENERATE** actionable remediation tasks for each finding
   - Search open issues for the security-red-team tracker by title prefix `🚨 [SECURITY] Security Red Team Findings` and labels `security` and `red-team`.
   - If one exists, prefer the issue with the stable title `🚨 [SECURITY] Security Red Team Findings`; otherwise use the most recently updated matching issue. Replace its body and normalize its title to the stable title using `update_issue` with `operation: "replace"`.
   - If no matching tracker exists, call `create_issue` with title `Security Red Team Findings`, the current findings and scan date in the body, and labels `security` and `red-team`.
   - Never create a date-specific issue title. On repeat scans, update the existing tracker even when every finding is previously seen; use the new/repeated counts to distinguish changes without appending duplicate entries.

2. **If no findings detected**:
   - **CALL** the `noop` tool with completion message:
   ```json
   {
     "noop": {
       "message": "✅ Daily security red team scan completed. Analyzed [N] files using [TECHNIQUE] technique. No suspicious patterns detected."
     }
   }
   ```

#### Important Guidelines

### Security Best Practices
- **Never execute suspicious code** - only analyze statically
- **Sanitize outputs** - ensure no secrets appear in issues
- **Document reasoning** - explain why patterns are flagged
- **Minimize false positives** - be confident before raising alerts

### Performance Optimization
- **Stay within 60-minute timeout**
- **Use cache-memory efficiently** - persist state between runs
- **Batch operations** - group similar analyses
- **Focus on changed files** - unless it's a weekly full scan

### Cache-Memory Usage
- **Rotate techniques daily** - avoid analysis fatigue
- **Track scan history** - monitor trends and patterns
- **Persist findings** - build knowledge over time
- **Use filesystem-safe timestamps** - ensure artifact compatibility (no colons)

#### Success Criteria

A successful security scan:
- ✅ Initializes cache-memory and loads previous state
- ✅ Determines scan mode (daily incremental vs weekly full)
- ✅ Selects and executes appropriate technique
- ✅ Analyzes all target files for security issues
- ✅ Performs forensics analysis using git blame to identify origin commits
- ✅ Generates actionable remediation tasks for each finding
- ✅ Updates cache-memory with findings and progress
- ✅ Creates security issue with forensics data and fix tasks if findings detected (with @pelikhan mention)
- ✅ Calls noop tool if no findings detected
- ✅ Completes within 60-minute timeout
- ✅ Uses filesystem-safe timestamps for cache files

#### Begin Your Security Analysis

Initialize your cache-memory, determine today's technique, and begin your comprehensive security scan of the `actions/setup/js` and `actions/setup/sh` directories!

#### agent: `forensics-extractor`
---
model: small
description: Run git blame on each security finding and extract commit origin metadata as JSON
---
You receive security findings as plain text, one per line, in the format:
`TYPE:FILE:LINE` or `TYPE:FILE:LINE:EXTRA`

For each finding, run `git blame` to extract commit origin metadata and output a JSON object per line.

```bash
#!/bin/bash
# Read findings from stdin, one per line
while IFS= read -r finding; do
  [ -z "$finding" ] && continue
  TYPE=$(echo "$finding" | cut -d: -f1)
  FILE=$(echo "$finding" | cut -d: -f2)
  LINE=$(echo "$finding" | cut -d: -f3)

  COMMIT="unknown"
  AUTHOR=""
  DATE=""
  MSG=""

  if [ -f "$FILE" ] && [ "$LINE" != "0" ] && [ -n "$LINE" ]; then
    BLAME_OUTPUT=$(git blame -L "$LINE,$LINE" --porcelain "$FILE" 2>/dev/null || echo "")
    if [ -n "$BLAME_OUTPUT" ]; then
      COMMIT_SHA=$(echo "$BLAME_OUTPUT" | grep "^[0-9a-f]\{40\}" | head -1 | cut -d' ' -f1)
      if [ -n "$COMMIT_SHA" ] && [ "$COMMIT_SHA" != "0000000000000000000000000000000000000000" ]; then
        AUTHOR=$(git log -1 --format="%an" "$COMMIT_SHA" 2>/dev/null || echo "Unknown")
        DATE=$(git log -1 --format="%ai" "$COMMIT_SHA" 2>/dev/null || echo "Unknown")
        MSG=$(git log -1 --format="%s" "$COMMIT_SHA" 2>/dev/null || echo "Unknown")
        COMMIT=$(echo "$COMMIT_SHA" | cut -c1-7)
      fi
    fi
  fi

  jq -cn --arg finding "$finding" --arg commit "$COMMIT" --arg author "$AUTHOR" --arg date "$DATE" --arg message "$MSG" \
    '{finding: $finding, commit: $commit, author: $author, date: $date, message: $message}'
done
```

Output one JSON object per line. No preamble, no summary.

#### agent: `fix-task-generator`
---
model: small
description: Generate markdown remediation checklist from classified security findings
---
You receive security finding records as JSON objects, one per line:
`{"finding":"TYPE:FILE:LINE","commit":"...","author":"...","date":"...","message":"..."}`

For each record, produce one markdown checklist item based on TYPE:
- SECRET_EXFIL: review and remove exfiltration; verify call legitimacy; rotate exposed credentials
- DYNAMIC_EXEC: audit dynamic execution; replace eval/exec with safer alternatives; sanitize inputs
- OBFUSCATION: decode and investigate; if legitimate add a comment; if malicious remove and investigate
- DANGEROUS_OPS: validate all file paths; use safe operation alternatives; add permission checks
- SUSPICIOUS_DOMAIN: verify domain legitimacy; remove if suspicious; replace with internal service
- SUSPICIOUS_KEYWORDS: determine intent; remove if malicious or rename if legitimate; review history
- Other: investigate the pattern; review for security risk; remediate if malicious; document findings

Format:
- [ ] **Task N**: [Action] in `FILE:LINE`
  - [Step 1]
  - [Step 2]
  - [Step 3]
  - Forensics: introduced in commit `COMMIT` by AUTHOR on DATE ("MESSAGE") [omit if commit == "unknown"]

Output only markdown. No preamble, no code fences.