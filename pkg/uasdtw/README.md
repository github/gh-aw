# UAS DTW

`Compare` accepts the native UAS envelope in collector order. The caller owns authorization and input validation. No network or model service is involved.

```go
func compare(ctx context.Context, left, right []uas.Event) (uasdtw.Result, error) {
    return uasdtw.Compare(ctx, left, right, "full", uasdtw.Options{
        IncludePath: true,
    })
}
```

Use `Shared: true` only with `full` to score explicitly linked observations along the behavior path. Inspect `Status`, side coverage and `Changes` before using a distance. A nil distance is not zero. See [the specification](../../docs/src/content/docs/specs/uas-dtw-specification.md) and [conformance tests](comparison_test.go).

## Public API

`Profiles` returns the sorted profile names: `behavior`, `efficiency`,
`execution`, `full`, `model`, `network`, and `security`. `Compare` accepts
those names and rejects unknown profiles. A nil event slice is unavailable;
an empty non-nil slice is observed empty.

`Options` controls the total cell budget, per-alignment workspace limit,
window, optional path, shared alignment, and caller-supplied coverage evidence.
`Result` contains the selected profile and strategy, side `Trace` summaries,
aggregate `Channel` results, per-branch `Branch` results, configuration
differences, and `Change` records. Changes are multiset differences, not
edits inferred from the alignment path.

Each `Channel` reports its `Status`, side statuses, lengths, and, when
available, distance and alignment details. `Region` identifies a consecutive
nonzero-cost section using event-array indices. Status values are `Available`,
`Empty`, `Missing`, `Redacted`, `Partial`, `Unsupported`, `Incompatible`,
and `BudgetExceeded`; unavailable measurements must not be interpreted as zero.

## Measurements

Linux amd64, AMD EPYC 9V74, Go 1.27.5, eight logical CPUs available. One iteration per fresh test process. Each cell is **wall time in ms / allocated bytes / allocations / peak process RSS in KiB**. RSS includes the runtime and test harness. These are sizing observations, not latency guarantees.

| Length per side | Exact distance | Distance, radius 16 | Exact alignment | Alignment, radius 16 |
| ---: | ---: | ---: | ---: | ---: |
| 10 | 0.0066 / 176 / 1 / 9872 | 0.0082 / 176 / 1 / 9872 | 0.0105 / 448 / 3 / 9872 | 0.0064 / 448 / 3 / 9872 |
| 100 | 0.060 / 1792 / 1 / 9872 | 0.020 / 1792 / 1 / 9872 | 0.068 / 13824 / 3 / 9872 | 0.031 / 6656 / 3 / 9872 |
| 1000 | 11.67 / 16384 / 1 / 9872 | 0.313 / 16384 / 1 / 9872 | 14.01 / 1040384 / 3 / 9872 | 0.614 / 65536 / 3 / 9788 |
| 10000 | 657.0 / 163840 / 1 / 9872 | 2.10 / 163840 / 1 / 9872 | 1071.3 / 100335616 / 3 / 103868 | 2.33 / 663552 / 3 / 9872 |

The generic benchmark uses equal byte sequences and absolute difference. The adapter benchmark uses repeated identical reads with unique tool call IDs and model observations, exercising two ordered channels. Independent comparison optimizes both; shared comparison optimizes one and joins the other by ID.

| Length per side | Independent | Shared |
| ---: | ---: | ---: |
| 10 | 0.212 / 72208 / 733 / 17912 | 0.338 / 82192 / 810 / 17896 |
| 100 | 1.29 / 482832 / 6336 / 18028 | 1.46 / 576048 / 6983 / 17912 |
| 1000 | 38.96 / 6762184 / 62182 / 17912 | 33.14 / 6925848 / 68285 / 18576 |
| 10000 | 3387.5 / 248851912 / 620342 / 233848 | 1779.0 / 160066664 / 680700 / 143480 |

The 10,000-step exact path needs about 100 MB for directions alone. The default four-million-cell budget admits a single 2,000-by-2,000 alignment but rejects that larger case. The 32 MiB workspace ceiling additionally bounds long narrow paths. Neither limit caps total process RSS. Benchmarks explicitly raise limits to 100 million cells per channel and 128 MiB per alignment. A band is exact only within its stated constraint.

```bash
go test ./pkg/dtw ./pkg/uasdtw -run '^$' -bench . -benchtime=1x -benchmem
```

For peak RSS, compile each package with `go test -c`, run one selected subbenchmark per new process with `-test.bench` and `-test.benchtime=1x -test.benchmem -test.run '^$'`, and record the child's Linux `ru_maxrss` separately from compilation.
