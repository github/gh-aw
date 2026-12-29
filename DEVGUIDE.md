# Developer Guide

## Development Environment Setup

### 1. Clone and Setup Repository

```bash
# Clone the repository
git clone https://github.com/github/gh-aw.git
cd gh-aw
```

### 2. Install Development Dependencies

```bash
# Install basic Go dependencies
make deps

# For full development (including linter)
make deps-dev
```

Run `make check-npm-1es` to verify that every exact npm registry dependency in
the tracked lockfiles is available through the Microsoft 1ES public npm feed.
This downloads metadata and tarballs into a temporary cache, including dev,
transitive, and platform-specific optional dependencies, without installing
packages, running lifecycle scripts, or changing npm configuration or lockfiles.
Registry entries without `resolved` are checked too; npm supports omitting that
field with [`omit-lockfile-registry-resolved`](https://docs.npmjs.com/cli/v11/using-npm/config#omit-lockfile-registry-resolved).
Git, local, and private-registry dependencies are reported separately and still
require their own network access. The command fails if a registry package
cannot be downloaded; caching an upstream version may require feed permissions.
Failures report the unavailable pinned version and its lockfile locations;
the check does not search for replacements or suggest dependency upgrades.

### 3. Build and Verify Development Environment

```bash
# Verify GitHub CLI is authenticated
gh auth status

# Run all tests to ensure everything works
make test

# Check code formatting
make fmt-check

# Run linter (may require golangci-lint installation)
make lint

# Build and test the binary
make build
./gh-aw --help
```

### 4. Install the Extension Locally for Testing

```bash
# Install the local version of gh-aw extension
make install

# Verify installation
gh aw --help
```

## Common Development Tasks

This section provides quick answers to common development scenarios. The repository has 75+ Makefile targets - this guide helps you find the right command quickly.

### I want to...

#### Test my code changes quickly
```bash
make test-unit  # Fast unit tests (~25s, recommended for development)
```
**When to use**: During active development for rapid feedback on your changes.

#### Run all tests before committing
```bash
make test  # All tests including integration (~30s)
```
**When to use**: Before creating a PR to ensure comprehensive validation.

#### Build the gh-aw binary
```bash
make build  # Includes sync-templates and sync-action-pins (~1.5s)
```
**When to use**: After making code changes to compile the binary.

**Note**: The build automatically syncs:
- Templates from `.github/` to `pkg/cli/templates/`
- Action pins from `.github/aw/actions-lock.json` to `pkg/actionpins/data/action_pins.json` and `pkg/workflow/data/action_pins.json`

#### Validate everything before committing
```bash
make agent-finish  # Complete validation (~10-15s)
```
**What it does**: Runs deps-dev, fmt, lint, build, test-all, fix, recompile, dependabot, generate-schema-docs, generate-agent-factory, and security-scan.

**When to use**: Before committing to ensure everything passes CI checks.

#### Format my code
```bash
make fmt  # Format Go, JavaScript, and JSON files
```
**When to use**: Before committing or when linter reports formatting issues.

#### Run the linter
```bash
make lint  # Full linting (includes format check) (~5.5s)
```
**When to use**: To catch code quality issues before committing.

#### Run linter on only changed files (faster)
```bash
make golint-incremental BASE_REF=origin/main  # 50-75% faster on PRs
```
**When to use**: During development to get quick feedback on your changes.

#### Compile a specific workflow
```bash
./gh-aw compile .github/workflows/my-workflow.md
```
**When to use**: Testing individual workflow compilation.

#### Compile against a different actions repository

When developing changes to `github/gh-aw-actions`, compile workflows against your fork or branch before the changes are released:

```bash
# Compile against a fork with a specific branch or SHA
./gh-aw compile --action-mode action \
  --actions-repo myorg/my-aw-actions \
  --action-tag my-feature-branch \
  .github/workflows/my-workflow.md

# Compile against the default repo pinned to a specific SHA
./gh-aw compile --action-mode action \
  --action-tag abc123def456 \
  .github/workflows/my-workflow.md
```

Flags:
- `--action-mode action` — Required when using `--actions-repo`. References actions as GitHub Actions from the external repository instead of inlining scripts locally.
- `--actions-repo <owner/repo>` — Override the default `github/gh-aw-actions` repository (e.g., a personal fork).
- `--action-tag <tag-or-sha>` — Pin action references to a specific tag, branch, or commit SHA.

**When to use**: Validating workflow compilation against a feature branch in `github/gh-aw-actions` before a release.

#### Compile against a specific gh-aw branch, tag, or SHA

When developing changes to `github/gh-aw` itself, you can E2E-test the compiled workflows produced by an external repo against a specific revision of `gh-aw` using the `--gh-aw-ref` convenience flag.

> [!IMPORTANT]
> The `gh-aw` binary you invoke should come from a **parallel checkout of `github/gh-aw` at the same ref** you pass to `--gh-aw-ref`. The flag only controls the refs emitted into the compiled `.lock.yml` files — it does *not* fetch a different compiler. Compiling with one version of `gh-aw` while emitting refs to a different version will silently mix incompatible compiler output and action scripts.

Typical end-to-end loop:

```bash
# 1. Check out github/gh-aw at the target ref in a sibling directory and build
git clone -b <REF> https://github.com/github/gh-aw.git ~/gh-aw && make -C ~/gh-aw build

# 2. From your downstream repo, compile workflows using that binary + ref
cd ~/my-repo
~/gh-aw/gh-aw compile --gh-aw-ref <REF> .github/workflows/*.md

# 3. Commit the regenerated .lock.yml files and push so GitHub Actions runs them
git commit -am "Pin workflows to gh-aw@<REF> for latest fix"
git push
```

Examples of valid `<REF>` values:

```bash
# Main branch
~/gh-aw/gh-aw compile --gh-aw-ref main .github/workflows/my-workflow.md

# Feature branch
~/gh-aw/gh-aw compile --gh-aw-ref my-feature-branch .github/workflows/my-workflow.md

# Specific commit SHA
~/gh-aw/gh-aw compile --gh-aw-ref abc123def456 .github/workflows/my-workflow.md
```

When a branch or tag name is supplied, the compiler resolves it to its commit SHA at compile time using the GitHub API, so the baked-in ref is immutable. Passing a full 40-character SHA skips the resolution call.

This emits action references of the form `github/gh-aw/actions/setup@<SHA>` in the compiled `.lock.yml` files. It is exactly equivalent to passing `--action-mode release --action-tag <sha>` and exists as a single, mnemonic flag for the `gh-aw`-developer workflow.

**When to use**: Running a downstream workflow against an unreleased branch of `gh-aw` to validate changes before merging. This flag is for developers of `gh-aw` itself; end users should rely on released versions instead.

#### Watch and auto-compile workflows on changes
```bash
make watch  # Or: ./gh-aw compile --watch
```
**When to use**: Developing workflows with live reload.

#### Recompile all workflows after code changes
```bash
make recompile  # Recompile all .md workflows to .lock.yml
```
**When to use**: After modifying compiler code or workflow templates.

**Critical**: Always run this after changing workflow compilation logic.

#### Install dependencies for the first time
```bash
make deps      # Install Go and npm dependencies (~1.5min first run)
make deps-dev  # Add development tools like linter (~5-8min)
```
**When to use**: Fresh clone setup or after dependency changes.

#### Clean build artifacts
```bash
make clean  # Remove binaries, coverage files, security reports, etc.
```
**When to use**: To start fresh or troubleshoot build issues.

#### Run security scans
```bash
make security-scan  # Run gosec and govulncheck
```
**When to use**: Before releases or when checking for vulnerabilities.

#### Run performance benchmarks
```bash
make bench               # Run all benchmarks (~30s)
make bench-compare       # Run with more iterations for benchstat comparison
make bench-memory        # Memory profiling with pprof output
```
**When to use**: Measuring compilation performance, detecting regressions, or optimizing.

**Interpreting results**:
- **ns/op**: Nanoseconds per operation (lower is better)
- **B/op**: Bytes allocated per operation (lower is better)
- **allocs/op**: Number of allocations per operation (lower is better)

**Performance baselines**:
- Simple workflows: <100ms compilation time
- Complex workflows: <500ms compilation time
- MCP-heavy workflows: <1s compilation time

**Comparing benchmark results**:
```bash
make bench                    # Baseline run, saves to bench_results.txt
# Make code changes
make bench-compare            # Comparison run, saves to bench_compare.txt
benchstat bench_results.txt bench_compare.txt  # Compare results
```

**Memory profiling**:
```bash
make bench-memory                # Generate mem.prof and cpu.prof
go tool pprof -http=:8080 mem.prof  # Interactive memory analysis
go tool pprof -http=:8080 cpu.prof  # Interactive CPU analysis
```

#### Check for slow tests
```bash
make test-perf  # Shows 10 slowest tests with timing
```
**When to use**: Optimizing test suite performance.

#### Validate workflows with actionlint
```bash
make actionlint  # Depends on build
```
**When to use**: Ensure compiled workflows are valid GitHub Actions.

#### Update GitHub Actions to latest versions
```bash
make update  # Update actions, sync pins, rebuild
```
**When to use**: Updating action versions in workflows.

### The Golden Path

For most development work, follow this sequence:

```bash
# 1. First time only - install dependencies
make deps deps-dev  # ~6-10min first time

# 2. After making code changes - build
make build  # ~1.5s

# 3. During development - fast feedback
make test-unit  # ~25s

# 4. Before committing - comprehensive validation
make agent-finish  # ~10-15s
```

### When to Use Each Test Target

The project has several test targets optimized for different scenarios:

| Target | Speed | What It Tests | Use When |
|--------|-------|---------------|----------|
| `test-unit` | ~30s selected runtime, plus compilation | Impacted unit tests, not full coverage | **Recommended** for rapid iteration during development |
| `test-unit-fast` | Varies | Full fast partition; excludes measured >=10s tests | Broad fast feedback |
| `test-unit-slow` | Varies | Measured >=10s top-level tests | Repository sweeps and slow runtime regressions |
| `test-unit-all` | Varies | Both unit partitions | Full Go unit coverage |
| `test` | ~30s | Unit + all integration tests | Before committing, comprehensive validation |
| `test-integration-compile` | Varies | Workflow compilation integration tests | Testing compiler changes specifically |
| `test-integration-mcp-playwright` | Varies | MCP Playwright integration | Testing Playwright MCP functionality |
| `test-integration-mcp-other` | Varies | Other MCP integration tests | Testing GitHub/Config MCP features |
| `test-integration-logs` | Varies | Log parsing and analysis | Testing log-related functionality |
| `test-integration-workflow` | Varies | Workflow package integration | Testing workflow compilation end-to-end |
| `test-all` | ~30s | Go + JavaScript tests | Complete test coverage |
| `test-js` | Varies | JavaScript-only tests | Testing JS action code |
| `test-security` | Varies | Security regression tests | Validating security fixes |
| `test-coverage` | Varies | Tests with coverage report | Analyzing test coverage |
| `test-perf` | Varies | All tests + timing analysis | Finding slow tests |

**Quick decision guide**:
- **Developing a feature?** → `make test-unit`
- **Ready to commit?** → `make test` or `make agent-finish`
- **Changed compiler code?** → `make test-integration-compile`
- **Working on JavaScript?** → `make test-js`
- **Security-sensitive change?** → `make test-security`

### Expected Output and Timing

| Command | Approximate Time | Expected Output |
|---------|-----------------|-----------------|
| `make build` | ~1.5s | Binary created: `./gh-aw` |
| `make test-unit` | ~25s | All unit tests pass |
| `make test` | ~30s | All tests pass (unit + integration) |
| `make lint` | ~5.5s | Code quality checks pass |
| `make fmt` | ~2s | Code formatted successfully |
| `make deps` | ~1.5min (first run) | Dependencies installed |
| `make deps-dev` | ~5-8min (first run) | Dev tools installed |
| `make agent-finish` | ~10-15s | Complete validation passes |
| `make recompile` | Varies | All workflows compiled |
| `make clean` | ~5s | Build artifacts removed |

### Common Error Scenarios

#### "golangci-lint is not installed"
**Solution**: Run `make deps-dev` to install development dependencies.

#### "Node.js version X is not supported"
**Solution**: Use the Dev Container or GitHub Codespace — generic dev environments are not supported (see [CONTRIBUTING.md](CONTRIBUTING.md#prerequisites)).

#### Test failures after `git pull`
**Solution**: Rebuild dependencies and binary:
```bash
make deps
make build
make test
```

#### Workflows fail to compile
**Solution**: Ensure you've built the latest binary and synced templates:
```bash
make build
make recompile
```

#### Schema changes not taking effect / stale schema errors
Files under `pkg/parser/schemas/` are embedded in the binary at compile time via
`//go:embed`. Changing those JSON files without rebuilding means the running binary
still holds the old schema.

**Solution**: Rebuild after any schema edit:
```bash
make build
```

Running `go test ./pkg/parser/...` (or `make test-unit`) validates that every
embedded schema is well-formed JSON via the `TestEmbeddedSchemasAreValid` test,
but it does **not** rebuild the `./gh-aw` CLI.  If you need the running CLI to
reflect your schema edits, `make build` is still required.

The `make check-stale-schema-binary` target (also run as part of `make lint`) uses
`git diff` to detect schema-file changes and verifies the binary is up to date.

#### "cannot find package" errors
**Solution**: Clean and reinstall dependencies:
```bash
make clean
make deps
make build
```

## Workflow Compilation

### Workflow Types and Compilation Expectations

The repository contains two types of workflow files:

#### 1. Standalone Workflows (Main Workflows)
- Located in `.github/workflows/*.md`
- **Must have** an `on:` trigger that defines when they run
- Can be compiled directly with `./gh-aw compile <workflow>.md`
- **Expected compilation rate**: 100% of standalone workflows should compile successfully

Example:
```yaml
---
on:
  issues:
    types: [opened]
engine: copilot
---
```

#### 2. Shared Workflow Components
- Located in `.github/workflows/shared/**/*.md`
- **Do NOT have** an `on:` trigger (they are partial configurations)
- Meant to be imported using the `imports:` field in other workflows
- **Cannot be compiled directly** - this is expected behavior

Example shared workflow:
```yaml
---
safe-outputs:
  app:
    app-id: ${{ vars.APP_ID }}
    private-key: ${{ secrets.APP_PRIVATE_KEY }}
---
```

To use a shared workflow:
```yaml
---
on:
  issues:
    types: [opened]
imports:
  - .github/workflows/shared/app-config.md
engine: copilot
---
```

### Compilation Success Rate

As of the latest audit:
- **Total workflow files**: 175
- **Standalone workflows**: 127 (100% compile successfully)
- **Shared components**: 48 (intentionally cannot be compiled directly)

### Why Shared Workflows Don't Compile

Shared workflows are reusable configuration fragments that:
1. Provide common configuration (e.g., safe-outputs, MCP server configs)
2. Are imported and merged into standalone workflows during compilation
3. Don't need triggers since they inherit context from the importing workflow

If you try to compile a shared workflow directly, you'll see a helpful error message explaining this pattern.

## Build Tools

This project uses `tools.go` to track build-time tool dependencies. This ensures everyone uses the same tool versions.

### Install Tools

```bash
make tools
```

This installs all tools listed in `tools.go` at the versions specified in `go.mod`:

- **golangci-lint**: Go linter with comprehensive checks
- **actionlint**: GitHub Actions workflow linter
- **gosec**: Go security linter
- **gopls**: Go language server for IDE support
- **govulncheck**: Go vulnerability scanner

### Adding a New Tool

1. Add blank import to `tools.go`:
   ```go
   _ "github.com/example/tool/cmd/tool"
   ```

2. Update dependencies:
   ```bash
   go get github.com/example/tool/cmd/tool@latest
   go mod tidy
   ```

3. Install: `make tools`

### Tool Version Management

Tool versions are locked in `go.mod` and `go.sum`, ensuring:

- **Consistency**: Same tool versions in CI and local development
- **Reproducibility**: Tool versions are version-controlled
- **Simplicity**: Single command to install all tools
- **Discoverability**: `tools.go` shows all build tools at a glance

```bash
# Install the local version of gh-aw extension
make install

# Verify installation
gh aw --help
```

## Testing

### Test Structure

The project has comprehensive testing at multiple levels:

#### Unit Tests
```bash
# Run specific package tests
go test ./pkg/cli -v
go test ./pkg/parser -v  
go test ./pkg/workflow -v

# Run all unit tests
make test
```

#### End-to-End Tests
```bash
# Comprehensive test validation
make test-script
```

### Adding New Tests

1. **Unit tests**: Add to `pkg/*/package_test.go`
2. **Follow existing patterns**: Look at current tests for structure

### CI Test Artifacts

The CI workflow generates JSON test result artifacts with timing information that can be downloaded and analyzed:

#### Available Artifacts

- **test-result-cgo-unit-***: CGO fast and slow shard artifacts, each containing `test-result-unit-SHARD.json`
- **test-result-integration-*.json**: Integration test results for each test group

#### JSON Format

Each test result file contains newline-delimited JSON (ndjson) with test events:

```json
{"Time":"2025-12-12T13:17:30Z","Action":"pass","Package":"github.com/github/gh-aw/pkg/logger","Elapsed":0.022}
```

Key fields:
- `Time`: ISO 8601 timestamp
- `Action`: Test event (`start`, `run`, `pass`, `fail`, `output`)
- `Package`: Go package being tested
- `Test`: Test name (if applicable)
- `Elapsed`: Test duration in seconds
- `Output`: Test output (for `output` actions)

#### Analyzing Test Timing

To extract timing information from artifacts:

```bash
# Download artifacts from a workflow run
gh run download <run-id> --pattern 'test-result-cgo-unit-*' --dir "$TMPDIR/cgo-results"

# Extract slowest tests
find "$TMPDIR/cgo-results" -name '*.json' -exec cat {} + | jq -r 'select((.Action == "pass" or .Action == "fail") and .Test != null and (.Test | contains("/") | not)) | "\(.Elapsed)s \(.Package) \(.Test)"' | sort -rn | head -20

# Get package-level timing
find "$TMPDIR/cgo-results" -name '*.json' -exec cat {} + | jq -r 'select((.Action == "pass" or .Action == "fail") and .Test == null) | "\(.Elapsed)s \(.Package)"' | sort -rn
```

See [CGO unit-test timing](CONTRIBUTING.md#cgo-unit-test-timing) for the measured
slowest tests, failure timing, and fast/slow front-door selection contract.

#### Mining Test Data

The JSON format enables various analyses:
- Identify slow tests across multiple runs
- Track test performance trends over time
- Detect flaky tests by comparing results
- Generate test execution reports

## CLI Command Development

When developing new CLI commands for `gh aw`, follow these established patterns and conventions to maintain consistency across the codebase.

### Quick Start Guide

1. **Create command file**: `pkg/cli/command_name_command.go`
2. **Create test file**: `pkg/cli/command_name_command_test.go`
3. **Follow the structure pattern** (see below)
4. **Use standard flags** from `flags.go`
5. **Implement comprehensive tests**
6. **Run validation**: `make agent-finish`

### Standard Command Structure

```go
package cli

import (
    "fmt"
    "os"
    
    "github.com/github/gh-aw/pkg/console"
    "github.com/github/gh-aw/pkg/logger"
    "github.com/spf13/cobra"
)

// Logger with namespace following cli:command_name convention
var commandLog = logger.New("cli:command_name")

// NewCommandNameCommand creates the command
func NewCommandNameCommand() *cobra.Command {
    cmd := &cobra.Command{
        Use:   "command-name <arg>",
        Short: "Brief description under 80 chars (no period)",
        Long: `Detailed description with context and examples.

This command:
- Does something useful
- Validates inputs
- Provides helpful feedback

Examples:
  gh aw command-name arg              # Basic usage
  gh aw command-name arg -v           # Verbose output
  gh aw command-name arg --flag val   # With options`,
        Args: cobra.ExactArgs(1),
        RunE: func(cmd *cobra.Command, args []string) error {
            // Parse flags
            verbose, _ := cmd.Flags().GetBool("verbose")
            flagValue, _ := cmd.Flags().GetString("flag-name")
            
            // Call main function
            return RunCommandName(args[0], flagValue, verbose)
        },
    }
    
    // Add flags
    cmd.Flags().StringP("flag-name", "f", "default", "Flag description")
    
    return cmd
}

// RunCommandName executes the command logic (testable)
func RunCommandName(arg string, flagValue string, verbose bool) error {
    commandLog.Printf("Starting: arg=%s, flag=%s", arg, flagValue)
    
    // Validate inputs early
    if arg == "" {
        return fmt.Errorf("argument cannot be empty")
    }
    
    // Execute logic
    result, err := processCommand(arg, flagValue)
    if err != nil {
        commandLog.Printf("Failed: %v", err)
        return fmt.Errorf("failed to process: %w", err)
    }
    
    // Output results
    fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(result))
    
    commandLog.Print("Completed successfully")
    return nil
}
```

### Naming Conventions

| Element | Pattern | Example |
|---------|---------|---------|
| **Command file** | `*_command.go` | `audit_command.go` |
| **Test file** | `*_command_test.go` | `audit_command_test.go` |
| **Logger** | `cli:command_name` | `logger.New("cli:audit")` |
| **Constructor** | `NewXCommand()` | `NewAuditCommand()` |
| **Runner** | `RunX(...)` | `RunAuditWorkflowRun(...)` |
| **Config** | `XConfig` | `AuditConfig` |

### Standard Flags

Use helper functions from `flags.go` for consistency:

```go
import "github.com/github/gh-aw/pkg/cli"

// Add common flags
addEngineFlag(cmd)          // --engine/-e (Override AI engine)
addRepoFlag(cmd)            // --repo/-r (Target repository)
addOutputFlag(cmd, dir)     // --output/-o (Output directory)
addJSONFlag(cmd)            // --json/-j (JSON output)
```

**Reserved short flags**: `-v` (verbose), `-e` (engine), `-r` (repo), `-o` (output), `-j` (json), `-f` (force/file), `-w` (watch)

### Output and Error Handling

**All output must go to stderr** (except JSON):

```go
// ✅ CORRECT - Console formatted, stderr
fmt.Fprintln(os.Stderr, console.FormatSuccessMessage("Success"))
fmt.Fprintln(os.Stderr, console.FormatInfoMessage("Processing..."))
fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Warning"))
fmt.Fprintln(os.Stderr, console.FormatErrorMessage(err.Error()))

// ❌ INCORRECT - Plain output, stdout
fmt.Println("Success")
fmt.Printf("Status: %s\n", status)
```

**Error wrapping with context**:

```go
// ✅ CORRECT - Context + wrapping
if err != nil {
    return fmt.Errorf("failed to process workflow: %w", err)
}

// ❌ INCORRECT - No context
if err != nil {
    return err
}
```

### Testing Requirements

Every command needs comprehensive table-driven tests:

```go
func TestRunCommand(t *testing.T) {
    tests := []struct {
        name      string
        input     string
        expected  string
        shouldErr bool
    }{
        {
            name:      "valid input",
            input:     "test",
            expected:  "Success",
            shouldErr: false,
        },
        {
            name:      "empty input",
            input:     "",
            shouldErr: true,
        },
        {
            name:      "invalid format",
            input:     "invalid@",
            shouldErr: true,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            result, err := RunCommand(tt.input)
            
            if tt.shouldErr {
                assert.Error(t, err)
            } else {
                assert.NoError(t, err)
                assert.Equal(t, tt.expected, result)
            }
        })
    }
}
```

**Test coverage requirements**:
- Valid inputs
- Invalid inputs (empty, malformed, out-of-range)
- Edge cases (nil, empty arrays, boundary values)
- Flag combinations
- Error conditions

### Help Text Guidelines

**Short description**:
- Under 80 characters
- Action-oriented (starts with verb)
- No period at the end
- Clear and concise

**Long description**:
- Overview (what it does)
- Context (when to use)
- Details (behavior, options)
- Minimum 3 practical examples

**Include WorkflowIDExplanation** for workflow commands:

```go
import "github.com/github/gh-aw/pkg/cli"

Long: `Description...

` + cli.WorkflowIDExplanation + `

Examples:
  ...`,
```

### Command Development Checklist

When creating a new command, verify:

- [ ] File named `*_command.go` in `pkg/cli/`
- [ ] Logger: `logger.New("cli:command_name")`
- [ ] `NewXCommand()` and `RunX()` functions defined
- [ ] Short description < 80 chars, no period
- [ ] Long description with 3+ examples
- [ ] Standard flags used where applicable
- [ ] Input validation implemented early
- [ ] Console formatting for all output
- [ ] All output to stderr (except JSON)
- [ ] Errors wrapped with context
- [ ] Test file `*_command_test.go` created
- [ ] Table-driven tests with multiple scenarios
- [ ] Valid, invalid, and edge case tests
- [ ] `make test-unit` passes
- [ ] `make agent-finish` passes

### File Organization Patterns

**Simple commands** (< 500 lines): Single file
```
command_name_command.go
command_name_command_test.go
```

**Complex commands** (> 500 lines): Split into focused files
```
command_name_command.go       # Command definition
command_name_config.go        # Configuration types
command_name_helpers.go       # Utility functions
command_name_validation.go    # Validation logic
command_name_orchestrator.go  # Main orchestration
```

### Comprehensive Documentation

For complete command development patterns including:
- Anti-patterns to avoid
- Complete examples with tests
- Error handling best practices
- Advanced patterns for complex commands

See: **[scratchpad/cli-command-patterns.md](scratchpad/cli-command-patterns.md)**

### Related Guidelines

- **Testing**: [scratchpad/testing.md](scratchpad/testing.md) - Comprehensive testing framework
- **Console Output**: [.github/skills/console-rendering/SKILL.md](.github/skills/console-rendering/SKILL.md) - Output formatting
- **Error Messages**: [.github/skills/error-messages/SKILL.md](.github/skills/error-messages/SKILL.md) - Error message style
- **Code Organization**: [scratchpad/code-organization.md](scratchpad/code-organization.md) - File structure patterns

## Debugging and Troubleshooting

### Common Development Issues

#### Build Failures
```bash
# Clean and rebuild
make clean
make deps-dev  # Use deps-dev for full development dependencies
make build
```

#### Test Failures
```bash
# Run specific test with verbose output
go test ./pkg/cli -v -run TestSpecificFunction

# Check test dependencies
go mod verify
go mod tidy
```

#### Linter Issues
```bash
# Fix formatting issues
make fmt

# Address linter warnings
make lint

# Validate workflows with actionlint
make actionlint
```

### Local Incremental Linting

Speed up linting by only checking changed files:

```bash
# Lint changes since origin/main
make golint-incremental BASE_REF=origin/main

# This is what CI uses on PRs - 50-75% faster!
```

This runs the same incremental linting strategy as CI, checking only files changed since the base reference. It's particularly useful when working on pull requests where you want quick feedback on your changes without waiting for a full repository scan.

The incremental approach uses `golangci-lint --new-from-rev` to analyze only the files that differ from the specified base reference, providing significant performance improvements:
- **Full lint** (`make lint`): Scans entire repository
- **Incremental lint** (`make golint-incremental`): Scans only changed files - typically 50-75% faster on PRs

**When to use each approach:**
- Use `make golint-incremental BASE_REF=origin/main` during development for fast feedback
- Use `make lint` before final commits to ensure comprehensive coverage

## Security Scanning

The project includes automated security scanning to detect vulnerabilities, code smells, and dependency issues.

### Running Security Scans Locally

```bash
# Run all security scans (gosec, govulncheck)
make security-scan

# Run individual scans
make security-gosec      # Go security linter
make security-govulncheck # Go vulnerability database check
```

### Security Scan Tools

- **gosec**: Static analysis tool for Go that detects security issues in source code
- **govulncheck**: Official Go tool that checks for known vulnerabilities in dependencies

### Interpreting Results

#### Gosec Results
- Results are saved to `gosec-report.json`
- Review findings by severity (HIGH, MEDIUM, LOW)
- False positives can be suppressed with `// #nosec G<rule-id>` comments

#### Govulncheck Results
- Shows vulnerabilities in direct and indirect dependencies
- Indicates if vulnerable code paths are actually called
- Update affected dependencies to resolve issues

### Suppressing False Positives

#### Gosec
```go
// Suppress a specific rule
// #nosec G104
err := someFunction() // Error explicitly ignored

// Suppress multiple rules
// #nosec G101 G102
secret := "example" // Known test value
```

#### Govulncheck
- No inline suppression available
- Update dependencies or document accepted risks in security review

### CI/CD Integration

Security scans run automatically on:
- Daily scheduled scan (6:00 AM UTC)
- Manual workflow dispatch

Results are uploaded to the GitHub Security tab in SARIF format.

### Security Scanning Exclusions

For comprehensive documentation of gosec security exclusions, see **<a>Gosec Security Exclusions</a>**.

This documentation provides:
- Complete list of global and file-specific exclusions
- CWE mappings for compliance tracking
- Detailed rationale and mitigation strategies
- Suppression guidelines for `#nosec` annotations
- Compliance and audit trail information

### Development Tips

1. **Use verbose testing**: `go test -v` for detailed output
2. **Run tests frequently**: Ensure changes don't break existing functionality
3. **Check formatting**: Run `make fmt` before committing
4. **Validate thoroughly**: Use `go run test_validation.go` before pull requests
5. **Follow PR lifecycle discipline**:
   - Open PRs as **draft**
   - Move to **Ready for review** and approve required CI workflows
   - Run the `pr-finisher` skill (automates final review/check/mergeability hardening) to get to green
   - For features that deeply impact the engine, add the `smoke` label and approve workflows
   - If no smoke run is queued after setting `smoke`, or additional changes require another smoke run, toggle the `smoke` label (remove and re-add), then approve workflows again
   - For changes to model routing (`engine.model-routing`), add the `smoke-routing` label and approve workflows. It runs nine routed smokes on the PR's code:
     - `smoke-copilot-routed`: Copilot CLI with routing and no sub-agents. It also runs the default threat-detection engine on a pinned model, and a detection-job post-step checks that detection completed on that model without routing (`D1`–`D3`)
     - `smoke-claude-routed`: Claude Code with routing on `model-provider: github`; AWF filters candidates to `/v1/messages` and the main agent must use `/v1/messages`
     - `smoke-pi-routed`: pi with routing and two cross-family declared sub-agents (Claude and GPT)
     - `smoke-codex-routed`: Codex with routing on `model-provider: github` over `gpt-5.6-*` candidates; the main agent must use `/responses`, `H2` fails unless the proxy-selected effort is `max`, and `H3` fails unless every main-agent request the proxy recorded (`firewall.model_routing` `stage: request`) has `requestedEffort` equal to the selected effort
     - `smoke-copilot-sdk-routed`: Copilot SDK with routing and pinned (`claude-haiku-4.5`), `router/economy`, and `auto` sub-agents under a GPT main agent
     - `smoke-copilot-routed-steering`: Copilot CLI with routing on one model and a 7-credit `max-ai-credits` budget; the main agent must stop on the AWF AI-credit steering notice and finish under budget
     - `smoke-copilot-routed-claude`: Copilot CLI with routing over a Claude-only pool in `mode: auto`; the main agent must use `/chat/completions`
     - `smoke-pi-routed-claude`: pi with routing over a Claude-only pool in `mode: robust`; pi follows AWF's selected endpoint, so the main agent must use `/chat/completions`
     - `smoke-copilot-sdk-routed-claude`: Copilot SDK with routing over `claude-haiku-5.5` and a GPT sub-agent on `/responses`
   - Each routed smoke's post-step (`actions/setup/js/smoke_model_routing_assertions.cjs`) checks runner- and proxy-written evidence, not the agent's reply. Every failed check logs its ID (`R1`–`R4`, `S1`–`S5`, `M1`, `P1`, `E1`, `E2`, `U1`–`U3`, `H2` for the Codex smoke, and `T1`–`T4` for the steering smoke) with the observed model, endpoint, status, event or steering notice, so the step log is enough to diagnose a failure
   - `U1`–`U3` check the unified session (`usage/aw_session.jsonl`) that audit, logs and footers read: `U1` no `session.collection_warning`; `U2` exactly one agent-phase `model.inventory` (with `copilotInventory`, a configured `copilot` endpoint with models); `U3` one successful `model.resolution` for each role in the smoke's explicit `resolutionRoles`. The unrouted engine smokes (`smoke-copilot`, `smoke-copilot-sdk`, `smoke-claude`, `smoke-claude-on-copilot`, `smoke-codex`, `smoke-pi`) run `E2` and `U1`–`U3` alone through `sessionContractMain`
   - A routed smoke opts in to `U1`–`U3` by setting `expectModelInventory: true`, `copilotInventory: true` or a `resolutionRoles` array (`[]` requires no roles); `false` flags do not opt in. `U2` runs when `expectModelInventory` or `copilotInventory` is true. If neither is true, the log explicitly reports `U2 not evaluated`. With `expectModelInventory: true`, missing inventory evidence fails gracefully as `FAIL U2 ... observed 0`; it does not throw. A missing session instead fails `E2` and logs `U1–U3 not evaluated`. Unavailable evidence paths also fail `E2`. Repeated `U1` warnings are grouped by `(code, path)` with a count and an example line when available; every distinct pair remains visible
   - `label_command` removes the `smoke-routing` label when the runs start. To run them again, re-add the label, then approve workflows again

## Release Process

## Architectural Patterns

Understanding the architectural patterns used in this codebase will help you make consistent contributions.

### Core Design Patterns

#### 1. Where compiler behavior belongs

In `pkg/workflow`, `make lint-stepyaml` checks generated steps and job
settings, and `make lint-workflowwrite` checks writes to resolved workflows.
Neither has an exception list. `make lint-broadparam` checks function inputs.
Its [baseline](pkg/linters/broadparam/exceptions.txt) records existing broad
inputs so narrowing one helper does not force changes through every caller.
Remove entries when functions disappear or lose their last broad input.
Never add entries. All three checks ignore `//nolint`.

Steps cannot supply a YAML writer. The shared writer handles generated steps;
only the external engine adapter can preserve engine-supplied text.
`stepyaml` restricts authored constructors, `WithAuthorText` and external
engine adapters to the functions that read
or adapt author and engine input. Using them for generated scripts would
skip the check that expressions pass through `Env`.

| Rule | Before | After |
|---|---|---|
| Build steps as data | Join lines to write a metadata chunk step. | Append an `actions.RunStep` or `actions.ActionStep` with `job.steps.Append(jobsteps.Generated(step, nil))`. Pass script expressions through `Env`. Never use authored mappings for generated steps. |
| Finish the workflow before reading it | Each job decides whether to use samples. | Choose `useSamples` in [bindBuildSettings](pkg/workflow/compiler_policy.go) before building jobs. Read the bound value without changing the resolved workflow. |
| Keep one type per lifetime | Give a job builder the compiler or the file reader. | `Compiler` owns defaults, shared lookups and prior manifests. A [resolver](pkg/workflow/compiler_types.go) reads one source file. A [compilation](pkg/workflow/compiler_types.go) binds its own settings, action references, engines and results without embedding either. Return runtime requirements in `CompileResult`. |
| Pass only what is used | Give a step helper the workflow to get a script. | Pass the script string. Keep `EngineRun` at the [executor boundary](pkg/workflow/agentic_engine.go) when that's the required interface. |

For repository-dependent values and inputs a caller may edit after parsing, use
[bindWorkflow](pkg/workflow/compiler_policy.go) on the build's private copy.
For example, resolve worker policy and set the worker run name there. Keep `validateWorkflowData`
and its checks read-only: repeating a check must not change the workflow.

For a source-only setting, follow `DailyAICredits` in [resolveSettingsFeatures](pkg/workflow/feature_slices.go).
Decode the main value and ordered imports with `resolveImportedSectionValue` (or
`resolveImportedSection` if merging can fail). Return the typed value in `settingsFeatures`,
pass it directly to dependent checks, and copy it into the workflow only in
[assembleWorkflow](pkg/workflow/compiler_orchestrator_workflow.go).
Keep source settings read-only. Resolve steps, triggers and safe outputs independently,
then compute defaults from their results. [chooseModel](pkg/workflow/model_routing_default.go)
tests private candidates and returns only the selected model, provider, routing and
automatic routing notice. Never update the author's engine to test a candidate.

Put defaults that depend on several sections in [applyDefaults](pkg/workflow/tools.go),
after imports, safe outputs and triggers are resolved. Return them in `resolvedDefaults`.
For example, apply the shared GitHub App to declared tools before adding the implicit
read-only GitHub tool. Use `commandGenerated` for concurrency, not the final trigger YAML.

For an `on:` option, return its typed value from the feature decoder and
resolve it in [resolveActivationSettings](pkg/workflow/feature_slices.go)
if imports or credential defaults need it. For example, a filter that depends
on command events should instead return a condition after command lowering in
[processOnSectionAndFilters](pkg/workflow/compiler_orchestrator_workflow.go).
Use `combineTriggerConditions` in evaluation order rather than editing the
workflow's `if`. Test the combined condition and check that `make recompile`
preserves comments and leaves existing lock files unchanged.

Use the pinned action reference when building a GitHub script step. `SetEnv`
and `SetWith` keep insertion order. Pass comment text without the `#`:

```go
step := actions.GitHubScript(ref, "core.info(process.env.REPOSITORY)\n")
step.Name = "Report repository"
step.Comment = "Report the repository selected by the caller."
step.Before = map[string]string{"env.BRANCH": "Use the triggering branch."}
step.SetEnv("REPOSITORY", actions.Context("github.repository"))
step.SetEnv("BRANCH", actions.Context("github.ref_name"))
step.SetWith("retries", actions.Number(2))
```

Use `Before["uses"]` for a comment before a field and `RunStep.RunComment`
for a scanner annotation on the `run:` line. Never interpolate expressions
into a script.

For a new job, ask [workflowSetup](pkg/workflow/compiler_yaml_step_generation.go)
for setup with a `jobSetup` naming the job and, if needed, its upstream trace
job and artifact client. Use the returned steps and permission requirements
together. For an isolated job, use `identitySetup` with the setup source and
only the allowed workflow name and ID. It does not inherit telemetry credentials.
Pass the connector routes selected in `buildJobs` through the job inputs.

Resolve authored settings and imports in their owner before consumers read
them. Keep build-specific choices out of the shared source. For an ordinary
warning, use [emitCountedWarning](pkg/workflow/compiler_error_formatter.go)
at the compiler boundary rather than printing or incrementing counts in a
feature. Use `emitCheckedWarning` when delivery must succeed and propagate
its error.

**Before:** To support `link-sub-issue`, a contributor following the old recipe
would write a compiler method to read the workflow, grant issue permissions
and append a dedicated step.

**After:** [The handler descriptor](pkg/workflow/safeoutputs/safe_outputs_handler_registry_issues.go)
binds `LinkSubIssueConfig` to its decoder, issue-write permission and runtime
settings. The [catalog](pkg/workflow/safeoutputs/safe_output_handlers.go)
registers it once. The [job builder](pkg/workflow/compiler_safe_outputs_job_handlers.go)
places the shared handler manager, which dispatches `link_sub_issue` at runtime.

#### 2. Engine Architecture

Each AI engine follows a consistent pattern:

- **Separate files**: `copilot_engine.go`, `claude_engine.go`, `codex_engine.go`
- **Shared utilities**: `engine_helpers.go` contains common functionality
- **Clear interfaces**: All engines implement common methods

Built-in engines supply filtered execution bindings directly from the run
for each role. Imported harnesses use their declared execution environment.
Keep rendered steps at the public engine interface. A detector
override uses its own provider settings and tool grants, not the main
agent's, because it inspects output rather than continuing the agent's work.

The bundled detector supplies its own model, authentication, and generated
`GH_AW_GEMINI_BASE_CONFIG` through its run. Use the same filtering and
override rules as the main launch. The main settings step writes
`.gemini/settings.json` separately; never copy its environment into detection.

For main execution, return an `engineExecution` from `prepareExecution`.
Put Gemini's settings step in `setup` and keep the launch header, command
and filtered environment separate. The main job adds start evidence and
launch-only bindings before rendering that command. Append cleanup steps
such as durable Copilot session capture afterwards. A failed settings step
must leave the agent marked as not started, even if its script mentions
`id: agentic_execution`. Public `GetExecutionSteps` uses `steps(nil)` to
render without main-job additions.

Use `executionHeader` for the launch name, tool comment and step timeout.
For example, a 20-minute AWF budget can give the step 22 minutes for
cleanup. Test that shared rule in `TestAWFStepAndJobTimeoutHeadroom`.
Pass the engine's bindings and approved names to `filteredExecutionEnv`
so gateway and CLI proxy bindings are added only after filtering.
Provider arguments stay in the engine: test Claude's extra CLI arguments
in `TestClaudeEngineArgsInjection`.

**Key Files**:
- `agentic_engine.go` - Base engine interface
- `<engine>_engine.go` - Engine-specific implementation
- `engine_helpers.go` - Shared helper functions
- `engine_helpers_test.go` - Common test utilities

#### 3. Compiler Architecture

Pass plain strings to `Job.Env`, `Job.Outputs` and `Job.Secrets`, including
expressions. The job writer adds YAML quotes. For an empty value, pass an
empty string, not a string containing quote marks.

Pass `*diagnostics.Reporter` from `pkg/workflow/diagnostics` to helpers that
only report messages. For example, `report.Warning(console.FormatWarningMessage(message))`
prints and counts a warning. Use `Notice` for uncounted output, `TipOnce` for
a repeated suggestion, and return the error from `CheckedWarning` when a failed
write must stop compilation. Use the current operation's reporter so worker
output is published in file order and discarded attempts stay silent.

Keep job eligibility separate from step conditions in `evals`. Workflow
questions alone require agent success. A routing judge alone can also run
after failure, with pull request eligibility checked on the job. In a shared
job, pass the success condition to preparation, Decisions and parsing (which
keeps `always()`), and the pull request condition to the judge. This lets
eligible failures reach the judge without asking workflow questions. Render
these conditions with the steps instead of editing finished YAML.

For a value known only after jobs are built, update the generated step's
fields before rendering. Never replace a placeholder across the job: authored scripts can
contain the same text.

For the default GitHub token, record the environment key and both
values in `jobsteps.GeneratedOptions.Tokens` when building the step. For example,
the checkout manifest requests a fallback for `GH_TOKEN`, not for the
author's per-repository credentials. Never infer a recipient from a step
name or ID. Token choices travel with the step when its position changes.
After dry-run replacement and hook placement, only a preceding official
`create-token` in that job selects the minted value. Workload federation
has separate pin, sandbox and permission checks.

Pass GitHub App step options to the token generator instead of editing rendered
YAML. The mint ID also names the optional runtime owner step (`<id>-owner`);
coverage can choose its own ID without renaming a repository in the inputs.
Review authentication tolerates failure of both owner resolution and issuance.
Queue projection uses a fixed owner and tolerates issuance failure only.
The conclusion job's `always()` and missing-key checks gate issuance, not
owner resolution. Keep the warning conditional on a failed mint, not a skip.

Reuse [App token builders](pkg/workflow/apptoken/mint.go) through `jobRefs().mint`
so the job records the credential origin. Use the [broker steps](pkg/workflow/token_broker.go)
for brokered credentials, the [telemetry steps](pkg/workflow/feature_observability.go)
for identity exchange and masking, and [runtime installers](pkg/workflow/runtime_step_generator.go)
for language setup and environment capture. [Node setup](pkg/workflow/nodejs.go)
keeps the version and package-manager cache policy together.

Use `jobsteps.GeneratedOptions.Checkout` to mark a compiler-owned checkout.
Append agent steps in execution order before collecting secret references
for redaction. Do not render intermediate YAML.

When steps arrive late, reserve a named `jobsteps.Slot` between complete steps
in the builder. Use `job.steps.Fill` to check that the target is unique
and valid and shift later slots and checkout origins together. For example,
activation marks the gap before ambient staging or, without ambient folders,
just before upload. Changing a display name no longer moves author steps.

For built-in jobs with setup, mark the pre-step slot after framework setup
and any activation admission check, before masks or downloads. Keep new
setup work in that group so combining step lists cannot move hooks.

Safe outputs reserve the token slot after downloads and issue projection
preparation, before queue controls and checkout. Fill it once handlers are
known. Test the parsed step order with and without artifact staging. Adding
a setup step should never require rebuilding setup to count steps.

Use `Append` while building the initial list. After job registration, use
`Fill` or `Insert` so new token mints are indexed. When adding a telemetry sign-in
step that exchanges a GitHub OIDC token, set `telemetryOIDC` in the same
setup result. The job then gets `id-token: write` even if the step is renamed.
Do not search the rendered job to decide which permissions to grant.

Carry the actions-folder checkout and telemetry identity requirement with
the generated setup steps. Use `job.addSetup` when the job already exists.
For a job built in parts, return `preparedJobSteps` and install both fields
on the candidate job. Keep masks and downloads outside setup. For example,
a remote action tag removes the folder checkout, so the agent can use
`actionsCheckout` instead of generating a second checkout to decide access.
Set `telemetryOIDC` only for direct GitHub OIDC token mints and workload
identity exchanges for OTLP. Job completion grants `id-token: write` after
overrides and before annotation, without matching step IDs. Private-key
App tokens don't need OIDC. Federated App tokens have a separate grant.

Decode each setting once in its owner. Normalize shorthand there and report
decode errors rather than falling back to the authored document.

Ordinary checkout and static threat detection share `renderCheckoutAction`,
not a list of rendered steps. Add ordinary operations such as extra fetches
in `generateCheckoutStepLines`. Detection uses the validated repository, path
and recorded commit, then restores recorded refs and clears sparse markers
in `restoreRefs`. It verifies credentials even after failure. Choose labels
at the call site; never filter generated YAML by step name. Pass the replay
gate to each producer before rendering. For example, runtime checkout and
finalization also require successful preparation. Do not splice conditions
or failure handling into printed steps.

The safe-output job sets one pull request condition on its checkout manager.
Use it when generating each workspace operation, including runtime checkout
and the manifest. For example, owner resolution needs only the pull request
condition, while an optional App token also checks for its credentials.
Keep push access scoped to the selected destination.

For inline sub-agents the compiler supplies effective roles, provider and
alias matches, runtime capabilities and image availability for each run.
`pkg/workflow/subagentrouting` reserves explicit slots first, then admits
automatic prompts before size aliases in filename order. With 17 eligible
`auto` reviewers, one router starts, 16 prompts are staged, and all 17
roles can use the router and be reported by name. Use the sidecar decision
for images, the staged list for restore and launch, and the role map for
declarations and warnings. Bind again for a fallback run or a different
compiler: only that host may have the required image pins. Only the host stager sees
expanded prompts, so it rechecks names, content and payload limits and
handles empty automatic staging. AWF selects the models.

```mermaid
graph LR
    A[Workflow] --> D[Document.Source]
    D --> H[Hashes, diagnostics and scans]
    D --> P[Normalize a copy and validate]
    P --> I[Ordered imports]
    P --> O[Core and feature owners]
    I --> O
    O --> W[WorkflowData]
    W --> S[Bind build settings]
    S --> B[Job and YAML builders]
    B --> L[Lock file]
```

- **Core settings:** The builder copies core settings such as `name` and
  `description` from `FrontmatterConfig` directly onto `WorkflowData`.
  Engine, tools/MCP, safe outputs,
  connectors, triggers and GitHub Actions settings have their own compiler
  code. Normalize connectors before schema validation and expand them after.
  Use `WorkflowData.Triggers` for event facts and read resolved settings at
  their authored paths. A builder should read `WorkflowData.Checkout`, not look up
  `checkout` in the authored YAML. `WorkflowData.Tools` owns effective tool
  settings. Engine, gateway, and inspection views are derived from those
  settings and the relevant feature slices.
- **Checkout capture:** Extend the agent's workspace selection rather than
  rebuilding it in detection. Compilation assigns keys in execution order
  to top-level `pre-steps`, the emitted default, additional merged checkouts,
  `steps` and `pre-agent-steps`. Keep repeated paths: a later checkout can
  be skipped. Runtime capture uses outcomes to record actual occupants,
  repositories and commits. Detection validates its own credentials and
  replays those commits, not setup commands or agent credentials.
  Report direct detection dependencies from the inputs replay evaluates, not
  from generated YAML. Detection reads the checkout target from the recorded
  state, so it does not need the job that chose that target solely for that
  choice. It still needs jobs that supply replay credentials, App repository
  scope or the runtime repository allowlist.
- **Imports:** The parser supplies substituted Markdown `Frontmatters` and
  structured `YAMLWorkflowImports`. Owners merge their own sections. Jobs and
  services use the shared breadth-first `Sequence` across both formats.
  Markdown `pre-steps` keep breadth-first order; `steps`, `pre-agent-steps`
  and `post-steps` use `FrontmattersInDependencyOrder()`.
- **Lifetime:** The compiler retains options, services and shared caches.
  Parsing resolves one source without installing a run on the host. Only
  compilation starts a fresh `compileState`. Return results
  such as runtime requirements through `CompileResult`, not `WorkflowData`.

##### Architecture review

At the end of the cleanup, `TestHubStructFieldCountRatchet` measured these
root fields against the original [caps](docs/adr/87484-add-hub-struct-field-count-ratchets.md):

| Struct | Original cap | Measured fields / final cap |
|---|---:|---:|
| `WorkflowData` | 222 | 100 / 100 |
| `FrontmatterConfig` | 64 | 20 / 20 |
| `ImportsResult` | 69 | 18 / 18 |
| `importAccumulator` | 69 | 15 / 15 |

`WorkflowData` now uses `TestWorkflowDataFieldOwnership` instead of a cap.
Classify each field as an authored
setting, provenance, or a derived value. For each execution key, record whether
detection inherits, overrides, or excludes it in `TestDetectionExecutionDecisionCoverage`.
When adding an authored key to an existing group, update the group's manifest
entry as well. The decision check does not replace detection behavior tests.
Remove awaiting-eviction entries as their fields leave `WorkflowData`. Keep
the original baseline fixed so reclassifying a field cannot hide it.
For the other structs, lower the matching cap when removing fields.

The audit found two engine
capability checks re-decoding the main settings. Both now use the typed main
engine, leaving no raw frontmatter fallback for builders. Raw access belongs at
the boundaries: parsing, normalization, schema checks, import discovery,
section decoding, Actions pass-through, hashing and source scans.

**Keep the unit tests; add no linter or scheduled refactoring bot.** Removing
the backup field makes old readers fail to compile, and Go rejects import
cycles back to the compiler. Reviews repeatedly caught import semantics that
types alone cannot enforce. For example, `gh aw doctor` reported credentials
from [shadowed tools](https://github.com/github/gh-aw/pull/87784#discussion_r4900258979)
and [ignored engine declarations](https://github.com/github/gh-aw/pull/88268#discussion_r4907657424).
A map-access ban would flag legitimate decoders without catching either.
Test those cases in the consumer. Reconsider a targeted check if the same
boundary violation recurs despite the existing tests.

#### 4. Expression Building

The expression system (`expressions.go`) demonstrates cohesive design:

- All expression-related logic in one file
- Tree-based structure for complex conditions
- Clean abstractions (ConditionNode interface)
- Comprehensive tests in `expressions_test.go`

#### 5. Feature Slices

Name the rule, when its inputs become valid, which callers can stop deciding
it and which old path goes away. Pass a neighboring feature's facts without
importing it. For a rule in the compiler root, explain which host service or
job ordering constraint requires it. For example, the parser knows both an
inline agent's filename and declared name; only the engine binding tells
routing which name to use. Staging should not parse that Markdown again.

Optional compiler features live in standalone packages under `pkg/workflow/feature/<name>/`. See `pkg/workflow/feature/excludedenv` for a lean slice resolved directly with no adapter file, and `pkg/workflow/feature/skipconditions` + `pkg/workflow/feature_skip_conditions.go` for a slice with YAML rendering and cross-feature checks:

- **Isolated package**: Never import `pkg/workflow` or `pkg/parser`, perform file or network I/O, or read another feature's settings. Pass only the feature's section to `Decode` and supply external facts through the adapter.
- **Granularity**: Prefer one slice per top-level feature key. Group related `on.*` options and companion settings by responsibility. Examples:

  | Family slice | Settings owned |
  |---|---|
  | `skipconditions` | `on.skip-if-match`, `on.skip-if-no-match`, `on.skip-if-check-failing`, `on.skip-roles`, `on.skip-bots`, `on.skip-author-associations` |
  | `activationfeedback` | `on.reaction`, `on.status-comment`, `on.issues.lock-for-agent`, `on.issue_comment.lock-for-agent` |
  | `activationchecks` | `check-for-updates` (top-level), `on.report-blocked-version`, `on.stale-check`, `on.activation-context` |
  | `activationcredentials` | `on.github-token`, `on.github-app` |
  | `activationhooks` | `on.steps`, `on.permissions`, `on.restore-memory`, `on.needs` |
  | `triggeraccess` | `on.roles`, `on.bots`, `on.allow-bot-authored-trigger-comment`, `user-rate-limit` (top-level) |
  | `rungating` | `on.stop-after`, `on.cooldown`, `on.manual-approval`, `on.admission` |
  | `commands` | `on.slash_command`, deprecated `on.command`, `on.label_command` |
  | `workflowpolicy` | Authored `strict`, `features` |
  | `sandbox` | `sandbox`, top-level `docker-image-pull-policy` |
  | `memory` | `tools.cache-memory`, `tools.drive-memory`, `tools.comment-memory`, `tools.repo-memory`, `tools.ledger` |
  | `budgets` | `max-turns`, `max-runs`, `max-ai-credits`, `max-turn-cache-misses`, `max-tool-denials`, `max-tool-calls` |
  | `modelpolicy` | `models`, `model-routing`, top-level `model` |

- **Core settings**: Read `metadata.docs` from `WorkflowData.Metadata.Docs`, `inlined-imports` from `WorkflowData.Prompt.InlinedImports`, and the top-level `github-app` fallback from `WorkflowData.GitHubApp`.
- **Minimal types**: Use one `Config` type by default (zero value means not configured), adding a separate `Resolved` type only when resolution changes the shape. Put import merge rules, defaults, and validation in `Resolve(...)`.
- **Shared decode helpers**: Reuse `pkg/workflow/slicedecode` (`StringList`, `StringOrList`, `Int`, `OnMap`), `actionslanguageservice.IsWholeExpression`, and `githubapp.Decode` / `(*githubapp.Config).Clone` instead of reimplementing YAML type switches, expression span checks, or GitHub App copying inside slices.
- **Lean adapters**: Reuse the generic helpers in `pkg/workflow/feature_slices.go` (`decodeSection`, `decodeImportedSections`, `decodeImportedOnMappings`, `resolveImportedSection`, `resolveImportedSectionValue`). Put query and immutable-update methods on `Config`. Skip the adapter file when there is no YAML rendering or cross-feature logic. Avoid deprecated alias re-exports unless external packages import them. See the [slice pattern ADR](docs/adr/87097-introduce-feature-slices-with-pre-activation-skip-conditions.md).
- **Single storage and phase wiring**: Follow the authored key path on `WorkflowData`: top-level settings live at the root, `on.*` under `Triggers`, and `tools.*` under `Tools`. Keep `check-for-updates` with activation checks and `user-rate-limit` with trigger access. `Document` records provenance separately from authored `Source`; `Prompt` holds prompt fragments and runtime imports. Update the ownership manifest and add one resolve call in the matching phase (`resolveSettingsFeatures` for settings-only features).
- **Ordered imports**: Decode each import's section from `ImportsResult.Frontmatters` with `decodeImportedSections` or `resolveImportedSection*` so slices stay decoupled from `pkg/parser`.
- **Keep compiler state out of the model**: Do not flatten nested settings or add compile-time scratch fields to `WorkflowData`. Do not add per-feature merged results to `parser.ImportsResult`, or raw frontmatter map reads or patches.

### Compiler import boundaries

For a small job, follow [buildUnlockJob](pkg/workflow/compiler_unlock_job.go).
Prepare setup and runner settings at the compiler boundary. Pass the builder
only those results and the build's [action references](pkg/workflow/actionrefs)
for generated steps. Keep engine runs and features out of `actionrefs`.

For a job that saves state, see [buildPushRepoMemoryJob](pkg/workflow/repo_memory_push_job.go).
The caller resolves dependencies and prepares the daily usage ledger separately.
The builder inserts the ledger steps between downloads and pushes, then returns
the job and its generated App token origins for validation.

[Maintenance](pkg/workflow/maintenance) owns the maintenance, side-repository,
activity report and auto-update generators. Pass it workflow summaries and
repository settings. Neither the package nor its tests import the compiler
or the assembled workflow model directly. Keep lock-file edits in the compiler.

[Workflow YAML](pkg/workflow/workflowyaml) renders shared fragments and edits
generated YAML. Keep settings parsing in `repoconfig`, action versions in
`actionrefs` and job selection in the caller. The [app token package](pkg/workflow/apptoken)
renders GitHub App token steps from supplied permissions and credentials.
The caller decides when a token is needed and which permissions to grant.

Depguard in `.golangci.yml` covers new packages under `pkg/workflow` automatically.
Subpackages, including their tests, must not import `pkg/workflow` itself.
Put compiler compatibility tests in `pkg/workflow` instead. Features and their
tests must not import `pkg/parser` or other features. The compiler passes in
parsed values and coordinates features. When adding a feature's first external
test, follow the `linters.exclusions.rules` examples: match only that feature's
test files and its own exact import, never all tests.

For an additional boundary, add a rule under `linters.settings.depguard.rules`
with a `files` glob, a denied import (`$` for an exact match), and a `desc`
explaining the alternative. Check a temporary forbidden import with
`golangci-lint run --enable-only=depguard ./pkg/workflow/feature/network`,
then remove it and verify the package passes.

### File Organization Best Practices

#### ✅ Good Patterns

1. **Focused files**: Each file has a clear, single responsibility
2. **Descriptive names**: File names clearly indicate their purpose
3. **Collocated tests**: Tests live next to implementation
4. **Readability**: File length can flag code worth reviewing. Splitting a file alone does not separate responsibilities.

#### ❌ Anti-Patterns to Avoid

1. **God files**: Single file doing too many things
2. **Vague naming**: `utils.go`, `helpers.go` without context
3. **Mixed concerns**: Unrelated functionality in one file
4. **Massive tests**: All tests in one huge file

### When to Create New Files

Use this decision tree:

1. **New built-in safe output?** → Follow [the handler example](#1-where-compiler-behavior-belongs)
2. **New AI engine?** → `<engine>_engine.go`
3. **New optional compiler feature?** → `pkg/workflow/feature/<name>/`
4. **Independent functionality?** → Create new file

### Code Organization Guidelines

#### Naming Conventions

- **Engines**: `<engine>_engine.go`
- **Features**: `<feature>.go`
- **Helpers**: `<subsystem>_helpers.go`
- **Tests**: `<feature>_test.go`, `<feature>_integration_test.go`

### Package Structure

```text
pkg/workflow/
├── create_*.go              # GitHub entity creation
├── *_engine.go              # AI engine implementations
├── engine_helpers.go        # Shared engine utilities
├── compiler*.go             # Compilation logic
├── expressions.go           # Expression building
├── schema_validation.go     # Generated GitHub Actions YAML validation
├── strings.go               # String utilities
└── *_test.go                # Tests alongside code
```

### Testing Architecture

#### Test Organization

- **Unit tests**: `feature_test.go` - Fast, focused tests
- **Integration tests**: `feature_integration_test.go` - Cross-component tests
- **Scenario tests**: `feature_scenario_test.go` - Specific use cases

#### Test Naming

Use descriptive names that explain what's being tested:
- ✅ `create_issue_assignees_test.go` - Clear purpose
- ✅ `engine_error_patterns_infinite_loop_test.go` - Specific scenario
- ❌ `test_utils.go` - Too vague

### Contributing to Architecture

When adding new features:

1. **Follow existing patterns** - Look for similar features first
2. **Keep files focused** - One responsibility per file
3. **Use descriptive names** - Future you will thank present you
4. **Write tests alongside** - Don't defer testing
5. **Document patterns** - Update this guide when introducing new patterns

For complete details, see [Code Organization Patterns](scratchpad/code-organization.md).



### Prerequisites for Releases

Before creating a release, ensure you have:

- **Maintainer access** to the GitHub repository
- **Push permissions** to create tags
- **Write access** to GitHub releases
- **All tests passing** on the main branch

### Release Types

The project uses semantic versioning (semver):
- **Major** (v2.0.0): Breaking API changes, incompatible updates
- **Minor** (v1.1.0): New features, backward compatible
- **Patch** (v1.0.1): Bug fixes, backward compatible

### Official Release Process

Releases are **automatically handled by GitHub Actions** when you create a git tag. The process is:

#### 1. Prepare for Release

```bash
# Ensure you're on the main branch with latest changes
git checkout main
git pull origin main

# Run all tests to ensure stability
make test
make lint
make fmt-check

# Test build locally
make build-all
```

#### 2. Create and Push Release Tag

For patch releases (bug fixes), you can use the automated make target:

```bash
# Automated patch release - finds current version and increments patch number
make patch-release

# Automated patch release - finds current version and increments minor number
make minor-release
```

Or create the tag manually:

```bash
# Create a new tag following semantic versioning
# Replace x.y.z with the actual version number
git tag -a v1.0.0 -m "Release v1.0.0"

# Push the tag to trigger the release workflow
git push origin v1.0.0
```

#### 3. Automated Release Process

When you push a tag matching `v*.*.*`, GitHub Actions automatically:

1. **Runs tests** to ensure code quality
2. **Builds cross-platform binaries** using `gh-extension-precompile`
3. **Creates GitHub release** with:
   - Pre-compiled binaries for Linux (amd64, arm64)
   - Pre-compiled binaries for macOS (amd64, arm64) 
   - Pre-compiled binaries for Windows (amd64)
   - Automatic changelog generation

#### 4. Verify Release

After the GitHub Actions workflow completes:

```bash
# Check the release was created successfully
gh release list

# Remove any existing extension
gh extension remove gh-aw || true

# Test installation as a GitHub CLI extension
gh extension install github/gh-aw@v1.0.0
gh aw --help
```

### Release Workflow Details

The release is orchestrated by `.github/workflows/release.yml` which:

- **Triggers on**: Git tags matching `v*.*.*` pattern or manual workflow dispatch
- **Runs on**: Ubuntu latest with Go version from `go.mod`
- **Permissions**: Contents (write), packages (write), ID token (write)
- **Artifacts**: Cross-platform binaries, Docker images, checksums

### Rollback Process

If a release has critical issues:

1. **Immediate**: Delete the problematic release from GitHub
   ```bash
   gh release delete v1.0.0 --yes
   git tag -d v1.0.0
   git push origin :refs/tags/v1.0.0
   ```

2. **Long-term**: Create a new release with fixes

### Current Release Infrastructure Status

The project has a complete automated release system in place:

- ✅ **GitHub Actions workflow** (`.github/workflows/release.yml`)
- ✅ **Cross-platform binary builds** via `gh-extension-precompile`
- ✅ **Semantic versioning** with git tags

The release system is **production-ready** and uses GitHub's official `gh-extension-precompile` action, which is the recommended approach for GitHub CLI extensions.

### Release Notes and Changelog

Release notes are automatically generated from:
- **Commit messages** between releases
- **Pull request titles** and descriptions
- **Conventional commit format** is recommended for better changelog generation

To improve changelog quality, use conventional commit messages:
```bash
git commit -m "feat: add new workflow command"
git commit -m "fix: resolve path handling on Windows"
git commit -m "docs: update installation instructions"
```

### Version Management

- **Version information** is automatically injected at build time
- **Current version** comes from git tags (`git describe --tags`)
- **No manual version files** need to be updated
- **Build metadata** includes commit hash and build date
