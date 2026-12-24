// Package linters is a namespace for gh-aw's custom Go analysis linters.
//
// All 112 active analyzers:
//
//   - appendbytestring — flags append(b, []byte(s)...) calls where s is a string that can be simplified to append(b, s...)
//   - appendoneelement — flags append(s, []T{x}...) calls where a single-element slice literal is spread and can be simplified to append(s, x)
//   - blankassigncomma — flags assignment statements where every result is discarded via 2 or more blank identifiers
//   - blankassignedcleanuperror — reports discarded errors from os.Remove, os.RemoveAll, os.WriteFile, and os.MkdirAll when assigned to _, including in deferred closures
//   - bufferresetbeforereuse — flags bytes.Buffer or strings.Builder reuse after a read without an intervening Reset
//   - bufioscannererunchecked — flags bufio.Scanner loops that do not check Err after scanning completes
//   - bytesbufferstring — reports string(buf.Bytes()) calls where buf is a bytes.Buffer value and suggests buf.String() instead
//   - bytescomparestring — flags string(a) == string(b) and string(a) != string(b) comparisons where a and b are []byte values and recommends bytes.Equal for clearer intent
//   - bytesnewbufferstringreadonly — flags bytes.NewBufferString values passed directly to io.Reader parameters; use strings.NewReader
//   - closeerrorunchecked — reports Close() method calls where the error return value is explicitly discarded
//   - consolestderr — flags stdout-aware console formatters and renderers written directly to stderr
//   - contextcancelnotdeferred — flags context cancel functions called directly instead of deferred
//   - ctxbackground — flags context.Background() inside functions that already receive a context
//   - deferinloop — flags defer statements placed directly inside for or range loop bodies
//   - deferrerrorunchecked — flags deferred calls that discard an error return value
//   - errorfwrapv — flags fmt.Errorf calls that pass error arguments without %w wrapping
//   - errormessage — flags non-actionable error message patterns in changed files
//   - errorsnewerrorstring — reports errors.New(err.Error()) calls that discard the original error
//   - errortypeassertion — flags type assertions from error to concrete types and recommends errors.As
//   - errstringmatch — flags brittle strings.Contains(err.Error(), "...") checks
//   - excessivefuncparams — flags function declarations with too many positional parameters
//   - execcommandoutputerrdiscard — reports exec.Cmd output calls whose failures discard stderr diagnostics
//   - execcommandwithoutcontext — flags exec.Command calls inside functions that already receive context.Context
//   - fileclosenotdeferred — reports manually closed files without a matching deferred Close()
//   - filepathwalkpreferwalkdir — reports filepath.Walk calls and recommends filepath.WalkDir
//   - fmterrorfnoverbs — flags fmt.Errorf calls with no format verbs, recommending errors.New
//   - formatintitoa — flags strconv.FormatInt(int64(x), 10) for int arguments that should use strconv.Itoa
//   - fprintferrorunchecked — flags fmt.Fprintf/Fprint/Fprintln assignments that explicitly discard all return values
//   - fprintlnsprintf — flags fmt.Fprintln(..., fmt.Sprintf(...)) patterns
//   - generatedyamlheredoc — flags shell heredocs embedded in generated workflow YAML and directs callers to JavaScript rendering
//   - globwalkignorederror — flags filepath.Glob and os.ReadDir calls where the error return is discarded with _
//   - goroutinemissingrecover — flags goroutines started via a function literal whose body does not install a top-level defer/recover guard
//   - goroutineresourceleak — flags goroutine resource acquisitions without deferred cleanup before a possible exit, channels without a close or safely buffered send/receive pair, and loop-launched goroutines without WaitGroup synchronization
//   - hardcodedfilepath — flags hard-coded file path string literals that match known path constants or should be extracted as named constants
//   - hasprefixdotdotpathescape — reports path-like strings.HasPrefix(value, "..") checks that also match legitimate names like "..foo"
//   - httpclientnotimeout — reports net/http.Client composite literals without a Timeout field
//   - httpnoctx — flags HTTP calls that do not accept a context.Context
//   - httprespbodyclose — flags HTTP response bodies that are not closed
//   - httpstatuscode — flags HTTP status code anti-patterns
//   - ignoredlocalerror — reports discarded errors from functions in the gh-aw module
//   - ioutildeprecated — reports uses of deprecated io/ioutil functions that should be replaced with io or os package equivalents
//   - jsondecodertrailingdataunchecked — reports in-memory JSON decoders whose first Decode is not followed by a Decode that checks for io.EOF
//   - jsondecoderunknownfields — reports JSON decoders that do not reject unknown fields
//   - jsonmarshalignoredeerror — flags json.Marshal/Unmarshal calls where the error is discarded with _
//   - jsonunmarshalbytesconversion — reports json.Unmarshal calls that convert a string to []byte
//   - largefunc — flags function bodies that exceed a configurable line-count threshold
//   - lenstringsplit — flags len(strings.Split(s, sep)) with a non-empty separator that should use strings.Count(s, sep)+1
//   - lenstringzero — flags len(s) == 0 / len(s) != 0 on string values that should use s == "" / s != ""
//   - logfatallibrary — reports log.Fatal, log.Fatalf, and log.Fatalln calls inside library packages where they implicitly call os.Exit and bypass deferred cleanup
//   - manualmutexunlock — flags non-deferred mutex Unlock() calls
//   - manualpathconcat — flags manual "/" separator string concatenation used to build paths that should use filepath.Join or path.Join
//   - mapclearloop — reports range-over-map loops that delete every entry and can be replaced with clear(m)
//   - mapdeletecheck — reports redundant map membership checks before delete(m, k) calls since delete is already a no-op for missing keys
//   - nilctxpassed — flags function calls where nil is passed as a context.Context argument
//   - osexitafterdefer — flags os.Exit and log.Fatal calls following a defer in the same function
//   - osexitinlibrary — flags os.Exit calls in library packages
//   - osgetenvlibrary — flags os.Getenv calls in library packages
//   - osisnotexist — flags legacy os error predicates that should use errors.Is or errors.As for wrapped errors
//   - osopenreadallpreferreadfile — recommends os.ReadFile for files used only by deferred Close and a single ReadAll
//   - osremoveuncheckedcleanup — flags os.Remove and os.RemoveAll expression and go statements where the error return is discarded
//   - osstatignoredeerrorderef — flags os.Stat/os.Lstat results dereferenced after discarding their errors without a nil check
//   - ossetenvlibrary — flags os.Setenv calls in library packages
//   - packagelevelmutableslicemap — reports mutation of package-level slice/map variables from inside function bodies, which risks data races and cross-call state leaks
//   - panicinlibrarycode — flags panic() calls in library packages
//   - prefercutprefix — flags strings.HasPrefix/HasSuffix guards followed by matching TrimPrefix/TrimSuffix calls; use strings.CutPrefix/CutSuffix
//   - rawloginlib — flags direct usage of the standard log package in library packages
//   - readerstringconv — flags strings.NewReader(string(b)) and bytes.NewReader([]byte(s)) calls that copy data only to change reader type
//   - reflectdeepequalusage — flags reflect.DeepEqual calls that should use typed equality or type-specific comparison functions
//   - regexpcompileinfunction — flags regexp.MustCompile/Compile calls inside functions
//   - regexpdynamicpattern — flags regexp compile calls whose pattern is not a compile-time constant
//   - regexpmatchstringinfunction — flags regexp.MatchString/Match calls with constant patterns inside functions
//   - seenmapbool — flags map[string]bool used as a set that should use map[string]struct{}
//   - slicemakezerolength — flags zero-length slice allocations before known-size range loops that append one element per iteration
//   - sortbasicslices — flags sort.Strings, sort.Ints, and sort.Float64s calls that should use slices.Sort
//   - sortslice — flags sort.Slice / sort.SliceStable calls that should use slices.SortFunc / slices.SortStableFunc
//   - splitindexzero — flags strings.SplitN(s, sep, 2)[0] calls that allocate a slice to read only the first segment; use strings.Cut
//   - broadparam — requires narrow compiler and workflow inputs
//   - stepyaml — rejects new hand-written compiler steps and job settings
//   - workflowwrite — rejects writes to resolved workflow fields
//   - splitlinesonnewline — flags strings.Split calls using a newline separator that can retain carriage returns on CRLF input or produce a trailing empty element
//   - sprintferrdot — flags redundant .Error() calls on error values passed to fmt format functions
//   - sprintferrorsnew — flags errors.New(fmt.Sprintf(...)) calls that should use fmt.Errorf instead
//   - sprintfbool — flags fmt.Sprintf("%t", b) calls where b is a single bool value and suggests using strconv.FormatBool(b) instead
//   - sprintfint — flags fmt.Sprintf calls that format integers that should use strconv.Itoa
//   - ssljson — validates ssl.json skill artifacts in .github/skills/ against the SSL spec
//   - strconvparseignorederror — flags strconv parsing calls where the error is discarded with _
//   - stringbytesroundtrip — reports redundant string/[]byte round-trip conversions such as string([]byte(s)) or []byte(string(b)) that produce a wasteful intermediate copy
//   - stringreplaceminusone — flags strings.Replace calls with n=-1 that should use strings.ReplaceAll
//   - stringsconcatloop — flags string += or x = x + y concatenation inside for/range loops that should use strings.Builder
//   - stringscountcontains — reports strings.Count(s, sub) comparisons with 0 or 1 (e.g. > 0, >= 1, == 0, != 0, < 1, <= 0) and their yoda-order variants that should use strings.Contains(s, sub) or !strings.Contains(s, sub)
//   - stringsindexcontains — flags strings.Index(s, substr) comparisons that should use strings.Contains
//   - stringsindexhasprefix — reports strings.Index(s, sub) comparisons with 0 (== 0 and != 0) and their yoda-order variants that should use strings.HasPrefix(s, sub) or !strings.HasPrefix(s, sub)
//   - stringsjoinone — flags strings.Join([]string{s}, sep) calls with a single-element slice literal where the separator is unused and the call is equivalent to just s
//   - stringssplitfirst — flags strings.Split(s, sep)[0] with a constant non-empty separator; use strings.Cut to read the first segment without allocating a slice
//   - timeafterleak — flags time.After in select cases inside loops that leak timer channels
//   - timesleepnocontext — flags time.Sleep calls in context-aware functions that should propagate cancellation
//   - timenowsub — reports time.Now().Sub(t) calls that should be simplified to time.Since(t)
//   - timeurlparseignorederror — flags time and URL parsing calls where the error is discarded
//   - tolowerequalfold — flags case-insensitive comparisons via ToLower/ToUpper that should use EqualFold
//   - trimleftright — flags strings.TrimLeft/TrimRight calls with a multi-character literal cutset where TrimPrefix/TrimSuffix was likely intended
//   - trimspacestringbytes — reports strings.TrimSpace(string(b)) for byte slices and recommends considering bytes.TrimSpace
//   - typeassertionnil — flags single-value type assertions to pointer types and recommends the two-value form
//   - typeassertionokdiscarded — flags two-value type assertions whose ok result is discarded
//   - uncheckedsliceindex — reports slice and string indexes without proven bounds
//   - unchecked_deferredclose — reports defer Close() calls that ignore error return values
//   - uncheckedtypeassertion — flags unchecked single-value type assertions
//   - uncheckedflushreturn — flags Flush() method calls where the error return is discarded
//   - walkdirignoredeerror — flags filepath.Walk/WalkDir calls where the error return is discarded
//   - walkfuncerrshadow — flags filepath.Walk/WalkDir callbacks whose err parameter shadows an outer err variable assigned from the walk call
//   - wgdonenotdeferred — flags non-deferred sync.WaitGroup.Done() calls
//   - writebytestring — flags w.Write([]byte(s)) calls where s is a string that can be replaced with io.WriteString(w, s)
//   - writefilepublicpermsensitive — flags FilePermPublic on potentially sensitive paths or content
//
// The package also exposes a compatibility alias (ErrorMessageAnalyzer) that
// points to the errormessage subpackage analyzer.
package linters
