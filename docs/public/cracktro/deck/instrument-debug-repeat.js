window.CracktroDeck.slide({
  id: "instrument-debug-repeat",
  scope: true,
  build: ({ deckChildren, h, letters, resetIndex, sfx, stepper, withPrompt }) => {
    // Instrument · Debug · Repeat: the ringing station. Every non-test Go file under pkg/ is one dot; the daily Go Logger workflow ships every session (17 of 17 merged, 20 Oct to 4 Dec 2026), yet its manifest predicate `grep -q "var log = logger.New"` matches only the literal package logger, so it still flags 2,159 of 2,161 files, 861 of which already declare a named logger (Go allows one `log` per package). Measured from gh-aw (refresh/instrument-debug-repeat.md); the DEBUG rerun card is illustrative
    resetIndex();
    // measured: refresh/instrument-debug-repeat.mjs, pkg/ snapshot 5 Dec 2026, [log] PRs 20 Oct to 4 Dec 2026
    const D = {
      codes:
        "abbbbbbbbaababbabbaababbababbbabbbbBabbababBbaaabaaAaaaaabbbaabbabaaabbbbbabaabbBabbbabbbbabaabbbbbbaabaaaaAbaaaaaabaaaaaaabbaababbaabaaabaaaaabaaaabbbbbababbbaaaabbbabbbaaaabbabbaaBbbabbababbbbbbbbaaaaaaaaaaaaaaaaabbabbbbbbabbbbabbbbbaabbBaaabbbbabbaabbbaaaaababaabbbaaaaabbbabababbabbbababbbbbaabbabbbbbbbbbaaaaabbbbbbbbbbbabbbbabbbbbbbbbbbbbbababbbbbbbbaabbbababbbaaaaabbbbbbababbbbbaababaabbbbaabababbbbaabbbbbbbbbbabbbBbaaaaabbbbabaabbaBaabbaaabbbbbbbabaababbaaabbbabaaabaaaababbbbbbabbabbbbababaabababbbabbbbbbaabbbbbbbaabbbbbbabbaabbaaaababbbbaaaaaaaaabbbbbbbbabaabbbbaabbbbbbbbabbabbabaaababbbabbbbbaababaababbbbbAaaaaabbbbbbaaabbbaaAbaaaababbbaaabbbbbbbbbbbbbbabbaaaaaaBaabaaaaBaaaabbbabbbbbabaaaaaaaaaaaaaabaaaabaaaaaaaaaaaaaaaaabaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaabaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaBaaaaaaaaaaaabaaaabBBBbaabBbaaaaBbaaAAAAaAAbbabbbaBBBbbaaaaaabaaaabbabbbaababbbabaaaaaaBaababaabaaaaaBaaaBabbaaaaabbbbbaabbbbbaaabbbbbbbbbbbbaaabbbaaaaabaababaaaababbbaaababbbbbbaaaababaaabbaabbabaaabbababbbbaabbbbbabbaaaaabbbaaaaabbbbbbbbaaaaaaaabababbbbbbbbbbbbbaabbaabaaabbbbbaabbbaaaaaabbaaaaaaaaaaaaabbbbbbaaaaabbbabbabbaaaaaAbbabbaaaaaaBbabbaaabaaaaaaaaaaabaaaaaaaaabbbbabbbaabbaaabbbbabaaaaAaaabbbaaaaaaaaabaaaaaababbbaaaaaaaaaabbaaaaabaabbbbbababaabaaaaaababbaaaaabbababbbaabbbbabaaaaaaababaabbbbbbbaaababaaabbbabaaaabaabaaaaaaaaaaaaabBaaaaababaabbabaababbbbbbbaabaabbbabbabbbbbbbabbbbbbbaaaabbbbbaaaaababbabbabababbaaaaaaAaaaaaaaaabbabbababbbbaaBaaaabbbbbbbaaabbaabbBBababbababbababbaaaabaaaaaaaaabbbbabaaaaaaaaaaaaaaaaaaababaaaaaaaaaaaaaaaaaaaaaaaaaaaaaabaaaaaabaaaabaaaabaaaaaaaabaaaaaaaaaaaaaaaaaaabaaaaaaabaaaabaaabaaaabaaaaaaaababaaabaaaaaaaaaaabbabaaaaaaaaabaaaaabaaaaaaaaaabaaaaaaaaaaaababaaaaaabaaaaaaaaaaaaaaaaaaaaaaaaaaaaaabaaaabaaaaaaaaabaaaabaaaababaaaaabaaaabaaabaaaaaaaaaaaaaaaaaaaaaaaaaaaaaabaaaaaaaaabaaaaaaaaaaaaaabaaaaababaaaabaaaaaaaaaaaaaababaaaababaaaaaaaaaaaaaaaaaBAaAaabbaBbBBBBbbaBBBaBBaaaaaaaaaaaAaacaaAaaaaAaaaaaaaaaaaaaababbaaaaaabaabaaababaabaabaaaaaaaaaaaabbbabababbabBbbabaaaacaaaaaabaaabbababaaaaaababbaaaaaaabbaabbbbbaaabaabaaaaaaabbbbbabbbbbbbbbaabbbbbababbbbbbbbbbbaaabaaaaaabaaababaabaaaaaaaabaaaaaa",
      dirs: ":702,actions:14,actionslanguageservice:10,aw:6,cachepolicy:1,checkoutpolicy:1,codemod:5,compilerenv:1,gradershell:3,lint:63,shellpattern:1,taint:29,:694,:4,appendbytestring:1,appendbytestring/testdata:5,appendoneelement:1,appendoneelement/testdata:2,blankassigncomma:1,blankassigncomma/testdata:1,blankassignedcleanuperror:1,blankassignedcleanuperror/testdata:3,bufferresetbeforereuse:1,bufferresetbeforereuse/testdata:1,bufioscannererunchecked:1,bufioscannererunchecked/testdata:2,bytesbufferstring:1,bytesbufferstring/testdata:2,bytescomparestring:1,bytescomparestring/testdata:7,closeerrorunchecked:1,closeerrorunchecked/testdata:3,consolestderr:2,consolestderr/testdata:3,contextcancelnotdeferred:1,contextcancelnotdeferred/testdata:3,ctxbackground:1,ctxbackground/testdata:3,deferinloop:1,deferinloop/testdata:1,deferred-error-unchecked:1,deferred-error-unchecked/testdata:2,errorfwrapv:1,errorfwrapv/testdata:1,errormessage:1,errormessage/testdata:2,errorsnewerrorstring:1,errorsnewerrorstring/testdata:1,errortypeassertion:1,errortypeassertion/testdata:1,errstringmatch:1,errstringmatch/testdata:2,excessivefuncparams:1,excessivefuncparams/testdata:1,execcommandoutputerrdiscard:5,execcommandoutputerrdiscard/testdata:2,execcommandwithoutcontext:1,execcommandwithoutcontext/testdata:2,fileclosenotdeferred:1,fileclosenotdeferred/testdata:3,filepathwalkpreferwalkdir:1,filepathwalkpreferwalkdir/testdata:4,fmterrorfnoverbs:1,fmterrorfnoverbs/testdata:2,formatintitoa:1,formatintitoa/testdata:4,fprintferrorunchecked:1,fprintferrorunchecked/testdata:2,fprintlnsprintf:1,fprintlnsprintf/testdata:4,generatedyamlheredoc:1,generatedyamlheredoc/testdata:1,globwalkignorederror:1,globwalkignorederror/testdata:2,goroutinemissingrecover:1,goroutinemissingrecover/testdata:2,goroutineresourceleak:2,goroutineresourceleak/testdata:4,hardcodedfilepath:1,hardcodedfilepath/testdata:2,hasprefixdotdotpathescape:1,hasprefixdotdotpathescape/testdata:3,httpclientnotimeout:1,httpclientnotimeout/testdata:1,httpnoctx:1,httpnoctx/testdata:1,httprespbodyclose:1,httprespbodyclose/testdata:3,httpstatuscode:1,httpstatuscode/testdata:1,ignoredlocalerror:1,ignoredlocalerror/testdata:3,internal/analyzerutil:1,internal/analyzerutil/analyzertest:1,internal/analyzerutil/analyzertest/testdata:1,internal/astutil:2,internal/coverage:1,internal/filecheck:1,internal/nolint:1,internal/parentmap:1,internal/resourcetracker:1,internal/resourcetracker/testdata:1,ioutildeprecated:1,ioutildeprecated/testdata:2,jsondecodertrailingdataunchecked:1,jsondecodertrailingdataunchecked/testdata:1,jsondecoderunknownfields:1,jsondecoderunknownfields/testdata:2,jsonmarshalignoredeerror:1,jsonmarshalignoredeerror/testdata:2,jsonunmarshalbytesconversion:1,jsonunmarshalbytesconversion/testdata:2,largefunc:1,largefunc/testdata:1,lenstringsplit:1,lenstringsplit/testdata:2,lenstringzero:1,lenstringzero/testdata:5,logfatallibrary:1,logfatallibrary/testdata:4,manualmutexunlock:1,manualmutexunlock/testdata:2,manualpathconcat:1,manualpathconcat/testdata:1,mapclearloop:1,mapclearloop/testdata:2,mapdeletecheck:1,mapdeletecheck/testdata:1,nilctxpassed:1,nilctxpassed/testdata:3,os-stat-ignored-error-deref:1,os-stat-ignored-error-deref/testdata:1,osexitafterdefer:1,osexitafterdefer/testdata:3,osexitinlibrary:1,osexitinlibrary/testdata:5,osgetenvlibrary:1,osgetenvlibrary/testdata:2,osisnotexist:1,osisnotexist/testdata:3,osopenreadallpreferreadfile:1,osopenreadallpreferreadfile/testdata:3,osremoveuncheckedcleanup:1,osremoveuncheckedcleanup/testdata:2,ossetenvlibrary:1,ossetenvlibrary/testdata:5,packagelevelmutableslicemap:1,packagelevelmutableslicemap/testdata:1,panic-in-library-code:1,panic-in-library-code/testdata:2,prefercutprefix:1,prefercutprefix/testdata:1,rawloginlib:1,rawloginlib/testdata:4,readerstringconv:1,readerstringconv/testdata:4,reflect-deepequal-usage:1,reflect-deepequal-usage/testdata:4,regexpcompileinfunction:1,regexpcompileinfunction/testdata:4,regexpdynamicpattern:1,regexpdynamicpattern/testdata:1,regexpmatchstringinfunction:1,regexpmatchstringinfunction/testdata:5,seenmapbool:1,seenmapbool/testdata:1,slicemakezerolength:1,slicemakezerolength/testdata:2,sortbasicslices:1,sortbasicslices/testdata:3,sortslice:1,sortslice/testdata:3,splitindexzero:1,splitindexzero/testdata:2,splitlines-on-newline:1,splitlines-on-newline/testdata:3,sprintfbool:1,sprintfbool/testdata:9,sprintferrdot:1,sprintferrdot/testdata:1,sprintferrorsnew:1,sprintferrorsnew/testdata:1,sprintfint:1,sprintfint/testdata:5,ssljson:1,ssljson/testdata:1,strconvparseignorederror:1,strconvparseignorederror/testdata:2,stringbytesroundtrip:1,stringbytesroundtrip/testdata:1,stringreplaceminusone:1,stringreplaceminusone/testdata:2,stringsconcatloop:1,stringsconcatloop/testdata:1,stringscountcontains:1,stringscountcontains/testdata:1,stringsindexcontains:1,stringsindexcontains/testdata:2,stringsindexhasprefix:1,stringsindexhasprefix/testdata:2,stringsjoinone:1,stringsjoinone/testdata:1,stringssplitfirst:1,stringssplitfirst/testdata:2,timeafterleak:1,timeafterleak/testdata:1,timenowsub:1,timenowsub/testdata:3,timesleepnocontext:1,timesleepnocontext/testdata:1,tolowerequalfold:1,tolowerequalfold/testdata:4,trimleftright:1,trimleftright/testdata:1,trimspacestringbytes:1,trimspacestringbytes/testdata:3,typeassertionnil:1,typeassertionnil/testdata:1,typeassertionokdiscarded:1,typeassertionokdiscarded/testdata:1,unchecked-deferred-close:1,unchecked-deferred-close/testdata:2,unchecked-slice-index:1,unchecked-slice-index/testdata:1,uncheckedflushreturn:1,uncheckedflushreturn/testdata:1,uncheckedtypeassertion:1,uncheckedtypeassertion/testdata:1,walk-dir-ignored-error:1,walk-dir-ignored-error/testdata:2,walkfuncerrshadow:1,walkfuncerrshadow/testdata:1,wgdonenotdeferred:1,wgdonenotdeferred/testdata:1,writebytestring:1,writebytestring/testdata:9,writefilepublicpermsensitive:1,writefilepublicpermsensitive/testdata:5,actionpins:6,agentdrain:12,atif:3,bom:3,colorwriter:2,connectors:29,console:33,constants:8,ctxutil:2,envutil:1,errorutil:1,fileutil:4,github:2,githubapi:2,gitutil:2,importinpututil:1,intent:4,jsonutil:1,lifecycle:2,logger:5,modelsdev:1,parser:74,repoutil:1,scanfindings:1,semverutil:1,setutil:1,sliceutil:1,stats:1,stringutil:9,styles:3,syncutil:1,testutil:2,timeutil:1,tty:2,types:4,typeutil:4,validationerror:1,workqueue:17",
      sections: [
        ["workflow", 836],
        ["cli", 694],
        ["linters", 383],
        ["other", 248],
      ],
      latest: [1935, 1936],
      files: [3, 5, 5, 5, 5, 2, 2, 4, 5, 5, 5, 5, 1, 1, 1, 5, 2],
    };
    const COLS = 64,
      P = 15,
      LH = 26,
      GW = COLS * P,
      N = D.codes.length;
    // index -> [x, y] and directory label
    const pos = new Array(N),
      dirOf = new Array(N),
      heads = [];
    let i = 0,
      y = 0;
    for (const [sec, n] of D.sections) {
      heads.push([sec, n, y]);
      y += LH;
      for (let k = 0; k < n; k++, i++) pos[i] = [(k % COLS) * P + P / 2, y + Math.floor(k / COLS) * P + P / 2];
      y += Math.ceil(n / COLS) * P + 6;
    }
    const GH = y;
    {
      let j = 0,
        s = 0,
        left = D.sections[0][1];
      for (const run of D.dirs.split(",")) {
        const c = run.lastIndexOf(":"),
          name = run.slice(0, c);
        for (let k = +run.slice(c + 1); k > 0; k--, j++) {
          while (left === 0) left = D.sections[++s][1];
          const sec = D.sections[s][0];
          dirOf[j] = "pkg/" + (sec === "other" ? name : sec + (name ? "/" + name : ""));
          left--;
        }
      }
    }
    const lc = D.codes.toLowerCase(),
      LATEST = new Set(D.latest);
    const ns = "http://www.w3.org/2000/svg";
    const layer = cls => {
      const el = document.createElementNS(ns, "svg");
      el.setAttribute("class", cls);
      el.setAttribute("width", String(GW));
      el.setAttribute("height", String(GH));
      el.setAttribute("aria-hidden", "true");
      return el;
    };
    const path = (el, fill, stroke = "none", width = 0) => {
      const p = document.createElementNS(ns, "path");
      p.setAttribute("fill", fill);
      p.setAttribute("stroke", stroke);
      p.setAttribute("stroke-width", String(width));
      el.append(p);
      return p;
    };
    // Batched SVG paths keep the file map sharp without large canvas backing stores.
    const base = layer("idr-cv"),
      over = layer("idr-cv idr-over"),
      marks = [path(base, "#3d444d"), path(base, "#79c0ff"), path(base, "#4493f826", "#4493f8", 1.6), path(base, "#79c0ff", "#4493f8", 1.6), path(base, "#f0f6fc")],
      crosses = path(over, "none", "#ffa657", 2);
    const crossPath = pos.map(([x, y], j) => (lc[j] === "b" ? `M${x - 6} ${y + 6}l12 -12` : "")).join("");
    const dot = (x, y, r) => `M${x - r} ${y}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0Z`;
    const draw = beat => {
      const d = ["", "", "", "", ""];
      for (let j = 0; j < N; j++) {
        const [x, y] = pos[j],
          ch = D.codes[j],
          k = lc[j],
          hit = (ch !== k && beat >= 1) || LATEST.has(j);
        if (k === "a") d[hit ? 1 : 0] += dot(x, y, hit ? 4.5 : 2.2);
        else if (k === "b") d[hit ? 3 : 2] += dot(x, y, 5);
        else d[4] += `M${x - 5} ${y - 5}h10v10h-10Z`;
      }
      marks.forEach((p, j) => p.setAttribute("d", d[j]));
      crosses.setAttribute("d", beat >= 2 ? crossPath : "");
    };
    const ping = D.latest.map(j => h("div", { class: "idr-ping", style: `left:${pos[j][0]}px;top:${pos[j][1]}px` }));
    const tip = h("div", { class: "idr-tip" });
    const gridEv = CracktroDeck.evidence({
      kind: "yaml",
      title: "Real station scope",
      file: ".github/workflows/go-logger.md",
      first: 38,
      lines: [
        '    current_sha="$(git rev-parse HEAD)"',
        '    current_files="$out_dir/current-files.txt"',
        '    processed_files="$cache_dir/processed-files.txt"',
        "    find pkg -name '*.go' -type f ! -name '*_test.go' | sort > \"$current_files\"",
        '    [ -f "$processed_files" ] || : > "$processed_files"',
      ],
      mark: [41],
      note: "Go Logger's pre-flight step lists every non-test Go file under pkg/, the same population each dot on the map stands for.",
      href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L38-L42",
    });
    gridEv.classList.add("idr-evb", "idr-evg");
    const grid = h(
      "div",
      { class: "idr-grid", style: `width:${GW}px;height:${GH}px` },
      ...heads.map(([s, n, hy]) => h("div", { class: "idr-sec", style: `top:${hy}px` }, `pkg/${s === "other" ? "*" : s} · ${window.CracktroMeasurements.format({ value: n })} files`)),
      base,
      over,
      ...ping,
      tip,
      gridEv
    );
    grid.addEventListener("mousemove", e => {
      const r = base.getBoundingClientRect(),
        sx = ((e.clientX - r.left) / r.width) * GW,
        sy = ((e.clientY - r.top) / r.height) * GH;
      let best = -1,
        bd = 64;
      for (let j = 0; j < N; j++) {
        const dx = pos[j][0] - sx,
          dy = pos[j][1] - sy,
          dd = dx * dx + dy * dy;
        if (dd < bd) ((bd = dd), (best = j));
      }
      if (best < 0) return void tip.classList.remove("on");
      const k = lc[best];
      tip.replaceChildren(
        ...deckChildren([
          h("b", {}, dirOf[best], "/"),
          h("br"),
          k === "a" ? "no logger" : k === "b" ? "named logger" : "var log logger",
          D.codes[best] !== k ? " · Go Logger touched it" : "",
          h("br"),
          "register: ",
          k === "c" ? "logged ✓" : k === "b" ? "unlogged (misread)" : "unlogged",
        ])
      );
      tip.style.left = Math.min(GW - 250, pos[best][0] + 12) + "px";
      tip.style.top = pos[best][1] + 12 + "px";
      tip.classList.add("on");
    });
    grid.addEventListener("mouseleave", () => tip.classList.remove("on"));
    const legend = h(
      "div",
      { class: "idr-leg" },
      h("span", {}, h("i", { class: "idr-k a" }), "no logger"),
      h("span", {}, h("i", { class: "idr-k b" }), "named logger"),
      h("span", {}, h("i", { class: "idr-k c" }), "var log"),
      h("span", {}, h("i", { class: "idr-k t" }), "touched by Go Logger"),
      h("span", {}, h("i", { class: "idr-k x" }), "register misreads")
    );
    const maxF = Math.max(...D.files);
    const bars = D.files.map((f, j) => h("div", { class: "idr-bar", style: "--h:" + String((f / maxF) * 40 + 6) + "px;--d:" + String(j * 60) + "ms" }, h("b"), h("em", {}, "✓")));
    const card = (tag, title, body, evb) => {
      const el = h("div", { class: "idr-card" });
      el.replaceChildren(...deckChildren([h("div", { class: "idr-tag" }, tag), h("div", { class: "idr-t" }, title), body]));
      evb.classList.add("idr-evb");
      el.append(evb);
      return el;
    };
    const cards = [
      card(
        "SESSION · 3 DEC",
        "The station rings: one more PR",
        [h("div", { class: "idr-m" }, "2 Go files · +17 lines · 5 log calls"), h("code", {}, 'var exportLog = logger.New("bom:export")'), h("code", {}, 'var validateLog = logger.New("bom:validate")')],
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real session limits",
          file: ".github/workflows/go-logger.md",
          first: 214,
          lines: [
            "## Important Constraints",
            "",
            "1. **Maximum 5 files per pull request** - Keep changes focused and reviewable",
            "2. **Skip test files** - Never modify files ending in `_test.go`",
            "3. **No side effects** - Logger arguments must NOT compute anything or cause side effects",
            "4. **Follow logger naming convention** - Use `pkg:filename` pattern (e.g., `workflow:compiler`)",
          ],
          mark: [216, 219],
          note: "Each Go Logger session touches at most five files and names its loggers pkg:filename, which is why the 3 Dec session added bom:export and bom:validate.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L214-L219",
        })
      ),
      card(
        "LOGBOOK · 20 OCT – 4 DEC",
        "17 of 17 sessions merged",
        [h("div", { class: "idr-bars" }, ...deckChildren(bars)), h("div", { class: "idr-m" }, "61 file touches · 57 files · +324 lines")],
        CracktroDeck.evidence({
          kind: "pull",
          title: "Real logbook entry",
          file: "PR #30747 · [log] Add debug logging to 5 workflow pkg files",
          outcome: "Merged",
          first: 6,
          lines: [
            "- Log when a runtime ID is not in existing requirements (entering the else branch)",
            "- Log when cloning a known runtime with custom action config vs. using it as-is",
            "- Log when creating a new `RuntimeRequirement` from a known runtime",
            "- Log when skipping an unknown runtime with no `action-repo` specified",
            "",
            "### `pkg/workflow/engine_api_targets.go`",
            "- `GetCopilotAPITarget`: entry log + log which resolution path is taken (explicit `api-target` vs. derived from `GITHUB_COPILOT_BASE_URL`)",
            "- `GetGeminiAPITarget`: entry log + log which path is taken (custom `GEMINI_API_BASE_URL`, default endpoint, or empty)",
          ],
          mark: [6],
          note: "Go Logger Enhancement opened this pull request; a maintainer merged it.",
          href: "https://github.com/github/gh-aw/pull/30747",
          source: {
            kind: "yaml",
            file: ".github/workflows/go-logger.md",
            first: 23,
            lines: ["safe-outputs:", "  create-pull-request:", "    labels:", "    - enhancement", "    - automation", '    title-prefix: "[log] "'],
            mark: [24, 28],
            note: "Every session ends in one pull request titled [log], so the logbook is the list of [log] pull requests and their merges.",
            href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L23-L28",
          },
        })
      ),
      card(
        "REGISTER · THE MANIFEST PREDICATE",
        "Still 2,159 of 2,161 unlogged",
        [
          h("code", {}, 'grep -q "var log = logger.New"'),
          h("div", { class: "idr-m" }, h("span", { class: "idr-o" }, "861 misread"), ": they log as ", h("i", {}, "exportLog"), ", ", h("i", {}, "actionPinsLog"), "… Go allows one ", h("i", {}, "log"), " per package."),
        ],
        CracktroDeck.evidence({
          kind: "yaml",
          title: "Real manifest predicate",
          file: ".github/workflows/go-logger.md",
          first: 59,
          lines: ["    while IFS= read -r rel; do", '      [ -f "$rel" ] || continue', '      if ! grep -q "var log = logger.New" "$rel"; then', '        echo "$rel" >> "$files_needing_logger"', "      fi"],
          mark: [61],
          note: "The Go Logger manifest flags a file as needing a logger unless it contains the literal var log = logger.New, so files with named loggers never count as logged.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/.github/workflows/go-logger.md?plain=1#L59-L63",
        })
      ),
      card(
        "RECOVERY · ILLUSTRATIVE",
        "Has a log line saved a run?",
        [
          h("code", {}, "$ DEBUG=bom:* gh aw … 2> debug.log"),
          h("code", { class: "idr-dim" }, "bom:export write format=spdx +2ms"),
          h("div", { class: "idr-m" }, "saves on record: ", h("span", { class: "idr-o" }, "unknown, not 0"), h("br"), "the logbook shows delivery, not a debugging speedup"),
        ],
        CracktroDeck.evidence({
          kind: "markdown",
          title: "Real DEBUG rerun",
          file: "docs/src/content/docs/troubleshooting/common-issues.md",
          first: 415,
          lines: [
            "Use `--verbose`, set `ACTIONS_STEP_DEBUG = true`, or inspect MCP config with `gh aw mcp inspect`. The `DEBUG` environment variable enables internal logging for any `gh aw` command (to `stderr`, showing namespace, message, and elapsed time). Common namespaces: `cli:compile_command`, `workflow:compiler`, `workflow:expression_extraction`, `parser:frontmatter`; wildcards match any suffix.",
            "",
            "```bash",
            "DEBUG=* gh aw compile                              # all logs",
            "DEBUG=workflow:* gh aw compile my-workflow         # specific package",
            "DEBUG=workflow:*,cli:* gh aw compile my-workflow   # multiple packages",
            "DEBUG=*,-workflow:test gh aw compile my-workflow   # exclude a logger",
            "DEBUG_COLORS=0 DEBUG=* gh aw compile 2>&1 | tee debug.log  # capture to file",
          ],
          mark: [415, 422],
          note: "The documented recovery path: rerun with DEBUG set to a logger namespace and capture stderr; no record says how often this has saved a run.",
          href: "https://github.com/github/gh-aw/blob/e1ddc83902f5a7356cef18a20aa08f8d196b25a3/docs/src/content/docs/troubleshooting/common-issues.md?plain=1#L415-L422",
        })
      ),
    ];
    const wrap = h(
      "div",
      { class: "idr-wrap" },
      h("div", { class: "idr-left" }, grid, legend),
      h("div", { class: "idr-panel" }, ...cards),
      h("div", { class: "idr-cap" }, "MEASURED · gh-aw pkg/ non-test Go files, snapshot 5 Dec 2026 · [log] PRs 20 Oct – 4 Dec 2026 · coverage is shared repo state · DEBUG rerun illustrative")
    );
    const BEAT = 6200,
      HOLD = 9000,
      LAST = cards.length - 1;
    let t0 = 0,
      beat = -1,
      manual = false;
    const show = b => {
      if (b === beat) return;
      if (beat >= 0 && b > beat) sfx.pop(b);
      beat = b;
      draw(b);
      cards.forEach((c, j) => {
        c.classList.toggle("on", j <= b);
        c.classList.toggle("cur", j === b);
      });
      wrap.classList.toggle("b0", b === 0);
      wrap.classList.toggle("b2", b >= 2);
    };
    const step = stepper(LAST, { onStep: show });
    return withPrompt({
      id: "instrument-debug-repeat",
      group: "process",
      under: "improvers",
      notes:
        "What: Each dot is one non-test Go file under pkg/. gh-aw's daily Go Logger workflow adds side-effect-free debug log calls, at most five files per pull request, built, formatted and merged by a human. Its latest session added two named loggers, bom:export and bom:validate. Its logbook: 17 [log] pull requests from 20 Oct to 4 Dec 2026, 17 merged, 61 file touches (changed files summed) over 57 files, +324 lines. Its register is the manifest predicate grep -q \"var log = logger.New\": it still flags 2,159 of 2,161 files as unlogged, and 861 of them already declare a logger under another name. Go allows one package-level log per package, so most files need a named logger the predicate cannot see; even the workflow's own newest loggers stay on its list. Measured on a 5 Dec 2026 snapshot by reproducing the predicate, not from a captured run manifest; the 40-file candidate cap and new-file priority bound what the agent actually sees. Coverage (863 files declare a logger) is shared repository state, not all Go Logger's work. The DEBUG rerun card is illustrative: recoveries from these logs are not recorded, so their value is unknown, not zero.\nWhy: An improver that measures its own progress needs a register that can see its work; otherwise it keeps working a list that never shrinks.\nWhen: Use it when a scheduled improver selects work from a scan: check the scan recognises the improvement it asks for.",
      ...step,
      enter(dir) {
        t0 = 0;
        manual = dir < 0;
        beat = -1;
        step.enter(dir);
      },
      tick(t) {
        if (!t0) t0 = t;
        if (manual) return;
        const u = (t - t0) % (LAST * BEAT + HOLD);
        const target = Math.min(LAST, Math.floor(u / BEAT));
        if (target < step.current()) step.reset();
        while (step.current() < target) step.onNext();
      },
      onNext() {
        if (!step.onNext()) return false;
        manual = true;
        return true;
      },
      onPrev() {
        if (!step.onPrev()) return false;
        manual = true;
        return true;
      },
      el: h(
        "section",
        { class: "slide" },
        h("div", { class: "slide-head" }, h("div", { class: "kicker" }, "Every session ships. The register never moves."), h("h2", { style: "--lg:#79c0ff" }, letters("Instrument · Debug · "), letters("Repeat", "l-grad"))),
        wrap
      ),
    });
  },
});
