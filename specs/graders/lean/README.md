# Lean grader equivalence

The Lean model covers the original ten JavaScript and native Go execution
graders: `tool-success-rate`, `tool-failure-count`, `retries`, `loops`,
`trajectory-efficiency`, `execution-step-count`, `execution-duration`,
`working-set-rebuild-factor`, `context-growth`, and `artifact-production`.
Native firewall-evidence replay has separate Go/JavaScript fixture coverage
and is outside this Lean model, as are JavaScript-only built-ins and
workflow-defined scripts.

The model compares the grader formulas on common typed evidence: correlated tool
calls in order, eligible retry records, selected per-request usage, fallback
execution durations, and eligible artifact results. It distinguishes an
observed zero from unavailable evidence. The working-set calculation sums token
counts exactly before converting the total to binary64; duration and context
totals preserve the production accumulation order.

The two context ratios use inclusive input tokens. If the receipt does not
explicitly mark input as inclusive, the model needs both cache counters and
uses the receipt's flag or legacy provider convention to reconstruct the total.
With no tool calls, the two tool ratios are unavailable, but the failure and
loop counts are zero.

The proof applies to the Lean formulations, not to arbitrary JavaScript or Go
source. Event selection, correlation, decoding, and runtime correspondence are
checked on shared canonical-session fixtures. The fixtures supply the expected
evidence independently of both production implementations so that a shared
runtime error can still disagree with Lean.

## Run the checks

Run from the repository root with Node.js 24, the Go version in `go.mod`, and
Lean 4.24.0. On Linux x64, the checksum-pinned
[installer](../../outcomes/lean/install.sh) can provision Lean into a fresh
directory.

```bash
GH_AW_GRADER_LEAN_BIN="$(command -v lean)" \
  go test ./pkg/cli \
  -run '^Test(NativeBuiltinGradersMatchJavaScript|NativeGraderParityFixturesHaveLeanEvidence|BuiltinGradersCorrespondToLeanModel)$' \
  -count=1
```

Set `GH_AW_GRADER_LEAN_BIN` to the absolute path to the Lean executable. Without
it, the ordinary Go test still compares JavaScript and Go, but does not invoke
Lean. The `verify` job in `.github/workflows/clean.yml` sets the path explicitly
and runs this command, compiles the model with warnings treated as errors, and
checks each equivalence theorem for unapproved axioms. The `verify` job in
`.github/workflows/lean-outcomes.yml` checks the separate outcomes model; it does
not run the grader checks.
