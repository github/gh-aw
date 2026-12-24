# linters Package

The `linters` package namespace contains custom static analysis linters used by `gh-aw` quality checks.

For new analyzers, use a lowercase directory and Go package name without separators. Existing hyphenated directories and underscored package names are legacy exceptions; retain their names to avoid breaking imports.

## Overview

This package currently provides custom Go analyzers in the following subpackages:

The method names mentioned in analyzer descriptions (such as `Err`, `Flush`, `Reset`, `Timeout`, and `Unlock`) are methods on the standard-library values being analyzed, not exports from the `linters` package.

- `appendbytestring` — reports `append(b, []byte(s)...)` calls where `b` is `[]byte` and `s` is a string, which can be simplified to `append(b, s...)`.
- `appendoneelement` — reports `append(s, []T{x}...)` calls where a single-element slice literal is spread and can be simplified to `append(s, x)`.
- `blankassigncomma` — reports assignment statements where every result is discarded via 2 or more blank identifiers (e.g. `_, _ = f()`), which may indicate unintended result ignoring.
- `blankassignedcleanuperror` — reports discarded errors from `os.Remove`, `os.RemoveAll`, `os.WriteFile`, and `os.MkdirAll` when assigned to `_`, including in deferred closures. Existing `//nolint:osremoveuncheckedcleanup` directives continue to suppress `_ = os.Remove/RemoveAll` findings.
- `bufferresetbeforereuse` — reports `bytes.Buffer` or `strings.Builder` writes after a read without an intervening `Reset()`, which can accumulate stale content.
- `bufioscannererunchecked` — reports `bufio.Scanner` loops that do not check `Err()` after scanning completes.
- `bytescomparestring` — reports `string(a) == string(b)` and `string(a) != string(b)` comparisons where `a` and `b` are `[]byte` values; use `bytes.Equal(a, b)` for `==` and `!bytes.Equal(a, b)` for `!=`.
- `bytesbufferstring` — reports `string(buf.Bytes())` calls where `buf` is a `bytes.Buffer` value receiver, suggesting `buf.String()` instead.
- `bytesnewbufferstringreadonly` — reports `bytes.NewBufferString(x)` passed directly to an `io.Reader` parameter (including variadic and method parameters); use `strings.NewReader(x)` to avoid the mutable buffer and extra allocation. Only the direct-argument form is checked. The analyzer lives in `bytes-newbufferstring-read-only`.
- `closeerrorunchecked` — reports `Close()` expression statements and assignments where the error return value is discarded, including inside deferred closures.
- `consolestderr` — checks console formatter destinations in direct `fmt.Fprint*` stdout and stderr writes, with suggested fixes. Default names use stderr styling; intentional stdout output uses `*Stdout` variants. `RenderStructWithOptions` requires an option literal matching the destination; unknown option variables are reported without an automatic fix. It resolves imported packages and exempts stream-neutral helpers; indirect writer/formatter aliases are outside its scope.
- `contextcancelnotdeferred` — reports context cancel functions that are called directly instead of deferred.
- `ctxbackground` — reports `context.Background()` calls inside functions that already receive a `context.Context` parameter.
- `deferinloop` — reports `defer` statements placed directly inside `for`/`range` loop bodies, which execute when the enclosing function returns rather than each iteration and can cause resource leaks.
- `deferrerrorunchecked` — reports deferred calls that discard an error return value, excluding direct zero-argument `Close()` methods owned by `unchecked_deferredclose`. The analyzer lives in `deferred-error-unchecked`.
- `errorfwrapv` — reports `fmt.Errorf` calls that pass error arguments without `%w` wrapping.
- `excessivefuncparams` — reports function declarations that exceed a configurable parameter-count threshold.
- `errormessage` — reports non-actionable error-message patterns in changed files; pass `-errormessage.full-repo` (or `-errormessage.changed-files=all`) to audit the whole repository.
- `errorsnewerrorstring` — reports `errors.New(err.Error())` calls that discard the original error and break error-chain matching.
- `errortypeassertion` — reports type assertions from `error` to concrete types and recommends `errors.As`.
- `errstringmatch` — reports `strings.Contains(err.Error(), "...")` patterns and recommends `errors.Is` / `errors.As`.
- `execcommandoutputerrdiscard` — reports `exec.Cmd.Output()` failures that do not preserve stderr diagnostics and `CombinedOutput()` results that are discarded on failure.
- `fileclosenotdeferred` — reports manually closed files without a matching deferred `Close()`, which can leak resources.
- `filepathwalkpreferwalkdir` — reports `filepath.Walk` calls and recommends `filepath.WalkDir`.
- `execcommandwithoutcontext` — reports `exec.Command(...)` calls inside functions that already receive `context.Context` and should use `exec.CommandContext(...)`.
- `fmterrorfnoverbs` — reports `fmt.Errorf` calls whose format string contains no verbs, recommending `errors.New` instead.
- `formatintitoa` — reports `strconv.FormatInt(int64(x), 10)` for `int` arguments, recommending `strconv.Itoa(x)`. Supports constant decimal bases, parentheses, and import/type aliases; excludes defined integer types and non-decimal bases. Suggested fixes are limited to package-qualified calls without overlapping comments.
- `fprintferrorunchecked` — reports unchecked `fmt.Fprintf`, `fmt.Fprint`, and `fmt.Fprintln` writes except direct console output; CI reports findings as warnings.
- `fprintlnsprintf` — reports `fmt.Fprintln(..., fmt.Sprintf(...))` patterns and recommends direct formatting calls.
- `generatedyamlheredoc` — reports shell heredocs embedded in generated workflow YAML and recommends passing plain environment-variable content to a JavaScript renderer. Run `make golint-custom` to verify that an unsuppressed heredoc in `pkg/workflow` is reported.
- `globwalkignorederror` — reports `filepath.Glob` and `os.ReadDir` calls where the error return is discarded with `_`.
- `goroutinemissingrecover` — reports goroutines started via a function literal whose body does not install a top-level `defer func() { recover() }()` guard.
- `goroutineresourceleak` — reports goroutine resource acquisitions without deferred cleanup before a possible exit, channels without a close or safely buffered send/receive pair, and loop-launched goroutines without matching `WaitGroup` synchronization.
- `hardcodedfilepath` — reports hard-coded file path string literals that match known path constants or should be extracted into named constants; also annotates paths that appear in log/print calls.
- `hasprefixdotdotpathescape` — reports `strings.HasPrefix(value, "..")` checks on path-like values, identified by path-related names or `path`/`filepath` operations; checks on ordinary text are ignored. Check the exact `..` component and separator or use `filepath.IsLocal`. Not enforced in CI until existing checks are reviewed.
- `httpclientnotimeout` — reports `net/http.Client` composite literals that do not set a `Timeout` field.
- `httpnoctx` — reports HTTP client and package-level HTTP calls that do not accept a `context.Context`.
- `httprespbodyclose` — reports directly matched HTTP response `Body.Close()` calls that are not deferred.
- `httpstatuscode` — reports raw HTTP status-code integer literals that should use `net/http` named constants.
- `ignoredlocalerror` — reports ignored error results from functions in the `github.com/github/gh-aw` module.
- `ioutildeprecated` — reports uses of deprecated `io/ioutil` functions (deprecated since Go 1.16) and suggests their replacements in the `io` and `os` packages.
- `jsondecodertrailingdataunchecked` — reports in-memory JSON decoders whose first `Decode` is not followed by a `Decode` that checks for `io.EOF`, allowing trailing JSON data to go unnoticed.
- `jsondecoderunknownfields` — reports `json.NewDecoder` calls whose decoder does not call `DisallowUnknownFields` before decoding.
- `jsonmarshalignoredeerror` — reports `json.Marshal` and `json.Unmarshal` calls where the error return is discarded.
- `jsonunmarshalbytesconversion` — reports `json.Unmarshal([]byte(s), ...)` calls where `s` is a string; use a decoder for streams, or require a second `Decode` to return `io.EOF` to preserve whole-document validation.
- `largefunc` — reports function bodies that exceed a configurable line-count threshold.
- `lenstringsplit` — reports `len(strings.Split(s, sep))` expressions with a non-empty separator that should use `strings.Count(s, sep)+1` to avoid an intermediate slice allocation.
- `lenstringzero` — reports `len(s) == 0` / `len(s) != 0` comparisons on string values that should use `s == ""` / `s != ""`.
- `logfatallibrary` — reports `log.Fatal`, `log.Fatalf`, and `log.Fatalln` calls in library packages (`pkg/*`) where they implicitly call `os.Exit` and bypass deferred cleanup.
- `mapclearloop` — reports range-over-map loops that delete every entry and can be replaced with `clear(m)`.
- `mapdeletecheck` — reports redundant map membership checks before `delete(m, k)` calls since `delete` is already a no-op for missing keys.
- `manualmutexunlock` — reports non-deferred mutex `Unlock()` calls that can lead to deadlocks on early returns or panics.
- `manualpathconcat` — reports manual `"/"` separator string concatenation used to build paths (e.g. `dir + "/" + file`) that should use `filepath.Join` or `path.Join`.
- `nilctxpassed` — reports function calls where `nil` is passed as a `context.Context` argument; the correct idioms are `context.Background()` or `context.TODO()`.
- `osgetenvlibrary` — reports `os.Getenv` calls in library packages (`pkg/*`) where environment access should be injected.
- `osisnotexist` — reports `os.IsNotExist`, `os.IsExist`, `os.IsPermission`, and `os.IsTimeout`, which do not inspect arbitrary wrapped errors. Immediate checks of fresh, unmodified errors from direct filesystem `os` calls in an adjacent assignment or enclosing `if` initializer are exempt. Use `errors.Is` with `fs.ErrNotExist`, `fs.ErrExist`, or `fs.ErrPermission`. For timeouts, use `errors.As` with `interface{ Timeout() bool }` and check `Timeout()`; `errors.Is(err, os.ErrDeadlineExceeded)` only covers deadline errors, not every timeout.
- `osexitafterdefer` — reports calls to the package-level functions `os.Exit` and `log.Fatal`/`Fatalf`/`Fatalln`, including stable local function aliases, appearing after a `defer` in the same function. Methods on `*log.Logger`, including `log.Default().Fatal`, are outside its scope. The check is source-order based and does not determine whether both statements can execute on the same path.
- `osexitinlibrary` — reports `os.Exit` calls in library packages (`pkg/*`) where process termination should be delegated to `cmd/*` entry points.
- `osopenreadallpreferreadfile` — implements the `osopen-readall-prefer-readfile` rule: recommends `os.ReadFile` when a newly declared `os.Open` file is used only by a direct deferred `Close` and one `io.ReadAll` or `ioutil.ReadAll` in the same block. Extra uses, reassignment, nested reads, and write-side opens are excluded. No automatic fix is offered; review open/read error handling when simplifying.
- `osremoveuncheckedcleanup` — reports `os.Remove` and `os.RemoveAll` expression and `go` statements whose errors are discarded, which can hide cleanup failures.
- `osstatignoredeerrorderef` — reports dereferences of `os.Stat` and `os.Lstat` results when their errors are discarded without a preceding nil check.
- `ossetenvlibrary` — reports `os.Setenv` calls in library packages (`pkg/*`) where side effects should be isolated.
- `packagelevelmutableslicemap` — reports package-level (file/package-scope) `var` slice/map declarations mutated from inside a function body via `append()` re-assignment, index assignment, or `delete()`. Mutations inside a top-level `init()` are exempt.
- `panic-in-library-code` — reports `panic()` calls in library packages (`pkg/*`) where errors should be returned instead.
- `prefercutprefix` — reports `strings.HasPrefix`/`HasSuffix` guards followed by matching `strings.TrimPrefix`/`TrimSuffix` calls; use `strings.CutPrefix`/`CutSuffix` to combine the check and trim.
- `rawloginlib` — reports direct usage of the standard `log` package in library packages, where `pkg/logger` should be used.
- `readerstringconv` — reports `strings.NewReader(string(b))` where `b` is `[]byte` and `bytes.NewReader([]byte(s))` where `s` is a string; prefer `bytes.NewReader(b)` or `strings.NewReader(s)` to avoid copying data only to change reader type. No automatic fix is offered: review concrete reader types and any reliance on a defensive copy of `b`. Named string arguments still need a `string(s)` conversion.
- `reflect-deepequal-usage` (Go package `reflectdeepequalusage`) — reports `reflect.DeepEqual()` calls, including calls through local function-value aliases, that should use typed equality operators or type-specific comparison functions. Alias resolution is conservative: aliases must have a declaration initializer and no reassignment or address escape; package-level aliases are not resolved.
- `regexpcompileinfunction` — reports `regexp.Compile` / `regexp.MustCompile` and their POSIX variants called inside functions that should be package-level.
- `regexpdynamicpattern` — reports regexp compile calls whose pattern is not a compile-time constant string.
- `regexpmatchstringinfunction` — reports `regexp.MatchString` and `regexp.Match` calls with constant patterns inside functions. Compile valid patterns once at package level and use the compiled regexp's `MatchString` or `Match` method; check error-handling semantics before replacing `Match` calls with `MustCompile`. Dot imports are not detected. The `-regexpmatchstringinfunction.hot-threshold` flag controls coverage gating (default 1; 0 disables it).
- `seenmapbool` — reports `map[string]bool` used as a set (values always `true`) that should use `map[string]struct{}` instead.
- `slicemakezerolength` — reports zero-length slice allocations before known-size range loops that append exactly one element per iteration, where the range length provides a capacity hint.
- `sortbasicslices` — reports `sort.Strings`, `sort.Ints`, and `sort.Float64s` calls that can be replaced with `slices.Sort`.
- `sortslice` — reports `sort.Slice` / `sort.SliceStable` calls that should use `slices.SortFunc` / `slices.SortStableFunc`.
- `splitindexzero` — reports `strings.SplitN(s, sep, 2)[0]` calls that allocate a slice to read only the first segment; use `strings.Cut`.
- `broadparam` — in `pkg/workflow` and its subpackages, drop unused compiler, resolver, build, operation and workflow inputs (including receivers). Pass the reporter for a warning, or the tools for a helper that only reads tools. Pass settings, action references, engines or file inputs directly instead of their owner. Do not store broad inputs in a new type. Interface methods can keep their required signature.
  Run `make lint-broadparam` or `make lint`. [The baseline](broadparam/exceptions.txt) records existing functions even when they need the whole input today, so narrowing a callee does not force a chain of edits. Remove the reported entry when a function disappears or loses its last broad input. Never add entries. `//nolint` has no effect. To see which recorded functions fail now, run `make golint-custom LINTER_FLAGS="-broadparam -broadparam.list -test=false" LINTER_PACKAGES=./pkg/workflow/...`.
- `workflowwrite` — treat `model.Workflow` in `pkg/workflow` and its subpackages as read-only, including pointers and copies. Return the values a stage computes instead. Only the package functions `assembleWorkflow` and `bindWorkflow` may prepare a workflow. `externalEngineWorkflow` may project the installed version for outside engine callbacks only. Run `make lint-workflowwrite` or `make lint`. Never add entries to [writes.txt](workflowwrite/writes.txt) or use `//nolint`; suppression comments have no effect.
  The check follows local aliases and direct writes through same-package helper parameters, not arbitrary call chains. Append to a fresh slice rather than reusing workflow storage.
- `stepyaml` — in `pkg/workflow`, build generated steps with `actions.ActionStep` or `actions.RunStep` and set job fields directly. Do not pass generated steps through the authored-step reader or the external engine adapter. Run `make lint-stepyaml` for this check alone or `make lint` for all checks. When migrating an old writer, remove the exact stale entries reported in [steps.txt](stepyaml/steps.txt) or [jobs.txt](stepyaml/jobs.txt), one per occurrence. Do not add entries; `//nolint` has no effect.
- `splitlines-on-newline` — reports `strings.Split(s, "\n")` calls that can retain carriage returns on CRLF input or produce a trailing empty element.
- `sprintferrdot` — reports redundant `.Error()` calls on error values passed to `fmt` format functions where the fmt package calls `.Error()` automatically.
- `sprintferrorsnew` — reports `errors.New(fmt.Sprintf(...))` calls that should use `fmt.Errorf` instead.
- `sprintfbool` — reports `fmt.Sprintf("%t", b)` calls where `b` is a single bool value and suggests using `strconv.FormatBool(b)` instead.
- `sprintfint` — reports `fmt.Sprintf("%d", ...)` and related conversions that should use `strconv` helpers.
- `ssljson` — validates `ssl.json` skill artifacts found in `.github/skills/` against the SSL spec (enum membership, graph integrity, transition targets, entry pointer validity).
- `strconvparseignorederror` — reports `strconv` parsing calls (`Atoi`, `ParseInt`, etc.) where the error return is discarded with `_`.
- `stringbytesroundtrip` — reports redundant `string([]byte(s))` or `[]byte(string(b))` round-trip conversions that produce a wasteful intermediate copy.
- `stringreplaceminusone` — reports `strings.Replace` calls whose `n` argument is `-1`, which should use the more readable `strings.ReplaceAll`.
- `stringsconcatloop` — reports `string +=` concatenation inside `for`/`range` loop bodies, which allocates a new string copy on every iteration (O(n²) memory); use `strings.Builder` instead.
- `stringscountcontains` — reports `strings.Count(s, sub)` comparisons with `0` or `1` (e.g. `> 0`, `>= 1`, `== 0`, `!= 0`, `< 1`, `<= 0`) and their yoda-order variants that should use `strings.Contains(s, sub)` or `!strings.Contains(s, sub)` instead.
- `stringsindexcontains` — reports `strings.Index(s, substr)` comparisons with `-1` or `0` (e.g. `!= -1`, `>= 0`, `> -1`, `== -1`, `< 0`, `<= -1`) and their yoda-order variants that should use `strings.Contains(s, substr)` or `!strings.Contains(s, substr)` instead.
- `stringsindexhasprefix` — reports `strings.Index(s, sub)` comparisons with `0` (`== 0`, `!= 0`) and their yoda-order variants that should use `strings.HasPrefix(s, sub)` or `!strings.HasPrefix(s, sub)` instead.
- `stringsjoinone` — reports `strings.Join([]string{s}, sep)` calls with a single-element slice literal where the separator is never used and the call is equivalent to just `s`.
- `stringssplitfirst` — reports `strings.Split(s, sep)[0]` with a constant non-empty separator; use `strings.Cut` to read the first segment without allocating a slice.
- `timeafterleak` — reports `time.After` calls used as the channel-receive expression in a `select` case inside a `for` or `range` loop that leak a timer channel on each iteration when another case fires first.
- `timesleepnocontext` — reports `time.Sleep` calls inside functions that already receive a `context.Context`, where a context-aware `select` should be used instead.
- `timenowsub` — reports `time.Now().Sub(t)` calls that should be simplified to `time.Since(t)`.
- `timeurlparseignorederror` — reports `time.Parse`, `time.ParseInLocation`, and `url.Parse` calls whose error return is discarded.
- `tolowerequalfold` — reports case-insensitive string comparisons using `strings.ToLower`/`ToUpper` that should use `strings.EqualFold`.
- `trimleftright` — reports `strings.TrimLeft`/`TrimRight` calls with a multi-character literal cutset where `TrimPrefix`/`TrimSuffix` was likely intended.
- `trimspacestringbytes` — reports `strings.TrimSpace(string(b))` for byte slices and recommends considering `bytes.TrimSpace(b)`. Convert the result to `string` if needed; the returned slice aliases the input.
- `typeassertionnil` — reports single-value type assertions to pointer types and recommends the two-value form.
- `typeassertionokdiscarded` — reports two-value type assertions whose `ok` result is discarded.
- `unchecked-deferred-close` (Go package `unchecked_deferredclose`) — reports deferred `Close()` calls that discard the returned error.
- `unchecked-slice-index` (Go package `uncheckedsliceindex`) — reports slice and string indexing without a proven bounds check.
- `uncheckedtypeassertion` — reports single-value type assertions where unchecked panics are possible.
- `uncheckedflushreturn` — reports `Flush()` method calls where the error return is discarded, which silently drops buffered data on failure.
- `walkdirignoredeerror` — reports `filepath.Walk` and `filepath.WalkDir` calls where the error return is discarded, hiding traversal failures. The analyzer lives in `walk-dir-ignored-error`.
- `walkfuncerrshadow` — reports `filepath.Walk` and `filepath.WalkDir` callbacks whose `err` parameter shadows an outer error assigned from the walk call.
- `wgdonenotdeferred` — reports non-deferred `sync.WaitGroup.Done()` calls that can deadlock on panics or early returns.
- `writebytestring` — reports `w.Write([]byte(s))` calls where `s` is a string, which can be replaced with `io.WriteString` to avoid an unnecessary `[]byte` allocation.
- `writefilepublicpermsensitive` — reports `os.WriteFile`, creating `os.OpenFile`, and `os.MkdirAll` calls using a world-accessible `constants.FilePermPublic` mode when a path or written content contains a sensitive word such as `token`, `secret`, `key`, `credential`, `password`, `auth`, or `env`. Words are matched as identifier/string segments, including camelCase and punctuation boundaries; package and function identifiers are ignored. Non-creating `os.OpenFile` calls and constant modes without world permissions are ignored. This is a heuristic, not data-flow analysis; review findings and use a restricted file or directory mode where appropriate. Existing files are not made private by changing their creation mode.
- `internal` — shared helper packages for analyzers (file checks, `nolint` handling, and coverage-aware perf gating).

Analyzer leaf packages expose one analyzer each and are specified centrally in this README rather than through repetitive per-analyzer READMEs. The shared helper packages under `internal/` are documented in [`internal/README.md`](internal/README.md); they are implementation details, not separately supported public APIs.

## Close error policy

Deferred cleanup and error handling are separate requirements. A bare `defer c.Close()`
ensures cleanup runs, but still discards the error; it is not an approved error-handling
idiom simply because `closeerrorunchecked` does not report it.

The two analyzers are complementary: `unchecked_deferredclose` diagnoses direct deferred
`Close()` calls, while `closeerrorunchecked` diagnoses expression statements and
blank-identifier assignments, including inside deferred closures. Wrapping an unchecked
call in a closure does not fix it. Use a deferred closure that propagates or reports the
cleanup error. For example, a function with a named `err error` result can preserve both
the operation error and the cleanup error using `errors.Join`:

```go
defer func() {
    err = errors.Join(err, c.Close())
}()
```

Methods that return no error remain valid as bare deferred calls. Intentional exceptions
require the appropriate analyzer's `nolint` directive with a justification. Neither
analyzer proves that resources are closed or that an assigned error is eventually
handled. Their separate CI rollout exclusions remain unchanged pending remediation
of existing findings.

`deferrerrorunchecked` excludes direct zero-argument `Close()` methods so that
`unchecked_deferredclose` remains their sole diagnostic owner. Existing
`nolint:unchecked_deferredclose` directives keep their meaning; other deferred
error-returning calls remain covered by `deferrerrorunchecked`.

## Resource analysis boundaries

`manualmutexunlock`, `fileclosenotdeferred`, `contextcancelnotdeferred`, and
`httprespbodyclose` match acquisition and cleanup calls syntactically within a
function. They report matched manual cleanup without a matching defer, not every
acquisition lacking cleanup. Calls such as `releaseLock(mu)`, `closeFile(f)`,
`cancelContext(cancel)`, and `closeBody(resp)` are outside their scope, whether
manual or deferred: these analyzers do not infer helper behavior or follow aliases.
Passing a resource to a read-only helper does not count as cleanup or hide a
direct manual cleanup. Ownership transfers without locally matched cleanup remain
unreported.

`goroutineresourceleak` permits bookkeeping between an acquisition and its defer
in the same block, but stops at possible exits (including synchronous builtin
`panic`), loops, repeated locking, or resource reassignment.
Its channel check conservatively stops diagnosing a channel handed to an opaque
call, assigned to a local alias, stored (including through `append`), or captured
by a closure. Those
handoffs are not proof of safety; their behavior is outside the local check.
Built-in `len` and `cap` calls, comparisons, receives, and type conversions are
not themselves handoffs. A launched goroutine's return values are discarded, so
returning a channel does not transfer ownership.

## Performance tiers and profiling

Analyzers are split into a **fast** and a **slow** tier (`tiers.go`) so CI can
run each tier in its own step with its own timeout. `slowAnalyzers` maps each
slow analyzer to the reason it is slow; every other registered analyzer is fast,
and `tiers_test.go` checks that the two tiers partition `All()`.

- `GH_AW_LINT_TIER=fast|slow|all` selects the tier for `cmd/linters`
  (`make golint-custom LINTER_TIER=fast`, or `make golint-custom-fast` /
  `make golint-custom-slow`). The default is `all`.
- Analyzers outside the selected tier become inert stubs that keep their flags,
  so shared flags still parse. Explicitly enabling an analyzer from the other
  tier (for example `-rawloginlib` with `LINTER_TIER=fast`) is an error.
- CI steps that set `LINTER_TIER` may only list analyzers from that tier
  (`TestCITierStepsMatchTiers`).

Profile with the multichecker's built-in flag:

```bash
go build -o /tmp/gh-aw-linters ./cmd/linters
/tmp/gh-aw-linters -cpuprofile=/tmp/lint.prof ./cmd/... ./pkg/...
go tool pprof -top -cum /tmp/lint.prof | grep 'pkg/linters/'
```

Classify an analyzer as slow when its cumulative run time is at least ~0.3s per
full-repository run, or when it requires `internal/parentmap`. Analyzers that
need child-to-parent links should require `parentmap.Analyzer` (passed to
`analyzerutil.New`) instead of building their own per-file parent map.

## Coverage-aware perf gating

Micro-optimizations flagged by allocation/perf linters (e.g. `stringsconcatloop`, `appendoneelement`,
`appendbytestring`, `bytesbufferstring`, `bytescomparestring`, `lenstringsplit`, `mapclearloop`,
`readerstringconv`, `reflectdeepequalusage`, `seenmapbool`, `slicemakezerolength`, `sortslice`, `splitindexzero`, `stringssplitfirst`,
`stringbytesroundtrip`, `stringsjoinone`, `tolowerequalfold`, `trimspacestringbytes`, and `writebytestring`) only matter on hot paths: applying them to code that tests never execute adds
churn without a measurable benefit. These linters consult the shared
`pkg/linters/internal/coverage` package, which loads a Go coverage profile (produced by
`go test -covermode=count -coverprofile=<path>`) referenced by the `GH_AW_LINT_COVERAGE_PROFILE`
environment variable and gates findings on the recorded execution hit count for the reported line.

- When `GH_AW_LINT_COVERAGE_PROFILE` is unset (the default), coverage gating is a no-op and every
  perf linter reports exactly as it did before coverage-awareness was introduced.
- When a profile is loaded, a perf linter only reports a finding once the code path's execution
  count is at least its `-hot-threshold` flag (default `1`: any recorded execution).
- Pass `-<linter>.hot-threshold=0` to disable coverage gating for a specific linter even when a
  profile is loaded.
- Purely stylistic/readability linters (e.g. `stringsindexcontains`, `stringsindexhasprefix`,
  `stringscountcontains`, `lenstringzero`, `sortbasicslices`) are intentionally **not** coverage-gated: they carry no
  measurable performance difference, so "hot path" relevance does not apply to them.

## Public API

### Subpackages

| Subpackage | Description |
|------------|-------------|
| `appendbytestring` | Custom `go/analysis` analyzer that flags `append(b, []byte(s)...)` calls where `s` is a string that can be simplified to `append(b, s...)` |
| `appendoneelement` | Custom `go/analysis` analyzer that flags `append(s, []T{x}...)` calls where a single-element slice literal is spread and can be simplified to `append(s, x)` |
| `blankassigncomma` | Custom `go/analysis` analyzer that flags assignment statements where every result is discarded via 2 or more blank identifiers |
| `blankassignedcleanuperror` | Custom `go/analysis` analyzer that flags discarded errors from `os.Remove`, `os.RemoveAll`, `os.WriteFile`, and `os.MkdirAll` when assigned to `_`, including in deferred closures |
| `bufferresetbeforereuse` | Custom `go/analysis` analyzer that flags `bytes.Buffer` or `strings.Builder` writes after a read without an intervening `Reset()` |
| `bufioscannererunchecked` | Custom `go/analysis` analyzer that flags `bufio.Scanner` loops that do not check `Err()` after scanning completes |
| `bytescomparestring` | Custom `go/analysis` analyzer that flags `string(a) == string(b)` / `!=` comparisons on `[]byte` values; use `bytes.Equal(a, b)` for `==` and `!bytes.Equal(a, b)` for `!=` |
| `bytesbufferstring` | Custom `go/analysis` analyzer that flags `string(buf.Bytes())` calls where `buf` is a `bytes.Buffer` value and suggests `buf.String()` instead |
| `bytesnewbufferstringreadonly` | Custom `go/analysis` analyzer that flags `bytes.NewBufferString` results passed directly to `io.Reader` parameters and recommends `strings.NewReader` |
| `closeerrorunchecked` | Custom `go/analysis` analyzer that flags `Close()` method calls where the error return value is explicitly discarded |
| `consolestderr` | Custom `go/analysis` analyzer that requires destination-aware console formatting for direct stderr writes |
| `contextcancelnotdeferred` | Custom `go/analysis` analyzer that flags context cancel functions called directly instead of deferred |
| `ctxbackground` | Custom `go/analysis` analyzer that flags `context.Background()` calls inside functions that already receive a context parameter |
| `deferinloop` | Custom `go/analysis` analyzer that flags `defer` statements inside `for`/`range` loop bodies that execute when the enclosing function returns rather than each iteration |
| `deferred-error-unchecked` (`deferrerrorunchecked`) | Custom `go/analysis` analyzer that flags deferred calls discarding errors, except zero-argument `Close()` methods |
| `errorfwrapv` | Custom `go/analysis` analyzer that flags `fmt.Errorf` calls that pass error arguments without `%w` wrapping |
| `excessivefuncparams` | Custom `go/analysis` analyzer that flags function declarations with too many positional parameters |
| `errormessage` | Custom `go/analysis` analyzer that flags non-actionable error message patterns in changed files (or all files with `-errormessage.full-repo`) |
| `errorsnewerrorstring` | Custom `go/analysis` analyzer that flags `errors.New(err.Error())` calls that discard the original error and break `errors.Is` / `errors.As` matching |
| `errortypeassertion` | Custom `go/analysis` analyzer that flags type assertions from `error` to concrete types and recommends `errors.As` |
| `errstringmatch` | Custom `go/analysis` analyzer that flags brittle `strings.Contains(err.Error(), "...")` checks |
| `execcommandoutputerrdiscard` | Custom `go/analysis` analyzer that reports `exec.Cmd.Output()` failures that do not preserve stderr diagnostics and `CombinedOutput()` results discarded on failure |
| `execcommandwithoutcontext` | Custom `go/analysis` analyzer that flags `exec.Command(...)` calls that should use `exec.CommandContext(...)` in context-receiving functions |
| `fileclosenotdeferred` | Custom `go/analysis` analyzer that flags manual file `Close()` calls without a matching deferred `Close()` |
| `filepathwalkpreferwalkdir` | Custom `go/analysis` analyzer that flags `filepath.Walk` calls and recommends `filepath.WalkDir` |
| `fmterrorfnoverbs` | Custom `go/analysis` analyzer that flags `fmt.Errorf` calls with no format verbs, recommending `errors.New` |
| `formatintitoa` | Custom `go/analysis` analyzer that simplifies decimal `strconv.FormatInt(int64(x), 10)` calls on `int` arguments to `strconv.Itoa(x)` |
| `fprintferrorunchecked` | Custom `go/analysis` analyzer that warns about unchecked `fmt.Fprintf`/`Fprint`/`Fprintln` writes other than direct console output |
| `fprintlnsprintf` | Custom `go/analysis` analyzer that flags `fmt.Fprintln(..., fmt.Sprintf(...))` patterns |
| `generatedyamlheredoc` | Custom `go/analysis` analyzer that flags shell heredocs embedded in generated workflow YAML |
| `globwalkignorederror` | Custom `go/analysis` analyzer that flags `filepath.Glob` and `os.ReadDir` calls where the error return is discarded with `_` |
| `goroutinemissingrecover` | Custom `go/analysis` analyzer that flags goroutines started via a function literal that do not install a top-level defer/recover guard |
| `goroutineresourceleak` | Custom `go/analysis` analyzer that flags goroutine resource acquisitions without deferred cleanup before a possible exit, channels without a close or safely buffered send/receive pair, and loop-launched goroutines without matching `WaitGroup` synchronization |
| `hardcodedfilepath` | Custom `go/analysis` analyzer that flags hard-coded file path string literals that match known path constants or should be extracted as named constants; annotates paths in log/print calls |
| `hasprefixdotdotpathescape` | Custom `go/analysis` analyzer that flags overbroad `strings.HasPrefix(value, "..")` checks on path-like values |
| `httpclientnotimeout` | Custom `go/analysis` analyzer that flags `net/http.Client` composite literals without a `Timeout` field |
| `httpnoctx` | Custom `go/analysis` analyzer that flags HTTP calls that do not accept a `context.Context` |
| `httprespbodyclose` | Custom `go/analysis` analyzer that flags directly matched HTTP response `Body.Close()` calls that are not deferred |
| `httpstatuscode` | Custom `go/analysis` analyzer that flags raw HTTP status-code integer literals that should use `net/http` named constants |
| `ignoredlocalerror` | Custom `go/analysis` analyzer that flags discarded errors from functions in the `github.com/github/gh-aw` module |
| `ioutildeprecated` | Custom `go/analysis` analyzer that flags deprecated `io/ioutil` function calls (deprecated since Go 1.16) and suggests replacements in the `io` and `os` packages |
| `jsondecodertrailingdataunchecked` | Custom `go/analysis` analyzer that flags in-memory JSON decoders whose first `Decode` is not followed by a `Decode` that checks for `io.EOF` |
| `jsondecoderunknownfields` | Custom `go/analysis` analyzer that flags `json.NewDecoder` calls whose decoder does not call `DisallowUnknownFields` before decoding |
| `jsonmarshalignoredeerror` | Custom `go/analysis` analyzer that flags `json.Marshal`/`json.Unmarshal` calls where the error return is discarded |
| `jsonunmarshalbytesconversion` | Custom `go/analysis` analyzer that flags `json.Unmarshal([]byte(s), ...)` calls where `s` is a string and recommends `strings.NewReader(s)` for streams or requiring a second `Decode` to return `io.EOF` for whole-document validation |
| `largefunc` | Custom `go/analysis` analyzer that flags large functions with actionable diagnostics |
| `lenstringsplit` | Custom `go/analysis` analyzer that flags `len(strings.Split(s, sep))` with a non-empty separator that should use `strings.Count(s, sep)+1` |
| `lenstringzero` | Custom `go/analysis` analyzer that flags `len(s) == 0` / `len(s) != 0` on string values that should use `s == ""` / `s != ""` |
| `logfatallibrary` | Custom `go/analysis` analyzer that flags `log.Fatal`, `log.Fatalf`, and `log.Fatalln` calls in library packages where they implicitly call `os.Exit` and bypass deferred cleanup |
| `mapclearloop` | Custom `go/analysis` analyzer that flags range-over-map loops that delete every entry and can be replaced with `clear(m)` |
| `mapdeletecheck` | Custom `go/analysis` analyzer that flags redundant map membership checks before `delete(m, k)` calls since `delete` is a no-op for missing keys |
| `manualmutexunlock` | Custom `go/analysis` analyzer that flags mutex `Unlock()` calls that are not deferred |
| `manualpathconcat` | Custom `go/analysis` analyzer that flags manual `"/"` separator string concatenation used to build paths that should use `filepath.Join` or `path.Join` |
| `nilctxpassed` | Custom `go/analysis` analyzer that flags function calls where `nil` is passed as a `context.Context` argument |
| `osgetenvlibrary` | Custom `go/analysis` analyzer that flags `os.Getenv` usage in library packages |
| `osisnotexist` | Custom `go/analysis` analyzer that flags legacy `os` error predicates and recommends wrapped-error-aware checks |
| `osopenreadallpreferreadfile` | Custom `go/analysis` analyzer that recommends `os.ReadFile` for an `os.Open` file used only by deferred `Close` and one `ReadAll` |
| `osexitafterdefer` | Custom `go/analysis` analyzer that flags process termination calls following a defer in the same function |
| `osexitinlibrary` | Custom `go/analysis` analyzer that flags `os.Exit` usage in library packages |
| `osremoveuncheckedcleanup` | Custom `go/analysis` analyzer that flags discarded errors from `os.Remove` and `os.RemoveAll` expression and `go` statements |
| `os-stat-ignored-error-deref` (`osstatignoredeerrorderef`) | Custom `go/analysis` analyzer that flags dereferences of `os.Stat` and `os.Lstat` results after their errors are discarded without a nil check |
| `ossetenvlibrary` | Custom `go/analysis` analyzer that flags `os.Setenv` usage in library packages |
| `packagelevelmutableslicemap` | Custom `go/analysis` analyzer that flags package-level slice/map `var` declarations mutated from inside a function body via `append()` re-assignment, index assignment, or `delete()` |
| `panic-in-library-code` (`panicinlibrarycode`) | Custom `go/analysis` analyzer that flags `panic()` usage in library packages |
| `prefercutprefix` | Custom `go/analysis` analyzer that flags matching `strings.HasPrefix`/`HasSuffix` guards followed by `strings.TrimPrefix`/`TrimSuffix` calls and recommends `strings.CutPrefix`/`CutSuffix` |
| `rawloginlib` | Custom `go/analysis` analyzer that flags standard-library `log` package calls in library packages |
| `readerstringconv` | Custom `go/analysis` analyzer that flags `strings.NewReader(string(b))` and `bytes.NewReader([]byte(s))` conversions and recommends the reader matching the original data |
| `reflect-deepequal-usage` (`reflectdeepequalusage`) | Custom `go/analysis` analyzer that flags `reflect.DeepEqual()` calls that should use typed equality operators or type-specific comparison functions |
| `regexpcompileinfunction` | Custom `go/analysis` analyzer that flags regexp compilation inside function bodies |
| `regexpdynamicpattern` | Custom `go/analysis` analyzer that flags regexp compile calls with non-constant patterns |
| `regexpmatchstringinfunction` | Custom `go/analysis` analyzer that flags regexp match calls with constant patterns inside functions |
| `seenmapbool` | Custom `go/analysis` analyzer that flags `map[string]bool` used as a set that should use `map[string]struct{}` |
| `slicemakezerolength` | Custom `go/analysis` analyzer that flags zero-length slice allocations before known-size range loops that append one element per iteration |
| `sortbasicslices` | Custom `go/analysis` analyzer that flags `sort.Strings`, `sort.Ints`, and `sort.Float64s` calls that can be replaced with `slices.Sort` |
| `sortslice` | Custom `go/analysis` analyzer that flags `sort.Slice` / `sort.SliceStable` calls that should use `slices.SortFunc` / `slices.SortStableFunc` |
| `splitindexzero` | Custom `go/analysis` analyzer that flags `strings.SplitN(s, sep, 2)[0]` calls that allocate a slice to read only the first segment |
| `broadparam` | Rejects unnecessarily broad compiler and workflow inputs |
| `stepyaml` | Rejects hand-written workflow steps and job settings in the compiler |
| `workflowwrite` | Rejects changes to resolved workflow fields |
| `splitlines-on-newline` (`splitlinesonnewline`) | Custom `go/analysis` analyzer that flags `strings.Split` calls using a newline separator |
| `sprintferrdot` | Custom `go/analysis` analyzer that flags redundant `.Error()` calls on error values passed to `fmt` format functions |
| `sprintferrorsnew` | Custom `go/analysis` analyzer that flags `errors.New(fmt.Sprintf(...))` calls that should use `fmt.Errorf` instead |
| `sprintfbool` | Custom `go/analysis` analyzer that flags `fmt.Sprintf("%t", b)` calls where `b` is a single bool value and suggests using `strconv.FormatBool(b)` instead |
| `sprintfint` | Custom `go/analysis` analyzer that flags `fmt.Sprintf` integer conversions that should use `strconv` helpers |
| `ssljson` | Custom `go/analysis` analyzer that validates SSL JSON skill artifacts in `.github/skills/` |
| `strconvparseignorederror` | Custom `go/analysis` analyzer that flags `strconv` parsing calls where the error return is discarded with `_` |
| `stringbytesroundtrip` | Custom `go/analysis` analyzer that flags redundant `string([]byte(s))` or `[]byte(string(b))` round-trip conversions that produce a wasteful intermediate copy |
| `stringreplaceminusone` | Custom `go/analysis` analyzer that flags `strings.Replace` calls with `n=-1` that should use `strings.ReplaceAll` |
| `stringsconcatloop` | Custom `go/analysis` analyzer that flags `string +=` concatenation inside `for`/`range` loops that should use `strings.Builder` |
| `stringscountcontains` | Custom `go/analysis` analyzer that flags `strings.Count(s, sub)` comparisons with `0` or `1` that should use `strings.Contains` or `!strings.Contains` |
| `stringsindexcontains` | Custom `go/analysis` analyzer that flags `strings.Index(s, substr)` comparisons with `-1` or `0` that should use `strings.Contains` or `!strings.Contains` |
| `stringsindexhasprefix` | Custom `go/analysis` analyzer that flags `strings.Index(s, sub)` comparisons with `0` (`== 0`, `!= 0`) that should use `strings.HasPrefix` or `!strings.HasPrefix` |
| `stringsjoinone` | Custom `go/analysis` analyzer that flags `strings.Join([]string{s}, sep)` calls with a single-element slice literal where the separator is unused and the call is equivalent to just `s` |
| `stringssplitfirst` | Custom `go/analysis` analyzer that flags `strings.Split(s, sep)[0]` with a constant non-empty separator |
| `timeafterleak` | Custom `go/analysis` analyzer that flags `time.After` in `select` cases inside loops that leak a timer channel on each iteration when another case fires first |
| `timesleepnocontext` | Custom `go/analysis` analyzer that flags `time.Sleep` calls in context-aware functions |
| `timenowsub` | Custom `go/analysis` analyzer that flags `time.Now().Sub(t)` calls that should use `time.Since(t)` |
| `timeurlparseignorederror` | Custom `go/analysis` analyzer that flags `time.Parse`, `time.ParseInLocation`, and `url.Parse` calls whose error return is discarded |
| `tolowerequalfold` | Custom `go/analysis` analyzer that flags case-insensitive comparisons via `strings.ToLower`/`ToUpper` that should use `strings.EqualFold` |
| `trimleftright` | Custom `go/analysis` analyzer that flags `strings.TrimLeft`/`TrimRight` calls with a multi-character literal cutset where `TrimPrefix`/`TrimSuffix` was likely intended |
| `trimspacestringbytes` | Custom `go/analysis` analyzer that reports `strings.TrimSpace(string(b))` for byte slices and recommends considering `bytes.TrimSpace(b)` |
| `typeassertionnil` | Custom `go/analysis` analyzer that flags single-value type assertions to pointer types and recommends the two-value form |
| `typeassertionokdiscarded` | Custom `go/analysis` analyzer that flags two-value type assertions whose `ok` result is discarded |
| `unchecked-slice-index` (`uncheckedsliceindex`) | Custom `go/analysis` analyzer that reports slice and string indexes without proven bounds checks |
| `unchecked-deferred-close` (`unchecked_deferredclose`) | Custom `go/analysis` analyzer that flags deferred `Close()` calls whose error return is ignored |
| `uncheckedtypeassertion` | Custom `go/analysis` analyzer that flags unchecked single-value type assertions |
| `uncheckedflushreturn` | Custom `go/analysis` analyzer that flags `Flush()` method calls where the error return is discarded |
| `walk-dir-ignored-error` (`walkdirignoredeerror`) | Custom `go/analysis` analyzer that flags `filepath.Walk`/`filepath.WalkDir` calls where the error return is discarded |
| `walkfuncerrshadow` | Custom `go/analysis` analyzer that flags `filepath.Walk`/`filepath.WalkDir` callbacks whose `err` parameter shadows an outer `err` variable assigned from the walk call |
| `wgdonenotdeferred` | Custom `go/analysis` analyzer that flags non-deferred `sync.WaitGroup.Done()` calls |
| `writebytestring` | Custom `go/analysis` analyzer that flags `w.Write([]byte(s))` calls where `s` is a string that can be replaced with `io.WriteString` |
| `writefilepublicpermsensitive` | Custom `go/analysis` analyzer that flags `FilePermPublic` on potentially sensitive paths or content |
| `internal` | Shared helper subpackages used by analyzers (`internal/filecheck`, `internal/nolint`, `internal/resourcetracker`) |

### Namespace exports

| Symbol | Description |
|---|---|
| `All` | Returns the canonical registry of all custom analyzers as `[]*analysis.Analyzer` for multichecker wiring, test assertions, and documentation consistency checks |
| `ErrorMessageAnalyzer` | Compatibility alias to `pkg/linters/errormessage.Analyzer` |

### Analyzer tiers

| Symbol | Description |
|---|---|
| `TierAll`, `TierFast`, `TierSlow` | Accepted tier names for `SelectTier` and the `GH_AW_LINT_TIER` environment variable. |
| `IsSlow` | Reports whether an analyzer name belongs to the slow tier. |
| `SelectTier` | Selects analyzers for a tier while preserving command-line flags for excluded analyzers; rejects flags that explicitly enable an analyzer outside the selected tier. |

## Usage Examples

```go
import (
	"github.com/github/gh-aw/pkg/linters/deferinloop"
	"github.com/github/gh-aw/pkg/linters/errorfwrapv"
	"github.com/github/gh-aw/pkg/linters/ctxbackground"
	"github.com/github/gh-aw/pkg/linters/excessivefuncparams"
	"github.com/github/gh-aw/pkg/linters/errormessage"
	"github.com/github/gh-aw/pkg/linters/errorsnewerrorstring"
	"github.com/github/gh-aw/pkg/linters/errstringmatch"
	"github.com/github/gh-aw/pkg/linters/execcommandoutputerrdiscard"
	"github.com/github/gh-aw/pkg/linters/execcommandwithoutcontext"
	"github.com/github/gh-aw/pkg/linters/fileclosenotdeferred"
	"github.com/github/gh-aw/pkg/linters/hardcodedfilepath"
	"github.com/github/gh-aw/pkg/linters/httpclientnotimeout"
	"github.com/github/gh-aw/pkg/linters/httpnoctx"
	"github.com/github/gh-aw/pkg/linters/httprespbodyclose"
	"github.com/github/gh-aw/pkg/linters/httpstatuscode"
	"github.com/github/gh-aw/pkg/linters/largefunc"
	"github.com/github/gh-aw/pkg/linters/lenstringzero"
	"github.com/github/gh-aw/pkg/linters/manualmutexunlock"
	"github.com/github/gh-aw/pkg/linters/osgetenvlibrary"
	"github.com/github/gh-aw/pkg/linters/osexitinlibrary"
	panicinlibrarycode "github.com/github/gh-aw/pkg/linters/panic-in-library-code"
	"github.com/github/gh-aw/pkg/linters/prefercutprefix"
	"github.com/github/gh-aw/pkg/linters/rawloginlib"
	"github.com/github/gh-aw/pkg/linters/regexpcompileinfunction"
	"github.com/github/gh-aw/pkg/linters/regexpdynamicpattern"
	"github.com/github/gh-aw/pkg/linters/regexpmatchstringinfunction"
	"github.com/github/gh-aw/pkg/linters/sortbasicslices"
	"github.com/github/gh-aw/pkg/linters/sortslice"
	"github.com/github/gh-aw/pkg/linters/sprintfbool"
	"github.com/github/gh-aw/pkg/linters/sprintfint"
	"github.com/github/gh-aw/pkg/linters/splitlines-on-newline"
	"github.com/github/gh-aw/pkg/linters/ssljson"
	"github.com/github/gh-aw/pkg/linters/stringssplitfirst"
	"github.com/github/gh-aw/pkg/linters/timesleepnocontext"
	"github.com/github/gh-aw/pkg/linters/trimleftright"
	"github.com/github/gh-aw/pkg/linters/typeassertionnil"
)

// Use with multichecker, singlechecker, or custom go/analysis driver.
_ = ctxbackground.Analyzer
_ = deferinloop.Analyzer
_ = errorfwrapv.Analyzer
_ = excessivefuncparams.Analyzer
_ = errormessage.Analyzer
_ = errorsnewerrorstring.Analyzer
_ = errstringmatch.Analyzer
_ = execcommandoutputerrdiscard.Analyzer
_ = execcommandwithoutcontext.Analyzer
_ = fileclosenotdeferred.Analyzer
_ = hardcodedfilepath.Analyzer
_ = httpclientnotimeout.Analyzer
_ = httpnoctx.Analyzer
_ = httprespbodyclose.Analyzer
_ = httpstatuscode.Analyzer
_ = largefunc.Analyzer
_ = lenstringzero.Analyzer
_ = manualmutexunlock.Analyzer
_ = osgetenvlibrary.Analyzer
_ = osexitinlibrary.Analyzer
_ = panicinlibrarycode.Analyzer
_ = prefercutprefix.Analyzer
_ = rawloginlib.Analyzer
_ = regexpcompileinfunction.Analyzer
_ = regexpdynamicpattern.Analyzer
_ = regexpmatchstringinfunction.Analyzer
_ = sortbasicslices.Analyzer
_ = sortslice.Analyzer
_ = sprintfbool.Analyzer
_ = sprintfint.Analyzer
_ = splitlinesonnewline.Analyzer
_ = ssljson.Analyzer
_ = stringssplitfirst.Analyzer
_ = timesleepnocontext.Analyzer
_ = trimleftright.Analyzer
_ = typeassertionnil.Analyzer
```

## Dependencies

**Internal**:
- `github.com/github/gh-aw/pkg/linters/appendbytestring` — append-byte-string analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/appendoneelement` — append-one-element analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/bytescomparestring` — bytes-compare-string analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/bytesbufferstring` — bytes-buffer-string analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/consolestderr` — console stderr formatter analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/contextcancelnotdeferred` — context-cancel-not-deferred analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/ctxbackground` — context-background analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/deferinloop` — defer-in-loop analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/errorfwrapv` — fmt-errorf-wrap-v analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/errormessage` — error-message analyzer subpackage (also re-exported as `ErrorMessageAnalyzer`)
- `github.com/github/gh-aw/pkg/linters/errortypeassertion` — error-type-assertion analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/errstringmatch` — err-string-match analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/execcommandoutputerrdiscard` — exec-command-output-error-discard analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/execcommandwithoutcontext` — exec-command-without-context analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/excessivefuncparams` — excessive-func-params analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/fileclosenotdeferred` — file-close-not-deferred analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/fmterrorfnoverbs` — fmt-errorf-no-verbs analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/formatintitoa` — format-int-itoa analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/fprintferrorunchecked` — unchecked-fprint-error analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/fprintlnsprintf` — fprintln-sprintf analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/globwalkignorederror` — glob-walk-ignored-error analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/hardcodedfilepath` — hard-coded-file-path analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/hasprefixdotdotpathescape` — parent-path prefix analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/httpclientnotimeout` — HTTP-client-timeout analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/httpnoctx` — HTTP-no-context analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/httprespbodyclose` — HTTP-response-body-close analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/httpstatuscode` — http-status-code analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/ignoredlocalerror` — ignored-local-error analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/ioutildeprecated` — ioutil-deprecated analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/jsondecoderunknownfields` — json-decoder-unknown-fields analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/jsonmarshalignoredeerror` — json-marshal-ignored-error analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/largefunc` — large-func analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/lenstringsplit` — len-strings-split analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/lenstringzero` — len-string-zero analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/logfatallibrary` — log-fatal-library analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/mapclearloop` — map-clear-loop analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/mapdeletecheck` — map-delete-check analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/manualmutexunlock` — manual-mutex-unlock analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/manualpathconcat` — manual-path-concat analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/osgetenvlibrary` — os-getenv-library analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/osisnotexist` — os-error-predicate analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/osopenreadallpreferreadfile` — os.Open/ReadAll simplification analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/osremoveuncheckedcleanup` — os-remove-unchecked-cleanup analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/os-stat-ignored-error-deref` — os-stat-ignored-error-deref analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/osexitafterdefer` — exit-after-defer analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/osexitinlibrary` — os-exit-in-library analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/ossetenvlibrary` — os-setenv-library analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/packagelevelmutableslicemap` — package-level-mutable-slice-map analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/panic-in-library-code` — panic-in-library-code analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/prefercutprefix` — prefer-cut-prefix analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/rawloginlib` — raw-log-in-lib analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/readerstringconv` — reader-string-conversion analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/regexpcompileinfunction` — regexp-compile-in-function analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/regexpdynamicpattern` — regexp-dynamic-pattern analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/regexpmatchstringinfunction` — regexp-match-in-function analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/seenmapbool` — seen-map-bool analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/sortbasicslices` — sort-basic-slices analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/sortslice` — sort-slice analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/sprintferrdot` — sprintf-err-dot analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/sprintferrorsnew` — sprintf-errors-new analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/sprintfbool` — sprintf-bool analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/sprintfint` — sprintf-int analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/ssljson` — ssl-json analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/strconvparseignorederror` — strconv-parse-ignored-error analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/stringbytesroundtrip` — string-bytes-round-trip analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/stringreplaceminusone` — string-replace-minus-one analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/stringscountcontains` — strings-count-contains analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/stringsindexcontains` — strings-index-contains analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/stringsindexhasprefix` — strings-index-has-prefix analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/stringsjoinone` — strings-join-one analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/stringssplitfirst` — strings-split-first analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/timeafterleak` — time-after-leak analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/timesleepnocontext` — time-sleep-no-context analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/timeurlparseignorederror` — time-url-parse-ignored-error analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/tolowerequalfold` — to-lower-equal-fold analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/trimleftright` — trim-left-right analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/trimspacestringbytes` — trim-space-string-bytes analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/typeassertionnil` — type-assertion-nil analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/typeassertionokdiscarded` — type-assertion-ok-discarded analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/unchecked-slice-index` — unchecked-slice-index analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/uncheckedtypeassertion` — unchecked-type-assertion analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/uncheckedflushreturn` — unchecked-flush-return analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/walk-dir-ignored-error` — walk-dir-ignored-error analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/walkfuncerrshadow` — walk-func-err-shadow analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/wgdonenotdeferred` — wg-done-not-deferred analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/writebytestring` — write-byte-string analyzer subpackage
- `github.com/github/gh-aw/pkg/linters/writefilepublicpermsensitive` — sensitive public permission analyzer subpackage

**Transitive / Internal helpers**:
- `github.com/github/gh-aw/pkg/linters/internal/filecheck` — shared file-path filtering helpers used by multiple analyzers
- `github.com/github/gh-aw/pkg/linters/internal/nolint` — shared `//nolint` directive parsing helpers used by multiple analyzers
- `github.com/github/gh-aw/pkg/linters/internal/resourcetracker` — shared deferred-cleanup state machine used by analyzers that flag manual resource cleanup

**External**:
- `golang.org/x/tools/go/analysis` — analyzer framework
- `golang.org/x/tools/go/analysis/passes/inspect` — AST inspection support
- `golang.org/x/tools/go/ast/inspector` — efficient AST traversal

## Design Notes

- The package is intentionally organized as a namespace (`pkg/linters/*`) so individual analyzers remain isolated and independently testable.
- CI enforces selected production analyzers via the native and WebAssembly `LINTER_FLAGS` lists in `.github/workflows/cgo.yml`; `fprintferrorunchecked` is excluded from blocking checks and reported separately as a non-blocking warning on native Go code.
- `consolestderr` has dedicated blocking steps on both targets. `TestCIEnforcedLintersMatchTargets` requires the combined bulk and dedicated analyzer sets to match across native and WebAssembly targets, independently of the registry guard.
- `typeassertionnil` is registered but excluded from CI enforcement pending a cross-platform enforcement-readiness audit.
- `unchecked_deferredclose` is registered but excluded from CI enforcement until existing deferred `Close()` findings are remediated.
- `walkdirignoredeerror` is registered but excluded from CI enforcement until existing discarded `WalkDir` errors in `pkg/cli/audit_threat_detection.go` and `pkg/cli/model_routing.go` are remediated.
- `timeurlparseignorederror` is registered but excluded from CI enforcement until existing discarded parse errors are remediated.
- `ignoredlocalerror` is registered but excluded from CI enforcement until existing ignored local errors are reviewed.
- `excessivefuncparams` exposes a `-max-params` analyzer flag and defaults to `8` parameters (`DefaultMaxParams`).
- `largefunc` exposes a `-max-lines` analyzer flag, defaults to `60` lines (`DefaultMaxLines`), and skips `_test.go` files.
- `osexitinlibrary` helps enforce separation between library logic and process-level termination.

<!-- BEGIN SOURCE-VERIFIED EXPORT COVERAGE -->
## Source-verified export coverage

This appendix is generated from the current non-test Go source files in this package and records any exported top-level symbols that are not already described above.

| Category | Count |
|----------|------:|
| Types | 0 |
| Constants | 3 |
| Variables | 1 |
| Functions and methods | 3 |
| Additional symbols documented in this appendix | 0 |

The sections above already mention every exported top-level symbol in the current source tree.
<!-- END SOURCE-VERIFIED EXPORT COVERAGE -->

---

*This specification is automatically maintained by the [spec-extractor](../../.github/workflows/spec-extractor.md) workflow.*
