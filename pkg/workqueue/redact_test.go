package workqueue

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRedactDiagnosticTextBuiltInPatterns(t *testing.T) {
	samples := map[string]string{
		"classic PAT":            "ghp_" + strings.Repeat("a", 36),
		"server-to-server":       "ghs_" + strings.Repeat("b", 30) + ".x-y_z",
		"OAuth":                  "gho_" + strings.Repeat("c", 36),
		"user-to-server":         "ghu_" + strings.Repeat("d", 36),
		"fine-grained PAT":       "github_pat_" + strings.Repeat("e", 82),
		"refresh":                "ghr_" + strings.Repeat("f", 36),
		"Azure storage key":      "AccountKey=" + strings.Repeat("g", 86) + "==",
		"Azure SAS":              "?sv=2024-01-01&ss=bf&sig=abc%2Bdef",
		"Google API key":         "AIzaSy" + strings.Repeat("h", 33),
		"Google OAuth":           "ya29.abc-def_123",
		"AWS access key":         "AKIA" + strings.Repeat("J", 16),
		"OpenAI":                 "sk-" + strings.Repeat("k", 48),
		"OpenAI project":         "sk-proj-" + strings.Repeat("m", 48),
		"Anthropic":              "sk-ant-api03-" + strings.Repeat("n", 95),
		"Linear":                 "lin_api_" + strings.Repeat("p", 40),
		"Grafana Cloud":          "glc_" + strings.Repeat("q", 20),
		"short GitHub token":     "ghp_short",
		"short server token":     "ghs_x",
		"OpenAI-like diagnostic": "sk-" + strings.Repeat("r", 20),
	}
	for name, secret := range samples {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, "before [REDACTED] after", redactDiagnosticText("before "+secret+" after", nil))
		})
	}
}

func TestRedactDiagnosticTextCredentialContexts(t *testing.T) {
	cases := map[string]string{
		"https://user:pass@github.com/o/r":      "https://[REDACTED]@github.com/o/r",
		"Authorization: Bearer abc.def":         "Authorization: Bearer [REDACTED]",
		"authorization: basic dXNlcjpwYXNz":     "authorization: basic [REDACTED]",
		"sent Bearer opaque-value; then":        "sent Bearer [REDACTED]; then",
		"sent Bearer [REDACTED] already":        "sent Bearer [REDACTED] already",
		"plain text without credentials, 42 ok": "plain text without credentials, 42 ok",
	}
	for input, want := range cases {
		assert.Equal(t, want, redactDiagnosticText(input, nil), input)
	}
}

func TestRedactSecretValuesFromEnvironment(t *testing.T) {
	env := map[string]string{
		"GH_AW_SECRET_NAMES":   "DEPLOY, , MISSING",
		"SECRET_DEPLOY":        " deploy-secret-value ",
		"MY_API_TOKEN":         "token-value-123",
		"DB_PASSWORD":          "hunter22",
		"SHORT_KEY":            "abc",
		"GITHUB_REPOSITORY_ID": "123456789",
	}
	names := []string{"DB_PASSWORD", "GH_AW_SECRET_NAMES", "GITHUB_REPOSITORY_ID", "MY_API_TOKEN", "SECRET_DEPLOY", "SHORT_KEY"}
	secrets := redactSecretValues(func(name string) string { return env[name] }, names)
	assert.ElementsMatch(t, []string{"deploy-secret-value", "token-value-123", "hunter22", " deploy-secret-value "}, secrets)
	assert.Equal(t, "[REDACTED], [REDACTED], [REDACTED], abc, 123456789", redactDiagnosticText("deploy-secret-value, token-value-123, hunter22, abc, 123456789", secrets))
}

func TestRedactAddMaskCommands(t *testing.T) {
	text := "start\n::add-mask::masked%0Atwo\nshows masked and two\nend"
	assert.Equal(t, "start\nshows [REDACTED] and [REDACTED]\nend", redactDiagnosticText(text, nil))
	assert.Equal(t, "start\nshows [redacted] and [redacted]\nend", redactArtifactText(text, "[redacted]"))
}

func TestRedactArtifactTextKeepsDiagnosticOnlyShapes(t *testing.T) {
	assert.Equal(t, "ghp_short Bearer opaque", redactArtifactText("ghp_short Bearer opaque", "[redacted]"))
	assert.Equal(t, "x [redacted] y", redactArtifactText("x ghp_"+strings.Repeat("a", 36)+" y", "[redacted]"))
}
