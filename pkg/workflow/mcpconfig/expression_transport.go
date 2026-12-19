package mcpconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

const ExpressionEnvPrefix = "GH_AW_MCP_EXPR_"

var mcpShellReferencePattern = regexp.MustCompile(`\\?\$(?:\{([A-Za-z_][A-Za-z0-9_]*)\}|([A-Za-z_][A-Za-z0-9_]*))`)

func ShellReferences(value string) []string {
	return mcpShellReferencePattern.FindAllString(value, -1)
}

func CertificatePath(value string) string {
	value = strings.ReplaceAll(value, "${{ github.workspace }}", `\${GITHUB_WORKSPACE}`)
	return strings.ReplaceAll(value, "${{ runner.temp }}", `\${RUNNER_TEMP}`)
}

// Unescaped shell references used to expand in the heredoc. Resolve them from
// the runner environment after JSON parsing instead; escaped gateway references
// remain deferred to the gateway.
func NormalizeShellReferences(value string) string {
	return mcpShellReferencePattern.ReplaceAllStringFunc(value, func(reference string) string {
		if strings.HasPrefix(reference, `\`) {
			if !strings.HasPrefix(reference, `\${`) {
				return reference[1:]
			}
			return reference
		}
		name := strings.Trim(reference[1:], "{}")
		return `\${GH_AW_MCP_ENV_` + name + "}"
	})
}

// MCP expressions are resolved after JSON parsing, not by the expanding shell
// heredoc. This also resolves URL ports before the gateway validates URLs.
func ReplaceExpressions(value string, preserveLegacy bool) (string, map[string]string) {
	bindings := make(map[string]string)
	if preserveLegacy {
		legacy := ReplaceTemplateExpressionsWithEnvVars(value)
		normalized := NormalizeShellReferences(legacy)
		// A gateway reference cannot share a transported value: the runtime
		// rejects references left after substitution to prevent second-pass expansion.
		if !conditions.ExpressionPattern.MatchString(legacy) &&
			!strings.Contains(normalized, `\${GH_AW_MCP_ENV_`) &&
			!strings.Contains(normalized, `\${`+ExpressionEnvPrefix) {
			maps.Copy(bindings, conditions.ExtractSecretsFromValue(value))
			maps.Copy(bindings, conditions.ExtractEnvExpressionsFromValue(value))
			return legacy, bindings
		}
	}
	return conditions.ExpressionPattern.ReplaceAllStringFunc(value, func(full string) string {
		if _, ok := actionslanguageservice.WrappedExpression(full); !ok {
			return full
		}
		content := strings.TrimSpace(full[3 : len(full)-2])
		hash := sha256.Sum256([]byte(content))
		name := ExpressionEnvPrefix + strings.ToUpper(hex.EncodeToString(hash[:]))
		bindings[name] = "${{ " + content + " }}"
		return `\${` + name + "}"
	}), bindings
}

func ExpressionBindings(config *parser.RegistryMCPServerConfig) map[string]string {
	bindings := make(map[string]string)
	values := []string{config.URL, config.Container, config.Entrypoint, config.Command, config.Registry}
	if auth := config.Auth; auth != nil {
		values = append(values, auth.Audience, auth.AzureTenantID, auth.AzureClientID, auth.AzureScope)
	}
	values = append(values, config.Args...)
	values = append(values, config.EntrypointArgs...)
	values = append(values, config.Mounts...)
	values = append(values, config.ProxyArgs...)
	values = append(values, config.Allowed...)
	for _, value := range values {
		_, extracted := ReplaceExpressions(value, false)
		maps.Copy(bindings, extracted)
	}
	for _, values := range []map[string]string{config.Headers, config.Env} {
		for _, value := range values {
			_, extracted := ReplaceExpressions(value, true)
			maps.Copy(bindings, extracted)
		}
	}
	return bindings
}

func ReplaceTemplateExpressionsWithEnvVars(value string) string {
	secrets := conditions.ExtractSecretsFromValue(value)
	value = conditions.ReplaceSecretsWithPrefix(value, secrets, "\\${")
	value = conditions.ReplaceEnvExpressionsWithPrefix(value, "\\${")
	return conditions.ExpressionPattern.ReplaceAllStringFunc(value, func(full string) string {
		expression, ok := actionslanguageservice.WrappedExpression(full)
		if ok {
			if path, ok := actionslanguageservice.Reference(expression); ok && len(path) == 2 && path[0] == "github" && path[1] == "workspace" {
				return "\\${GITHUB_WORKSPACE}"
			}
		}
		return full
	})
}
