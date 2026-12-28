package workflowyaml

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

const (
	unsafeRunnerTempActionsPath = "${{ runner.temp }}/gh-aw/actions"
	safeActionsDirLine          = "const actionsDir = path.join(process.env.RUNNER_TEMP, 'gh-aw', 'actions');"
)

var (
	githubScriptActionRequirePrefixRE = regexp.MustCompile(`^(\s*)(.*\brequire\()'`)
	shellActionCommandPrefixRE        = regexp.MustCompile(`\b(node|bash|sh) $`)
	shellActionCommandPathRE          = regexp.MustCompile("^/gh-aw/actions/([^ \\t\\r\\n;&|()<>'\"\\\\`]+)")
	blockScalarHeaderRE               = regexp.MustCompile(`^(\s*)(?:-\s+)?(script|run):\s*[|>]`)
	singleLineExecutableRE            = regexp.MustCompile(`^\s*(?:-\s+)?(script|run):\s+`)
)

const githubScriptActionRequirePathPrefix = "${{ runner.temp }}/gh-aw/actions/"

func RewriteShellActionCommands(line string) string {
	var result strings.Builder
	last := 0
	spans, _ := actionslanguageservice.ExtractExpressions(line)
	for _, span := range spans {
		expression, ok := actionslanguageservice.WrappedExpression(line[span.Start:span.End])
		path, reference := actionslanguageservice.Reference(expression)
		if !ok || !reference || len(path) != 2 || !conditions.ReferenceHasPrefix(path, []string{"runner", "temp"}) {
			continue
		}
		command := shellActionCommandPrefixRE.FindStringSubmatchIndex(line[:span.Start])
		action := shellActionCommandPathRE.FindStringSubmatchIndex(line[span.End:])
		if command == nil || action == nil || command[0] < last {
			continue
		}
		result.WriteString(line[last:command[0]])
		result.WriteString(line[command[2]:command[3]])
		result.WriteString(` "${RUNNER_TEMP}/gh-aw/actions/`)
		result.WriteString(line[span.End+action[2] : span.End+action[3]])
		result.WriteByte('"')
		last = span.End + action[1]
	}
	result.WriteString(line[last:])
	return result.String()
}

// SingleQuotedJS renders s as a single-quoted JavaScript string literal for
// embedding in generated workflow scripts. strconv.Quote produces valid
// JavaScript string escaping; only the quote characters need adjusting, since
// JavaScript single-quoted strings escape ' rather than ".
func SingleQuotedJS(s string) string {
	quoted := strconv.Quote(s)
	body := quoted[1 : len(quoted)-1]
	body = strings.ReplaceAll(body, `\"`, `"`)
	body = strings.ReplaceAll(body, `'`, `\'`)
	return "'" + body + "'"
}

// RunnerTempScript resolves compiler module imports before typed script validation.
func RunnerTempScript(script string) string {
	var out strings.Builder
	header := false
	for line := range strings.SplitAfterSeq(script, "\n") {
		if strings.Contains(line, safeActionsDirLine) {
			header = true
		}
		rewritten, changed := rewriteGitHubScriptActionRequire(strings.TrimSuffix(line, "\n"))
		if changed && !header {
			out.WriteString("const path = require('path');\n" + safeActionsDirLine + "\n")
			header = true
		}
		out.WriteString(rewritten)
		if strings.HasSuffix(line, "\n") {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func rewriteGitHubScriptActionRequire(line string) (string, bool) {
	matches := githubScriptActionRequirePrefixRE.FindStringSubmatchIndex(line)
	if matches == nil {
		return line, false
	}

	literalBody, suffix, ok := splitSimpleSingleQuotedJSLiteral(line[matches[1]:])
	if !ok || !strings.HasPrefix(literalBody, githubScriptActionRequirePathPrefix) || !strings.HasPrefix(suffix, ")") {
		return line, false
	}

	actionPath := strings.TrimPrefix(literalBody, githubScriptActionRequirePathPrefix)
	return line[:matches[3]] + line[matches[4]:matches[5]] + "path.join(actionsDir, " + SingleQuotedJS(actionPath) + ")" + suffix, true
}

func splitSimpleSingleQuotedJSLiteral(s string) (string, string, bool) {
	escaped := false
	for i := range len(s) {
		switch {
		case escaped:
			escaped = false
		case s[i] == '\\':
			escaped = true
		case s[i] == '\'':
			body := s[:i]
			if strings.Contains(body, `\`) {
				return "", "", false
			}
			return body, s[i+1:], true
		}
	}
	return "", "", false
}

func ValidateNoRunnerTempInExecutableBodies(yamlContent string) error {
	lines := strings.Split(yamlContent, "\n")
	inExecutableBlock := false
	executableBlockIndent := -1

	for i, line := range lines {
		if inExecutableBlock {
			trimmed := strings.TrimSpace(line)
			currentIndent := LeadingSpaces(line)
			if trimmed != "" && currentIndent <= executableBlockIndent {
				inExecutableBlock = false
				executableBlockIndent = -1
			}
		}

		if matches := blockScalarHeaderRE.FindStringSubmatch(line); matches != nil {
			inExecutableBlock = true
			executableBlockIndent = len(matches[1])
			continue
		}

		if strings.Contains(line, unsafeRunnerTempActionsPath) &&
			(inExecutableBlock || singleLineExecutableRE.MatchString(line)) {
			return fmt.Errorf("generated executable step contains unsafe %s expression on line %d", unsafeRunnerTempActionsPath, i+1)
		}
	}

	return nil
}

func LeadingSpaces(s string) int {
	count := 0
	for _, r := range s {
		if r != ' ' {
			break
		}
		count++
	}
	return count
}
