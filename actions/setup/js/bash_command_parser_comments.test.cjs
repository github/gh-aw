// @ts-check

import { describe, it, expect } from "vitest";
import { createRequire } from "module";
import { spawnSync } from "node:child_process";

const require = createRequire(import.meta.url);
const { splitOnPipelineOperators, extractCommandNamesFromPipeline } = require("./bash_command_parser.cjs");
const { buildCopilotSDKPermissionHandler } = require("./copilot_sdk_permissions.cjs");

const checkPermission = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(cat)", "shell(echo)", "shell(jq)", "shell(wc)"] }, () => ({ kind: "approve-once" }));

const lineEndings = [
  { name: "LF", value: "\n" },
  { name: "CRLF", value: "\r\n" },
];

describe("commented Bash script fixtures", () => {
  it.each([
    {
      name: "shebang and file header",
      script: "#!/usr/bin/env bash\n# Read the data\ncat data.json",
      segments: ["cat data.json"],
      names: ["cat"],
    },
    {
      name: "inline comment at EOF",
      script: "cat data.json # Read only",
      segments: ["cat data.json"],
      names: ["cat"],
    },
    {
      name: "comment-only final line",
      script: "cat data.json\n# Finished",
      segments: ["cat data.json"],
      names: ["cat"],
    },
    {
      name: "indented comments and blank lines",
      script: "\n  # Header\n\n\t# Another comment\n\tcat data.json\n\n  # Footer\n",
      segments: ["cat data.json"],
      names: ["cat"],
    },
    {
      name: "empty inline comments",
      script: "echo ready #\ncat data.json\t#\n#",
      segments: ["echo ready", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "comment immediately after semicolon",
      script: "echo ready;# Ignore this\ncat data.json",
      segments: ["echo ready", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "comment immediately after pipe",
      script: "cat data.json |# Ignore this\nwc -l",
      segments: ["cat data.json", "wc -l"],
      names: ["cat", "wc"],
    },
    {
      name: "comment immediately after AND",
      script: "cat data.json &&# Ignore this\necho done",
      segments: ["cat data.json", "echo done"],
      names: ["cat", "echo"],
    },
    {
      name: "comment immediately after OR",
      script: "cat data.json ||# Ignore this\necho missing",
      segments: ["cat data.json", "echo missing"],
      names: ["cat", "echo"],
    },
    {
      name: "commented command is not executable",
      script: "# python3 -c 'print(1)'\ncat data.json\n# another_tool",
      segments: ["cat data.json"],
      names: ["cat"],
    },
    {
      name: "single-quoted hashes and operators",
      script: "echo '# literal && not_a_command' # Actual comment\ncat data.json",
      segments: ["echo '# literal && not_a_command'", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "double-quoted hashes and operators",
      script: 'echo "# literal | not_a_command" # Actual comment\ncat data.json',
      segments: ['echo "# literal | not_a_command"', "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "multiline single-quoted text",
      script: "echo 'first line\n# literal second line' # Actual comment\ncat data.json",
      segments: ["echo 'first line\n# literal second line'", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "multiline double-quoted text",
      script: 'echo "first line\n# literal second line" # Actual comment\ncat data.json',
      segments: ['echo "first line\n# literal second line"', "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "hash inside filename",
      script: "cat report#draft.json # Actual comment\nwc -l report#draft.json",
      segments: ["cat report#draft.json", "wc -l report#draft.json"],
      names: ["cat", "wc"],
    },
    {
      name: "hash inside URL",
      script: "echo https://example.invalid/page#section # Actual comment\ncat data.json",
      segments: ["echo https://example.invalid/page#section", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "hash adjoining empty single quotes",
      script: "echo ''#literal # Actual comment\ncat data.json",
      segments: ["echo ''#literal", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "hash adjoining empty double quotes",
      script: 'echo ""#literal # Actual comment\ncat data.json',
      segments: ['echo ""#literal', "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "escaped hash",
      script: String.raw`echo \#literal # Actual comment` + "\ncat data.json",
      segments: [String.raw`echo \#literal`, "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "escaped space before literal hash",
      script: String.raw`echo value\ #literal # Actual comment` + "\ncat data.json",
      segments: [String.raw`echo value\ #literal`, "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "escaped tab before literal hash",
      script: "echo value\\\t#literal # Actual comment\ncat data.json",
      segments: ["echo value\\\t#literal", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "escaped quote before literal hash",
      script: String.raw`echo \"#literal # Actual comment` + "\ncat data.json",
      segments: [String.raw`echo \"#literal`, "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "escaped operator does not start a comment",
      script: String.raw`echo \;#literal # Actual comment` + "\ncat data.json",
      segments: [String.raw`echo \;#literal`, "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "parameter length and prefix removal",
      script: "echo ${#value} ${path##*/} # Actual comment\ncat data.json",
      segments: ["echo ${#value} ${path##*/}", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "space and hash in parameter default",
      script: "echo ${value:- # fallback} # Actual comment\ncat data.json",
      segments: ["echo ${value:- # fallback}", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "nested parameter defaults",
      script: "echo ${outer:-${inner:- # fallback}} # Actual comment\ncat data.json",
      segments: ["echo ${outer:-${inner:- # fallback}}", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "quoted closing brace in parameter default",
      script: "echo ${value:-'}' # fallback} # Actual comment\ncat data.json",
      segments: ["echo ${value:-'}' # fallback}", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "quoted hash inside command substitution",
      script: "echo $(printf '%s' '# literal') # Actual comment\ncat data.json",
      segments: ["echo $(printf '%s' '# literal')", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "continued command before inline comment",
      script: "jq \\\n  '.[]' \\\n  data.json # Filter entries\nwc -l data.json",
      segments: ["jq '.[]' data.json", "wc -l data.json"],
      names: ["jq", "wc"],
    },
    {
      name: "standalone comment after line continuation",
      script: "echo \\\n# This ends the logical command\ncat data.json",
      segments: ["echo", "cat data.json"],
      names: ["echo", "cat"],
    },
    {
      name: "assignment with inline comment",
      script: '# Configuration\nDATA=data.json # Input path\ncat "$DATA" # Read it',
      segments: ["DATA=data.json", 'cat "$DATA"'],
      names: ["cat"],
    },
    {
      name: "for loop with comments around structural keywords",
      script: '# Iterate over inputs\nfor file in first.json second.json; do # Loop body\n  cat "$file" # Read input\ndone # End loop\necho done',
      segments: ["for file in first.json second.json", "do", 'cat "$file"', "done", "echo done"],
      names: ["cat", "echo"],
    },
    {
      name: "conditional with comments on every clause",
      script: "if # Condition follows\n  grep -q community data.json # Search\nthen # Match\n  cat data.json # Read\nelse # No match\n  echo missing # Report\nfi # End",
      segments: ["if", "grep -q community data.json", "then", "cat data.json", "else", "echo missing", "fi"],
      names: ["grep", "cat", "echo"],
    },
    {
      name: "function declaration and invocation",
      script: "function report # Define helper\n{ # Start body\n  cat data.json # Read\n} # End body\nreport # Invoke",
      segments: ["function report", "{", "cat data.json", "}", "report"],
      names: ["cat", "report"],
    },
    {
      name: "attribution summary script",
      script:
        '#!/usr/bin/env bash\n# Use precomputed data\nDATA_DIR=/tmp/gh-aw/agent/community-data\n# Count authors\njq length "$DATA_DIR/attribution_by_author.json" # Count\n# Summarize issues\njq \'[.[].count] | add\' "$DATA_DIR/attribution_by_author.json" # Sum\necho done # Finished',
      segments: ["DATA_DIR=/tmp/gh-aw/agent/community-data", 'jq length "$DATA_DIR/attribution_by_author.json"', "jq '[.[].count] | add' \"$DATA_DIR/attribution_by_author.json\"", "echo done"],
      names: ["jq", "echo"],
    },
  ])("parses $name", ({ script, segments, names }) => {
    expect(splitOnPipelineOperators(script)).toEqual(segments);
    expect(extractCommandNamesFromPipeline(script)).toEqual(names);
  });
});

describe.each(lineEndings)("comment placement with $name line endings", ({ value: newline }) => {
  for (const separator of ["\n", ";", "&&", "||", "|", "&", "|&"]) {
    it(`ignores inert comments around ${JSON.stringify(separator)} separators`, () => {
      const text = "inert comment";
      const operator = separator === "\n" ? newline : separator;
      const script = [`# ${text}`, `cat data.json ${operator} # ${text}`, `jq length ${operator} # ${text}`, `wc -l # ${text}`, `# ${text}`].join(newline);
      expect(splitOnPipelineOperators(script)).toEqual(["cat data.json", "jq length", "wc -l"]);
      expect(extractCommandNamesFromPipeline(script)).toEqual(["cat", "jq", "wc"]);
      expect(checkPermission({ kind: "shell", fullCommandText: script })).toEqual({ kind: "approve-once" });
    });
  }

  it.each(["#", "# Header", "  # Indented", "\t# Tabbed", "#!/usr/bin/env bash", '# Unclosed "quotes && $(subshells'])("keeps comment-only requests fail-closed: %s", comment => {
    const script = `${comment}${newline}${comment}`;
    expect(splitOnPipelineOperators(script)).toEqual([]);
    expect(extractCommandNamesFromPipeline(script)).toEqual([]);
    expect(checkPermission({ kind: "shell", fullCommandText: script }).kind).toBe("reject");
  });

  it.each([
    { name: "standalone comments", prefix: "# Allowed read\ncat data.json\n# Next command is not allowed\n" },
    { name: "inline comments with unmatched quotes", prefix: 'cat data.json # Ignore this "quote and && operator\n' },
    { name: "comment ending in backslash", prefix: "cat data.json # This comment does not continue \\\n" },
    { name: "quoted hash", prefix: "echo '# literal' && " },
    { name: "multiline quoted hash", prefix: 'echo "first line\n# literal" && ' },
    { name: "escaped hash", prefix: String.raw`echo \#literal && ` },
    { name: "escaped space", prefix: String.raw`echo value\ #literal && ` },
    { name: "escaped quote", prefix: String.raw`echo \"#literal && ` },
    { name: "parameter default", prefix: "echo ${value:- # literal} && " },
    { name: "nested parameter defaults", prefix: "echo ${outer:-${inner:- # literal}} && " },
  ])("cannot conceal a disallowed command with $name", ({ prefix }) => {
    const script = `${prefix}python3 -c 'print(1)' # Final comment`.replace(/\n/g, newline);
    expect(extractCommandNamesFromPipeline(script)).toContain("python3");
    expect(checkPermission({ kind: "shell", fullCommandText: script }).kind).toBe("reject");
  });
});

function expectBashToReachProbe(fullCommandText) {
  const result = spawnSync("bash", ["--noprofile", "--norc", "-c", 'forbidden_probe() { builtin printf "\\nMOCK_REACHED\\n"; }\n' + fullCommandText], {
    env: {},
    encoding: "utf8",
    timeout: 2000,
  });
  expect(result.error).toBeUndefined();
  expect(result.status).toBe(0);
  expect(result.stdout).toContain("\nMOCK_REACHED\n");
}

describe("comment parser security boundaries", () => {
  it.each([
    "echo ok & forbidden_probe",
    "echo ok&forbidden_probe",
    "echo ok & # Background command\nforbidden_probe",
    "echo ok 2>&1&forbidden_probe",
    String.raw`echo ok \>&forbidden_probe`,
    'echo ok "${value:-"x #"}"; forbidden_probe',
    '#\recho ok "\nforbidden_probe\n#"',
    "echo ok\r#; forbidden_probe",
    "echo ok $\\\n{value:-x #}; forbidden_probe",
    "shopt -s extglob\necho ok @(x #); forbidden_probe",
    "X=${Y:- echo } forbidden_probe",
    "X=${Y:-' echo '} forbidden_probe",
    String.raw`X=a\ echo forbidden_probe`,
    'X=a"b echo " forbidden_probe',
    "X=a'b echo ' forbidden_probe",
    String.raw`X="a"Y=\ echo forbidden_probe`,
    `X=a"b Y='" forbidden_probe ' Z='`,
    "X=\\\necho forbidden_probe",
    "X=a\\\necho forbidden_probe",
    "X=a\\\r\nforbidden_probe",
  ])("rejects scripts whose disallowed command is reached by the Bash oracle: %j", fullCommandText => {
    expectBashToReachProbe(fullCommandText);
    for (const grant of ["shell(echo)", "shell(echo ok:*)"]) {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(shopt)", grant] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  });

  it.each([
    "echo ok & forbidden_probe",
    "echo ok&forbidden_probe",
    "echo ok & # Background command\nforbidden_probe",
    "echo ok # Commented ampersand &\nforbidden_probe",
    "echo ok 2>&1&forbidden_probe",
    "echo ok 2<&0 & forbidden_probe",
    "echo ok &>output & forbidden_probe",
    "echo ok &>>output&forbidden_probe",
    String.raw`echo ok \>&forbidden_probe`,
    "echo ok |& forbidden_probe",
  ])("checks every command around ampersands: %s", fullCommandText => {
    expect(extractCommandNamesFromPipeline(fullCommandText)).toContain("forbidden_probe");
    for (const grant of ["shell(echo)", "shell(echo:*)", "shell(echo ok:*)"]) {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: [grant] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  });

  it.each([
    ["shell(forbidden)", "forbidden\\\n_probe"],
    ["shell(forbidden_pr:*)", "forbidden_pr\\\nobe"],
    ["shell(forbidden _probe:*)", "forbidden\\\n_probe"],
  ])("does not split a word at a line continuation for %s: %j", (grant, fullCommandText) => {
    expectBashToReachProbe(fullCommandText);
    const handler = buildCopilotSDKPermissionHandler({ allowedTools: [grant] }, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
  });

  it.each(["X=a> echo forbidden_probe", `X=a"b Y='" >out forbidden_probe ' Z='`])("rejects assignment words that end at a redirection: %s", fullCommandText => {
    expect(checkPermission({ kind: "shell", fullCommandText }).kind).toBe("reject");
  });

  it.each(["PATH=./payload ls", "PATH=./payload:$PATH ls -la", "X=1 BASH_ENV=./payload.sh ls", "LD_PRELOAD=./evil.so ls", "IFS=/ ls", "PATH=./payload; ls", "PATH=./payload\nls", "for PATH in ./payload; do ls; done"])(
    "rejects execution-sensitive assignments under shell(ls:*): %j",
    fullCommandText => {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(ls:*)"] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  );

  it("allows an execution-sensitive assignment only when a rule spells it out", () => {
    const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(GIT_PAGER=cat git log:*)"] }, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "shell", fullCommandText: "GIT_PAGER=cat git log --oneline" }).kind).toBe("approve-once");
    expect(handler({ kind: "shell", fullCommandText: "GIT_PAGER=./evil git log --oneline" }).kind).toBe("reject");
  });

  it.each(["GOFLAGS", "RUSTC_WRAPPER", "npm_config_script_shell", "XDG_CONFIG_HOME", "PERLLIB", "PYTHONUSERBASE", "OPENSSL_CONF", "OPENSSL_MODULES", "OPENSSL_ENGINES", "GEM_HOME"])("rejects code-loading assignment %s", name => {
    const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(ls:*)"] }, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "shell", fullCommandText: `${name}=payload ls` }).kind).toBe("reject");
    expect(handler({ kind: "shell", fullCommandText: "DATA=x ls" }).kind).toBe("approve-once");
  });

  it.each(["printf -v PATH %s ./payload", "printf '-v' PATH %s ./payload", "printf -vPATH %s ./payload", "printf $OPT PATH %s ./payload", "printf >/dev/null -v PATH %s ./payload", "printf * PATH %s ./payload"])(
    "rejects variable-writing printf: %s",
    command => {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(printf)", "shell(ls)"] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText: `${command}; ls` }).kind).toBe("reject");
      expect(handler({ kind: "shell", fullCommandText: "printf '%s' hello; ls" }).kind).toBe("approve-once");
    }
  );

  it.each(["if printf -v PATH %s ./payload; then ls; fi", "while printf -v PATH %s ./payload; do ls; done", "printf {-v,PATH} %s ./payload; ls"])("rejects disguised variable-writing printf: %s", fullCommandText => {
    const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(printf)", "shell(ls)"] }, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
  });

  it("does not extend an exact grant to individual compound segments", () => {
    const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(GIT_PAGER=cat git log)"] }, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "shell", fullCommandText: "GIT_PAGER=cat git log" }).kind).toBe("approve-once");
    expect(handler({ kind: "shell", fullCommandText: "GIT_PAGER=cat git log && GIT_PAGER=cat git log" }).kind).toBe("reject");
  });

  it("does not allow an assignment-only wildcard to authorize other assignments", () => {
    const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(DATA=x:*)"] }, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "shell", fullCommandText: "DATA=x PATH=./payload ls" }).kind).toBe("reject");
    const exact = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(PATH=./trusted)"] }, () => ({ kind: "approve-once" }));
    expect(exact({ kind: "shell", fullCommandText: "PATH=./trusted" }).kind).toBe("approve-once");
    expect(exact({ kind: "shell", fullCommandText: "PATH=./trusted; PATH=./trusted" }).kind).toBe("reject");
  });

  it("matches sensitive assignment values without normalizing quoted or escaped whitespace", () => {
    for (const prefix of ["PATH='./trusted tools' ls", String.raw`PATH=./trusted\ tools ls`]) {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: [`shell(${prefix}:*)`] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText: `${prefix} -l` }).kind).toBe("approve-once");
      expect(handler({ kind: "shell", fullCommandText: `${prefix.replace(" tools", "  tools")} -l` }).kind).toBe("reject");
    }
  });

  it.each([
    "echo ok & echo done &",
    "echo ok & # Background command\ncat data.json",
    "echo ok 2>&1",
    "echo ok &>output",
    "echo ok |& cat data.json",
    "echo ${value:-a&b} # Actual comment",
    "A=\"a b\" B='c d' C=e\\ f D=${E:- g} echo ok",
    "X=a \\\n  echo ok \\\n  data.json",
    "echo ok \\\n  && \\\n  cat data.json",
    "ec\\\nho ok",
  ])("preserves permitted commands and ampersand redirections: %s", fullCommandText => {
    expect(checkPermission({ kind: "shell", fullCommandText }).kind).toBe("approve-once");
  });

  it.each(["echo ok ${value:-foo|bar} && cat data.json", "echo ok ${value:-foo;bar} && cat data.json"])("keeps command separators inside parameter expansions: %s", fullCommandText => {
    expect(splitOnPipelineOperators(fullCommandText)).toEqual([fullCommandText.slice(0, fullCommandText.indexOf(" && ")), "cat data.json"]);
    expect(extractCommandNamesFromPipeline(fullCommandText)).toEqual(["echo", "cat"]);
    expect(checkPermission({ kind: "shell", fullCommandText })).toEqual({ kind: "approve-once" });
  });

  it.each(["echo ok\r#; forbidden_probe", "echo ok\\\r#; forbidden_probe", "echo ok;\v#; forbidden_probe", "echo ok;\u00a0#; forbidden_probe"])("does not treat non-Bash whitespace as a comment boundary: %j", fullCommandText => {
    expect(extractCommandNamesFromPipeline(fullCommandText)).toContain("forbidden_probe");
    for (const grant of ["shell(echo)", "shell(echo ok:*)"]) {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: [grant] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  });

  it.each(["\r", "\v", "\f", "\u00a0", "\u2003", "\u2028", "\u2029", "\ufeff"])("preserves non-Bash word characters after separators: %j", character => {
    for (const separator of [";", "&&", "||", "|", "&", "\n"]) {
      const fullCommandText = `echo ok${separator}${character}#; forbidden_probe`;
      expect(extractCommandNamesFromPipeline(fullCommandText)).toContain("forbidden_probe");
      expect(checkPermission({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  });

  it.each(["echo ok $\\\n{value:-x #}; forbidden_probe", "echo ok $\\\n'x #'; forbidden_probe", 'echo ok "$\\\n(echo x)"; forbidden_probe', 'echo ok "$\\\n{value:-x #}"; forbidden_probe'])(
    "rejects expansion openers separated by escaped newlines: %s",
    fullCommandText => {
      for (const grant of ["shell(echo)", "shell(echo ok:*)"]) {
        const handler = buildCopilotSDKPermissionHandler({ allowedTools: [grant] }, () => ({ kind: "approve-once" }));
        expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
      }
    }
  );

  it("does not reinterpret escaped-newline openers in comments or single quotes", () => {
    const fullCommandText = "# $\\\n# {comment text\ncat data.json && echo '$\\\n{literal}'";
    expect(extractCommandNamesFromPipeline(fullCommandText)).toEqual(["cat", "echo"]);
  });

  describe.each(["?", "*", "+", "@", "!"])("unsupported %s(...) patterns", operator => {
    it.each(["", "\\\n", "\\\n\\\n"])("rejects glob operators separated from parentheses by %j", continuation => {
      for (const prefix of ["", "shopt -s extglob\n"]) {
        const fullCommandText = `${prefix}echo ok ${operator}${continuation}(x #); forbidden_probe`;
        for (const grant of ["shell(echo)", "shell(echo ok:*)"]) {
          const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(shopt)", grant] }, () => ({ kind: "approve-once" }));
          expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
        }
        expect(splitOnPipelineOperators(fullCommandText)).toEqual([]);
        expect(extractCommandNamesFromPipeline(fullCommandText)).toEqual([]);
      }
    });
  });

  it.each(["echo '@(x #)' # Actual comment\ncat data.json", 'echo "!(x #)" # Actual comment\ncat data.json', String.raw`echo @\(x\ \#\) # Actual comment` + "\ncat data.json", "# Ignore @(x #) and $(unclosed\necho ok\ncat data.json"])(
    "preserves quoted, escaped, and commented glob syntax: %s",
    fullCommandText => {
      expect(extractCommandNamesFromPipeline(fullCommandText)).toEqual(["echo", "cat"]);
      expect(checkPermission({ kind: "shell", fullCommandText }).kind).toBe("approve-once");
    }
  );

  it.each([
    'echo ok "${value:-"x #"}"; forbidden_probe',
    'echo ok "${value:+"x #"}"; forbidden_probe',
    'echo ok "${outer:-${inner:-"x #"}}"; forbidden_probe',
    'echo ok "$(printf "x #")"; forbidden_probe',
    'echo ok "`printf "x #"`"; forbidden_probe',
    "echo ok $(printf ')x #'); forbidden_probe",
    "echo ok $(printf %s ${value:-)x #}); forbidden_probe",
    "echo ok $'x \\' #'; forbidden_probe",
  ])("cannot hide a following command using nested shell quoting: %s", fullCommandText => {
    for (const grant of ["shell(echo)", "shell(echo ok:*)"]) {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: [grant] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
    const segments = splitOnPipelineOperators(fullCommandText);
    if (segments.length > 0) expect(extractCommandNamesFromPipeline(fullCommandText)).toContain("forbidden_probe");
  });

  it.each(['#\recho ok "\nforbidden_probe\n#"', '# ignored\recho ok "\nforbidden_probe\n#"', 'echo ok # ignored\recho ok "\nforbidden_probe\n#"', '# ignored\r\r\recho ok "\nforbidden_probe\n#"'])(
    "does not let carriage returns terminate a Bash comment: %j",
    fullCommandText => {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell(echo ok:*)"] }, () => ({ kind: "approve-once" }));
      expect(extractCommandNamesFromPipeline(fullCommandText)).toContain("forbidden_probe");
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  );

  it.each(["# Header\rcat data.json", "# Header\r  # Another comment\rcat data.json", '# Header\r"unclosed quote'])("keeps carriage returns inside comment text: %j", script => {
    expect(splitOnPipelineOperators(script)).toEqual([]);
    expect(extractCommandNamesFromPipeline(script)).toEqual([]);
    expect(checkPermission({ kind: "shell", fullCommandText: script }).kind).toBe("reject");
  });

  it.each(['echo "${value:-#literal}" # Actual comment\ncat data.json', 'echo "${outer:-${inner:-#literal}}" # Actual comment\ncat data.json'])("preserves simple parameter expansions: %s", script => {
    expect(extractCommandNamesFromPipeline(script)).toEqual(["echo", "cat"]);
    expect(checkPermission({ kind: "shell", fullCommandText: script }).kind).toBe("approve-once");
  });

  it.each([
    "echo $[1 + 1]",
    'echo "$[1 + 1]"',
    "echo $\\\n[1 + 1]",
    'echo "$\\\n[1 + 1]"',
    "echo ${value@P}",
    'echo "${value@P}"',
    "echo ${array[0]}",
    'echo "${array[0]}"',
    "echo ${!reference}",
    'echo "${!reference}"',
    "echo ${value:1:2}",
    'echo "${value:1:2}"',
    "echo ${value:-$HOME}",
  ])("denies active unsafe expansions before matching restricted grants: %s", fullCommandText => {
    for (const grant of ["shell(echo)", "shell(echo:*)", `shell(${fullCommandText})`]) {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: [grant] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  });

  it.each(["echo '$[1 + 1] ${value@P}'", String.raw`echo "\$[1 + 1] \${value@P}"`, String.raw`echo \$[1 + 1] \${value@P}`, 'echo "${value:-\\$[1 + 1]}"'])("permits literal and escaped unsafe expansion syntax: %s", fullCommandText => {
    expect(checkPermission({ kind: "shell", fullCommandText }).kind).toBe("approve-once");
  });

  it.each(["echo $()", "X=$() echo ok", "echo ${X:-$()}", 'echo "$()"', "echo $\\\n()", "echo ok | echo $()"])("denies active substitutions before matching restricted grants: %s", fullCommandText => {
    for (const grant of ["shell(echo)", "shell(echo:*)", `shell(${fullCommandText})`]) {
      const handler = buildCopilotSDKPermissionHandler({ allowedTools: [grant] }, () => ({ kind: "approve-once" }));
      expect(handler({ kind: "shell", fullCommandText }).kind).toBe("reject");
    }
  });

  it.each(["echo '$()'", String.raw`echo "\$()"`, "echo ok # $()", "cat <<< '$()'"])("permits inert substitution syntax: %s", fullCommandText => {
    expect(checkPermission({ kind: "shell", fullCommandText }).kind).toBe("approve-once");
  });

  it.each(["<<", "<\\\n<"])("denies here-documents where shell expansion rules differ: %j", operator => {
    expect(checkPermission({ kind: "shell", fullCommandText: `cat ${operator} echo\n echo ok\necho` }).kind).toBe("reject");
  });

  it("does not apply restrictions to explicit unrestricted shell grants", () => {
    const handler = buildCopilotSDKPermissionHandler({ allowedTools: ["shell"] }, () => ({ kind: "approve-once" }));
    expect(handler({ kind: "shell", fullCommandText: "echo $()" }).kind).toBe("approve-once");
  });

  it.each(["echo ok 'unclosed #", 'echo ok "unclosed #', "echo ok ${value:- #", "echo ok $(printf value"])("rejects unclosed contexts instead of approving a partial parse: %s", fullCommandText => {
    expect(splitOnPipelineOperators(fullCommandText)).toEqual([]);
    expect(checkPermission({ kind: "shell", fullCommandText }).kind).toBe("reject");
  });
});
