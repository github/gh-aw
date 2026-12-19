//go:build !integration

package mcpconfig

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPExpressionCompatibilityDiagnostics(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, field, value string
		wantError          bool
		wantWarnings       int
	}{
		{"ordinary expression", "url", "https://example.test/${{ github.ref }}", false, 0},
		{"simple runner", "url", "https://example.test/$PORT", false, 0},
		{"gateway only", "headers", `Bearer \${TOKEN}`, false, 0},
		{"legacy secret", "headers", "Bearer ${{ secrets.TOKEN }}", false, 0},
		{"mixed Actions expressions", "headers", "${{ secrets.TOKEN }}:${{ github.ref }}", false, 0},
		{"legacy and runner", "env", "${{ secrets.TOKEN }}:$GITHUB_RUN_ID", false, 0},
		{"expression and gateway", "headers", `${{ github.ref }}:\${TOKEN}`, true, 0},
		{"runner and gateway", "env", `$GITHUB_RUN_ID:\${TOKEN}`, true, 0},
		{"argument and gateway", "args", `${{ github.ref }}:\${TOKEN}`, true, 0},
		{"mount and gateway", "mounts", `${{ github.workspace }}/\${CACHE}:/cache`, true, 0},
		{"entrypoint argument and gateway", "entrypointArgs", `${{ github.ref }}:\${TOKEN}`, true, 0},
		{"certificate path and runner", "ca-cert-file", "${{ github.workspace }}/$CERT_FILE", true, 0},
		{"certificate path compatibility", "ca-cert-file", "${{ github.workspace }}/cert.pem", false, 0},
		{"potential boundary assembly is dynamic", "args", `$${{ github.ref }}{TOKEN}`, false, 0},
		{"computed default", "env", "${WORKSPACE_FALLBACK:-/tmp}", false, 1},
		{"parameter length", "args", "${#TOKEN}", false, 1},
		{"indirect parameter", "args", "${!TOKEN}", false, 1},
		{"command computation", "url", "https://example.test/$(compute)", false, 1},
		{"arithmetic computation", "entrypointArgs", "$((1+2))", false, 1},
		{"backtick computation", "args", "`compute`", false, 1},
		{"special shell parameter", "args", "$?", false, 1},
		{"escaped command text", "args", `\$(compute)`, false, 0},
		{"escaped backtick text", "args", "\\`compute\\`", false, 0},
		{"escaped default text", "args", `\${TOKEN:-default}`, false, 0},
		{"expression literal is runtime data", "args", "${{ format('$(literal)-{0}', github.ref) }}", false, 0},
		{"no warning for ordinary dollars", "args", "price $USD", false, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var value any = test.value
			switch test.field {
			case "headers", "env":
				value = map[string]any{"VALUE": value}
			case "args", "entrypointArgs", "mounts":
				value = []any{value}
			}
			warnings, err := ExpressionDiagnostics("mcp-servers.example", map[string]any{test.field: value})
			if test.wantError {
				require.ErrorContains(t, err, "cannot mix transported")
				assert.Contains(t, err.Error(), "mcp-servers.example."+test.field)
				assert.NotContains(t, err.Error(), "TOKEN", "diagnostics must not echo credential names or values")
			} else {
				require.NoError(t, err)
			}
			require.Len(t, warnings, test.wantWarnings)
			for _, warning := range warnings {
				assert.Contains(t, warning, "mcp-servers.example."+test.field)
				assert.Contains(t, warning, "setup step")
				assert.NotContains(t, warning, "TOKEN")
				assert.NotContains(t, warning, "WORKSPACE_FALLBACK")
			}
		})
	}
}

func TestMCPCompatibilityDiagnosticsOrderingAndPrivacy(t *testing.T) {
	t.Parallel()
	config := map[string]any{
		"container": "example/mcp:latest",
		"args":      []string{"$(private-argument)"},
		"env":       map[string]string{"Z": "${PRIVATE_Z:-secret-z}", "A": "${PRIVATE_A:-secret-a}"},
	}
	warnings, err := ExpressionDiagnostics("mcp-servers.example", config)
	require.NoError(t, err)
	require.Len(t, warnings, 3)
	assert.Contains(t, warnings[0], ".args[0]:")
	assert.Contains(t, warnings[1], ".env.A:")
	assert.Contains(t, warnings[2], ".env.Z:")
	assert.NotContains(t, strings.Join(warnings, "\n"), "PRIVATE")
	assert.NotContains(t, strings.Join(warnings, "\n"), "secret-")
}

func TestMCPNamedExpressionBindings(t *testing.T) {
	t.Parallel()
	config := &parser.RegistryMCPServerConfig{
		Headers: map[string]string{"Authorization": "Bearer ${{ secrets.TOKEN }}"},
		Env:     map[string]string{"HOST": "${{ env.SERVER }}"},
	}
	header, secrets := ReplaceExpressions(config.Headers["Authorization"], true)
	assert.Equal(t, `Bearer \${TOKEN}`, header)
	assert.Equal(t, map[string]string{"TOKEN": "${{ secrets.TOKEN }}"}, secrets)
	host, env := ReplaceExpressions(config.Env["HOST"], true)
	assert.Equal(t, `\${SERVER}`, host)
	assert.Equal(t, map[string]string{"SERVER": "${{ env.SERVER }}"}, env)
	assert.Equal(t, map[string]string{
		"TOKEN":  "${{ secrets.TOKEN }}",
		"SERVER": "${{ env.SERVER }}",
	}, ExpressionBindings(config))
}

func TestMCPExpressionBindingNormalization(t *testing.T) {
	config := &parser.RegistryMCPServerConfig{
		Headers: map[string]string{"X-Spaced": "${{ github.ref }}", "X-Compact": "${{github.ref}}"},
		Env:     map[string]string{"SPACED": "${{  github.ref  }}", "COMPACT": "${{github.ref}}"},
	}
	placeholder, expected := ReplaceExpressions("${{ github.ref }}", false)
	for range 100 {
		assert.Equal(t, expected, ExpressionBindings(config))
	}
	for _, expression := range []string{"${{github.ref}}", "${{  github.ref  }}", "${{\tgithub.ref\t}}"} {
		actualPlaceholder, actual := ReplaceExpressions(expression, false)
		assert.Equal(t, placeholder, actualPlaceholder)
		assert.Equal(t, expected, actual)
	}
}

func TestMCPExpressionBindingsUseFullDigest(t *testing.T) {
	for _, expression := range []string{"github.ref", "steps.setup.outputs.port", "format('{0}: {1}', github.ref, steps.setup.outputs.port)"} {
		full := "${{ " + expression + " }}"
		placeholder, bindings := ReplaceExpressions(full, false)
		name := fmt.Sprintf("%s%X", ExpressionEnvPrefix, sha256.Sum256([]byte(expression)))
		require.Len(t, bindings, 1)
		assert.Equal(t, full, bindings[name])
		assert.Equal(t, `\${`+name+"}", placeholder)
		assert.Len(t, name, len(ExpressionEnvPrefix)+64)
	}
}
