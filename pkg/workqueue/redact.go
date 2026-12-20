package workqueue

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Secret redaction of rendered Issue text and diagnostics (redact_secrets.cjs as
// redactDiagnosticText and redactArtifactContent use it): built-in credential
// patterns, the diagnostic token and credential-context patterns, configured
// secret values, ::add-mask:: values (and the removal of their command lines).

// redactBuiltInPatterns are the credential formats always redacted.
var redactBuiltInPatterns = []*regexp.Regexp{
	regexp.MustCompile(`ghp_[0-9a-zA-Z]{36}`),
	regexp.MustCompile(`ghs_[0-9A-Za-z._-]{36,}`),
	regexp.MustCompile(`gho_[0-9a-zA-Z]{36}`),
	regexp.MustCompile(`ghu_[0-9a-zA-Z]{36}`),
	regexp.MustCompile(`github_pat_[0-9a-zA-Z_]{82}`),
	regexp.MustCompile(`ghr_[0-9a-zA-Z]{36}`),
	regexp.MustCompile(`AccountKey=[a-zA-Z0-9+/]{86}==`),
	regexp.MustCompile(`\?sv=[0-9-]{1,20}&s[rts]=[\w\-]{1,20}&sig=[A-Za-z0-9%+/=]{1,200}`),
	regexp.MustCompile(`AIzaSy[0-9A-Za-z_-]{33}`),
	regexp.MustCompile(`ya29\.[0-9A-Za-z_-]{1,800}`),
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`sk-[a-zA-Z0-9]{48}`),
	regexp.MustCompile(`sk-proj-[a-zA-Z0-9]{48,64}`),
	regexp.MustCompile(`sk-ant-api03-[a-zA-Z0-9_-]{95}`),
	regexp.MustCompile(`lin_api_[0-9A-Za-z]{40}`),
	regexp.MustCompile(`glc_[0-9A-Za-z+/=_-]{20,}`),
}

// redactDiagnosticTokens are token prefixes redacted at any length in diagnostics.
var redactDiagnosticTokens = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ghs_[A-Za-z0-9._-]+`),
	regexp.MustCompile(`(?i)\b(?:gh[pour]_|github_pat_)[A-Za-z0-9._-]+\b`),
	regexp.MustCompile(`(?i)\bsk-(?:proj-|ant-api03-)?[A-Za-z0-9_-]{20,}\b`),
}

// redactDiagnosticContexts redact their second group: URL userinfo and
// Authorization/Bearer credentials.
var redactDiagnosticContexts = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(https?://)([^/\s@?#"'{}\[\],]+)@`),
	regexp.MustCompile(`(?i)(authorization:\s*(?:bearer|basic)\s+)([^\s,;"'{}\[\]]+)`),
	regexp.MustCompile(`(?i)(\bBearer\s+)([^\s,;"'{}\[\]]+)`),
}

// redactEnvSecretName selects environment variables whose values are secrets.
var redactEnvSecretName = regexp.MustCompile(`(?i)(?:TOKEN|KEY|SECRET|PASSWORD|CREDENTIAL|PWD)`)

var redactAddMaskCommand = regexp.MustCompile(`::add-mask::(.*?)\r?$`)

var redactLineBreaks = regexp.MustCompile(`\r\n|\r|\n`)

// redactionMarkers are credential-context values that are already redacted.
var redactionMarkers = []string{"[REDACTED]", "***", "***REDACTED***"}

// redactMinimumSecret is the shortest configured secret value redacted.
const redactMinimumSecret = 6

// redactSecretValues are the configured secret values of an environment: the
// SECRET_<name> values of GH_AW_SECRET_NAMES and every value (of at least six
// characters) of a variable whose name marks a credential.
func redactSecretValues(getenv func(string) string, environ []string) []string {
	values := []string{}
	add := func(value string) {
		if len(value) >= redactMinimumSecret && !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	for name := range strings.SplitSeq(getenv("GH_AW_SECRET_NAMES"), ",") {
		if name = strings.TrimSpace(name); name != "" {
			add(strings.TrimSpace(getenv("SECRET_" + name)))
		}
	}
	for _, name := range environ {
		if name != "GH_AW_SECRET_NAMES" && redactEnvSecretName.MatchString(name) {
			add(getenv(name))
		}
	}
	return values
}

// redactMatch is one span to replace.
type redactMatch struct {
	start, end  int
	value       string
	replacement *string
}

// redactSecrets replaces every credential in content with replacement and removes
// ::add-mask:: command lines. diagnostic adds the diagnostic token and context
// patterns.
func redactSecrets(content string, secrets []string, replacement string, diagnostic bool) string {
	if content == "" {
		return content
	}
	masks := append(slices.Clone(secrets), redactAddMaskValues(content)...)
	values := []string{}
	add := func(value string) {
		if value != "" && !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	for _, pattern := range redactBuiltInPatterns {
		for _, match := range pattern.FindAllString(content, -1) {
			add(match)
		}
	}
	for _, mask := range masks {
		add(mask)
		if encoded, err := json.Marshal(mask); err == nil {
			add(string(encoded[1 : len(encoded)-1]))
		}
	}
	slices.SortStableFunc(values, func(a, b string) int { return len(b) - len(a) })
	matches := []redactMatch{}
	for _, value := range values {
		for offset := 0; ; {
			index := strings.Index(content[offset:], value)
			if index < 0 {
				break
			}
			start := offset + index
			matches = append(matches, redactMatch{start: start, end: start + len(value), value: value})
			offset = start + 1
		}
	}
	if diagnostic {
		marker := replacement
		for _, pattern := range redactDiagnosticTokens {
			for _, span := range pattern.FindAllStringIndex(content, -1) {
				matches = append(matches, redactMatch{start: span[0], end: span[1], value: content[span[0]:span[1]], replacement: &marker})
			}
		}
		for _, pattern := range redactDiagnosticContexts {
			for _, span := range pattern.FindAllStringSubmatchIndex(content, -1) {
				value := content[span[4]:span[5]]
				if slices.Contains(redactionMarkers, value) {
					continue
				}
				matches = append(matches, redactMatch{start: span[4], end: span[5], value: value, replacement: &marker})
			}
		}
	}
	empty := ""
	for offset := 0; offset < len(content); {
		lineEnd := strings.IndexAny(content[offset:], "\r\n")
		if lineEnd < 0 {
			lineEnd = len(content)
		} else {
			lineEnd += offset
		}
		end := lineEnd
		if strings.HasPrefix(content[end:], "\r\n") {
			end += 2
		} else if end < len(content) {
			end++
		}
		if redactAddMaskCommand.MatchString(content[offset:lineEnd]) {
			matches = append(matches, redactMatch{start: offset, end: end, value: content[offset:end], replacement: &empty})
		}
		offset = end
	}
	slices.SortStableFunc(matches, func(a, b redactMatch) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return b.end - a.end
	})
	var out strings.Builder
	cursor := 0
	for index := 0; index < len(matches); {
		group := matches[index]
		for index++; index < len(matches) && matches[index].start < group.end; index++ {
			next := matches[index]
			group.end = max(group.end, next.end)
			if len(next.value) > len(group.value) {
				group.value, group.replacement = next.value, next.replacement
			} else if next.replacement != nil && len(next.value) == len(group.value) {
				group.replacement = next.replacement
			}
		}
		out.WriteString(content[cursor:group.start])
		if group.replacement != nil {
			out.WriteString(*group.replacement)
		} else {
			out.WriteString(replacement)
		}
		cursor = group.end
	}
	out.WriteString(content[cursor:])
	lines := strings.Split(out.String(), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !redactAddMaskCommand.MatchString(line) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// redactAddMaskValues are the values ::add-mask:: commands in content register,
// each line verbatim and trimmed.
func redactAddMaskValues(content string) []string {
	values := []string{}
	for line := range strings.SplitSeq(content, "\n") {
		match := redactAddMaskCommand.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		decoded := strings.NewReplacer("%0D", "\r", "%0d", "\r", "%0A", "\n", "%0a", "\n", "%25", "%").Replace(match[1])
		for _, candidate := range redactLineBreaks.Split(decoded, -1) {
			if protocol.IsBlank(candidate) {
				continue
			}
			for _, value := range []string{candidate, strings.TrimFunc(candidate, protocol.IsSpace)} {
				if !slices.Contains(values, value) {
					values = append(values, value)
				}
			}
		}
	}
	return values
}

// redactDiagnosticText replaces credentials in published text with [REDACTED].
func redactDiagnosticText(text string, secrets []string) string {
	return redactSecrets(text, secrets, "[REDACTED]", true)
}

// redactArtifactText replaces built-in credential formats and ::add-mask:: values
// with replacement (redactArtifactContent with decoded text).
func redactArtifactText(text, replacement string) string {
	return redactSecrets(text, nil, replacement, false)
}
