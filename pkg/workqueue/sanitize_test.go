package workqueue

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSanitizeTextNeutralizesUntrustedMarkup(t *testing.T) {
	input := "ping @octocat <b>x</b> fixes #12 http://evil.example/a https://github.com/o/r {{x}}"
	want := "ping `@octocat` (b)x(/b) `fixes #12` (redacted) https://github.com/o/r \\{\\{x}}"
	assert.Equal(t, want, SanitizeText(input, SanitizeOptions{WrapMentions: true, AllowedDomains: defaultAllowedDomains}))
}

func TestSanitizeTextStages(t *testing.T) {
	cases := []struct {
		name, input, want string
		wrap              bool
	}{
		{name: "invalid UTF-8", input: "a\xffb", want: "a\uFFFDb"},
		{name: "NFKC", input: "ﬁle", want: "file"},
		{name: "line endings", input: "x\r\ny\rz", want: "x\ny\nz"},
		{name: "ANSI CSI", input: "\x1b[31mred\x1b[0m", want: "red"},
		{name: "C0 controls and DEL", input: "a\x00b\x07c\td\ne\x7f", want: "abc\td\ne"},
		{name: "invisible characters", input: "soft\u00adhy\u200bph\ufeffen", want: "softhyphen"},
		{name: "bidi controls", input: "bi\u202edi\u2066", want: "bidi"},
		{name: "tag characters", input: "tag\U000E0041s", want: "tags"},
		{name: "HTML comment", input: "a <!-- hidden --> b", want: "a  b"},
		{name: "unterminated HTML comment", input: "a <!-- open", want: "a"},
		{name: "angle brackets", input: "<b>x</b>", want: "(b)x(/b)"},
		{name: "plain HTTP URL", input: "http://evil.example/a", want: "(redacted)"},
		{name: "allowed HTTPS URL", input: "https://github.com/o/r", want: "https://github.com/o/r"},
		{name: "allowed subdomain", input: "https://docs.github.com/x", want: "https://docs.github.com/x"},
		{name: "other HTTPS host", input: "https://evil.example/x", want: "(redacted)"},
		{name: "URL credentials", input: "https://u:p@github.com/x", want: "(redacted)"},
		{name: "javascript scheme", input: "see javascript:alert(1) now", want: "see (redacted)) now"},
		{name: "data scheme", input: "data:text/html,x", want: "(redacted)"},
		{name: "vbscript scheme", input: "(vbscript:x)", want: "((redacted))"},
		{name: "closing references", input: "Fixes #12 and resolved #3", want: "`Fixes #12` and `resolved #3`"},
		{name: "template delimiters", input: "{{x}} ${y} {# c {% d", want: `\{\{x}} \$\{y} \{\# c \{\% d`},
		{name: "mentions kept", input: "@octocat and @org/team-a", want: "@octocat and @org/team-a"},
		{name: "mentions wrapped", input: "@octocat and @org/team-a", want: "`@octocat` and `@org/team-a`", wrap: true},
		{name: "email is not a mention", input: "a@b.com", want: "a@b.com", wrap: true},
		{name: "code mention", input: "`@quoted`", want: "`@quoted`", wrap: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, SanitizeText(tc.input, SanitizeOptions{WrapMentions: tc.wrap, AllowedDomains: defaultAllowedDomains}))
		})
	}
}

func TestSanitizeTextTruncatesThenTrims(t *testing.T) {
	assert.Equal(t, "a\n[Content truncated due to length]", SanitizeText("  abcdef  ", SanitizeOptions{MaxLength: 3, AllowedDomains: defaultAllowedDomains}))
	assert.Equal(t, "ab😀", SanitizeText("ab😀", SanitizeOptions{MaxLength: 3, AllowedDomains: defaultAllowedDomains}))
}

func TestDefaultAllowedDomainsFromEnvironment(t *testing.T) {
	env := map[string]string{"GH_AW_ALLOWED_DOMAINS": " Example.org ,,internal.test", "GITHUB_SERVER_URL": "https://ghe.example.com", "GITHUB_API_URL": "https://api.ghe.example.com"}
	domains := DefaultAllowedDomains(func(name string) string { return env[name] })
	assert.Equal(t, []string{"example.org", "internal.test", "ghe.example.com", "api.ghe.example.com"}, domains)
	assert.Equal(t, "https://docs.example.org/a (redacted)", SanitizeText("https://docs.example.org/a https://github.com/o", SanitizeOptions{AllowedDomains: domains}))
}
