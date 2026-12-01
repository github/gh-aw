# ADR-82616: Add regexpmatchstringinfunction Static Analysis Linter

**Date**: 2026-11-30
**Status**: Draft
**Deciders**: Unknown

---

### Context

The `pkg/linters` package provides custom Go static analysis passes that enforce codebase-wide style and safety invariants. The existing `regexpcompileinfunction` and `regexpdynamicpattern` analyzers cover only the `regexp.Compile` family (`Compile`, `MustCompile`, and the POSIX variants). The package-level functions `regexp.MatchString` and `regexp.Match` take a pattern argument and compile it on every call, so they fall outside both analyzers.

When the pattern is a compile-time constant, this recompilation is avoidable: the pattern can be compiled once at package level and matched with the compiled regexp's method. The linked issue #82589 also notes that these calls often discard the compile error with `_`. The PR body cites one existing hit: `pkg/cli/firewall_log.go:182` uses `regexp.MatchString` with a constant pattern inside a function and discards the error.

### Decision

We will add an opt-in analyzer `regexpmatchstringinfunction` in `pkg/linters/regexpmatchstringinfunction/`. It reports `regexp.MatchString` and `regexp.Match` calls whose first argument is a constant string and that appear inside `FuncDecl` or `FuncLit` bodies. Package-scope initializers are not flagged. Dynamic patterns are not flagged because they cannot be hoisted. Callee resolution reuses the sibling helper `astutil.IsRegexpCompileCall`, so import aliases are handled and dot imports are not detected.

The analyzer:

- runs in the fast tier and is not added to `slowAnalyzers`;
- skips generated files and honors `//nolint:regexpmatchstringinfunction`;
- exposes `-regexpmatchstringinfunction.hot-threshold` for coverage gating (default 1; 0 disables gating);
- is registered in `pkg/linters/registry.go`, documented in `pkg/linters/doc.go` and `pkg/linters/README.md`, and listed in `pkg/linters/spec_test.go`;
- is listed in `notYetEnforced` in `pkg/linters/doc_sync_test.go`, so CI does not enforce it until the `firewall_log.go:182` finding is remediated.

### Alternatives Considered

#### Alternative 1: Extend `regexpcompileinfunction` to cover `MatchString` and `Match`

The existing analyzer already enforces the "compile at package level" rule for the same class of call site, so extending it would avoid a new analyzer. This alternative was not chosen in the PR. The PR text does not record an explicit reason. The visible trade-off is rollout control: a separate analyzer has its own name, its own `//nolint` directive, its own hot-threshold flag, and its own `notYetEnforced` entry. This lets the new rule ship opt-in without changing how `regexpcompileinfunction` is enforced.

#### Alternative 2: Enforce the rule in CI immediately

Removing the `notYetEnforced` entry would enforce the rule from day one. This was rejected in the PR because the existing violation at `pkg/cli/firewall_log.go:182` would fail CI. The `notYetEnforced` rationale states that this use "needs remediation before CI enforcement". Enforcing now would couple the linter's merge to an unrelated code change.

### Consequences

#### Positive
- Flags constant-pattern `MatchString` and `Match` calls inside functions, which recompile the pattern on every call.
- Coverage gating limits findings to code that executes in recorded runs, which reduces noise from cold paths.
- Reuses existing shared helpers (`astutil`, `analyzerutil`, `nolint`, `filecheck`, `coverage`) and adds no new infrastructure.
- Analysistest fixtures cover aliased imports, closures, loops, nested function literals, dynamic patterns, generated files, `//nolint` suppression, and shadowed identifiers.

#### Negative
- Dot imports (`import . "regexp"`) are not detected, a known gap documented in the README.
- The existing finding at `pkg/cli/firewall_log.go:182` must be remediated before the rule can be enforced in CI.
- Each new analyzer adds maintenance cost: registry, `doc.go` and README counts, the `spec_test.go` documented list, and the `doc_sync_test.go` bookkeeping must stay in sync.

---

**Evidence sources**: PR #82616 body and diff (`pkg/linters/regexpmatchstringinfunction/`, `registry.go`, `doc.go`, `README.md`, `spec_test.go`, `doc_sync_test.go`); linked issue #82589.
