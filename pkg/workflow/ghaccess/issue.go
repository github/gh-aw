package ghaccess

import (
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var (
	postStepIssueCreateRE = regexp.MustCompile(`(?i)(?:^|[\s|;&])gh\s+(?:(?:-R|--repo)(?:=|\s+)[^\s]+\s+)*issue\s+create\b`)
	postStepIssueAPIRE    = regexp.MustCompile(`(?i)(?:^|[/\s"'=])(?:https://api\.github\.com/)?repos/(?:[^/\s"'?]+/[^/\s"'?]+|\$\{?GITHUB_REPOSITORY\}?)/issues(?:[?"'\s;|&]|$)`)
	postStepAPIPostRE     = regexp.MustCompile(`(?i)(?:^|\s)(?:-X\s*POST\b|--method(?:=|\s+)POST\b|-f(?:\s|=)|-F(?:\s|=)|--(?:raw-)?field(?:\s|=)|--input(?:\s|=))`)
	postStepAPIGetRE      = regexp.MustCompile(`(?i)(?:^|\s)(?:-X\s*GET\b|--method(?:=|\s+)GET\b)`)
	postStepCurlRE        = regexp.MustCompile(`(?i)(?:^|[\s|;&])curl(?:\s|$)`)
	postStepOctokitRE     = regexp.MustCompile(`\b(?:github|octokit)(?:\.rest)?\.issues\.create\s*\(`)
	postStepRequestRE     = regexp.MustCompile(`(?i)\b(?:github|octokit)\.request\s*\(\s*['"\x60]POST\s+/repos/[^/'"\x60]+/[^/'"\x60]+/issues(?:[?#\s'"\x60]|$)`)
)

func postStepIssueAPI(value string) bool {
	value = conditions.ExpressionReferencePattern(false, []string{"github", "repository"}, 2, -1).ReplaceAllString(value, "$GITHUB_REPOSITORY")
	return postStepIssueAPIRE.MatchString(value)
}

// CreatesIssue reports direct issue creation via gh, curl, or Octokit.
func CreatesIssue(script string) bool {
	if postStepOctokitRE.MatchString(script) || postStepRequestRE.MatchString(script) {
		return true
	}
	for _, command := range postStepLogicalCommands(script) {
		if postStepIssueCreateRE.MatchString(command) {
			return true
		}
		for _, match := range ghAPICmdRE.FindAllStringSubmatch(command, -1) {
			args := regexCapture(match, 1)
			if args != "" && postStepIssueAPI(parsePostStepGHAPIEndpoint(args)) &&
				postStepAPIPostRE.MatchString(args) && !postStepAPIGetRE.MatchString(args) {
				return true
			}
		}
		if curlCreatesIssue(command) {
			return true
		}
	}
	return false
}

// postStepLogicalCommands joins shell lines continued with a trailing backslash.
func postStepLogicalCommands(script string) []string {
	var commands []string
	var current strings.Builder
	lines := strings.Split(script, "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, " \t\r")
		continued := strings.HasSuffix(line, `\`) && i < len(lines)-1
		if continued {
			line = strings.TrimSuffix(line, `\`)
		}
		if current.Len() > 0 {
			current.WriteByte(' ')
		}
		current.WriteString(line)
		if !continued {
			commands = appendPostStepShellCommands(commands, current.String())
			current.Reset()
		}
	}
	if current.Len() > 0 {
		commands = appendPostStepShellCommands(commands, current.String())
	}
	return commands
}

func appendPostStepShellCommands(commands []string, line string) []string {
	var command []rune
	inSingle, inDouble, inBacktick := false, false, false
	escaped := false
	for _, char := range line {
		if escaped {
			command = append(command, char)
			escaped = false
			continue
		}
		if char == '\\' && !inSingle {
			command = append(command, char)
			escaped = true
			continue
		}
		switch char {
		case '\'':
			if !inDouble && !inBacktick {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle && !inBacktick {
				inDouble = !inDouble
			}
		case '`':
			if !inSingle && !inDouble {
				inBacktick = !inBacktick
			}
		}
		if !inSingle && !inDouble && !inBacktick {
			if char == ';' || char == '|' || char == '\n' || char == '&' {
				if len(command) > 0 {
					commands = append(commands, string(command))
					command = nil
				}
				continue
			}
		}
		command = append(command, char)
	}
	if len(command) > 0 {
		commands = append(commands, string(command))
	}
	return commands
}

func curlCreatesIssue(command string) bool {
	match := postStepCurlRE.FindStringIndex(command)
	if match == nil {
		return false
	}
	tokens := splitShellTokens(strings.TrimSpace(command[sliceIntAt(match, 1):]))
	method, hasData, useGet, urls := parseCurlRequest(tokens)
	if method == "" {
		if hasData && !useGet {
			method = "POST"
		} else {
			method = "GET"
		}
	}
	return method == "POST" && slices.ContainsFunc(urls, postStepIssueAPI)
}

func parseCurlRequest(tokens []string) (string, bool, bool, []string) {
	method := ""
	hasData, useGet := false, false
	var urls []string
	for i := 0; i < len(tokens); i++ {
		token, ok := shellToken(tokens, i)
		if !ok {
			break
		}
		token = strings.Trim(token, `"'`)
		if token == "" {
			continue
		}
		switch {
		case token == "-X" || token == "--request":
			if value, exists := shellToken(tokens, i+1); exists {
				i++
				method = strings.ToUpper(strings.Trim(value, `"'`))
			}
		case strings.HasPrefix(token, "--request="):
			method = strings.ToUpper(strings.TrimPrefix(token, "--request="))
		case strings.HasPrefix(token, "-X") && len(token) > 2:
			method = strings.ToUpper(strings.TrimPrefix(token, "-X"))
		case token == "-G" || token == "--get":
			useGet = true
		case token == "-d" || token == "--data" || token == "--data-raw" ||
			token == "--data-binary" || token == "--data-urlencode" ||
			token == "-F" || token == "--form" || token == "--json":
			hasData = true
			if value, exists := shellToken(tokens, i+1); exists && !strings.HasPrefix(value, "-") {
				i++
			}
		case strings.HasPrefix(token, "--data=") || strings.HasPrefix(token, "--data-raw=") ||
			strings.HasPrefix(token, "--data-binary=") || strings.HasPrefix(token, "--data-urlencode=") ||
			strings.HasPrefix(token, "--form=") || strings.HasPrefix(token, "--json="):
			hasData = true
		case token == "--url":
			if value, exists := shellToken(tokens, i+1); exists {
				i++
				urls = append(urls, strings.Trim(value, `"'`))
			}
		case strings.HasPrefix(token, "-"):
			if curlOptionConsumesValue(token) {
				if _, exists := shellToken(tokens, i+1); exists {
					i++
				}
			}
		default:
			urls = append(urls, token)
		}
	}
	return method, hasData, useGet, urls
}

func shellToken(tokens []string, index int) (string, bool) {
	if index < 0 || index >= len(tokens) {
		return "", false
	}
	return tokens[index], true
}

func regexCapture(matches []string, index int) string {
	if index < 0 || index >= len(matches) {
		return ""
	}
	return matches[index]
}

func sliceIntAt(values []int, index int) int {
	if index < 0 || index >= len(values) {
		return 0
	}
	return values[index]
}

func parsePostStepGHAPIEndpoint(args string) string {
	tokens := splitShellTokens(strings.TrimSpace(args))
	filtered := make([]string, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		token, ok := shellToken(tokens, i)
		if !ok {
			break
		}
		if token == "--input" {
			i++
			continue
		}
		if strings.HasPrefix(token, "--input=") {
			continue
		}
		filtered = append(filtered, token)
	}
	return parseGHAPIEndpoint(strings.Join(filtered, " "))
}

func curlOptionConsumesValue(option string) bool {
	switch option {
	case "-H", "--header", "-u", "--user", "-o", "--output", "-b", "--cookie",
		"-c", "--cookie-jar", "-A", "--user-agent", "-e", "--referer", "-m",
		"--max-time", "-K", "--config", "-T", "--upload-file":
		return true
	default:
		return false
	}
}
