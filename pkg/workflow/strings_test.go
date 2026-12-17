//go:build !integration

package workflow

import (
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSortStrings(t *testing.T) {
	tests := []struct {
		name     string
		input    []string
		expected []string
	}{
		{
			name:     "already sorted",
			input:    []string{"a", "b", "c"},
			expected: []string{"a", "b", "c"},
		},
		{
			name:     "reverse order",
			input:    []string{"c", "b", "a"},
			expected: []string{"a", "b", "c"},
		},
		{
			name:     "mixed order",
			input:    []string{"github.com", "api.github.com", "raw.githubusercontent.com"},
			expected: []string{"api.github.com", "github.com", "raw.githubusercontent.com"},
		},
		{
			name:     "empty slice",
			input:    []string{},
			expected: []string{},
		},
		{
			name:     "single element",
			input:    []string{"a"},
			expected: []string{"a"},
		},
		{
			name:     "duplicates",
			input:    []string{"b", "a", "b", "c", "a"},
			expected: []string{"a", "a", "b", "b", "c"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Make a copy to avoid modifying the test case
			result := make([]string, len(tt.input))
			copy(result, tt.input)

			sort.Strings(result)

			assert.Equal(t, tt.expected, result, "SortStrings failed for test case: %s", tt.name)
		})
	}
}

func TestSortStrings_NilSlice(t *testing.T) {
	var nilSlice []string

	// Should not panic with nil slice
	sort.Strings(nilSlice)

	assert.Nil(t, nilSlice, "SortStrings should handle nil slice without panic")
}

func TestSortPermissionScopes(t *testing.T) {
	tests := []struct {
		name     string
		input    []PermissionScope
		expected []PermissionScope
	}{
		{
			name:     "already sorted",
			input:    []PermissionScope{"actions", "contents", "issues"},
			expected: []PermissionScope{"actions", "contents", "issues"},
		},
		{
			name:     "reverse order",
			input:    []PermissionScope{"pull-requests", "issues", "contents"},
			expected: []PermissionScope{"contents", "issues", "pull-requests"},
		},
		{
			name:     "mixed order",
			input:    []PermissionScope{"issues", "actions", "pull-requests", "contents"},
			expected: []PermissionScope{"actions", "contents", "issues", "pull-requests"},
		},
		{
			name:     "empty slice",
			input:    []PermissionScope{},
			expected: []PermissionScope{},
		},
		{
			name:     "single element",
			input:    []PermissionScope{"contents"},
			expected: []PermissionScope{"contents"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Make a copy to avoid modifying the test case
			result := make([]PermissionScope, len(tt.input))
			copy(result, tt.input)

			SortPermissionScopes(result)

			assert.Equal(t, tt.expected, result, "SortPermissionScopes failed for test case: %s", tt.name)
		})
	}
}

func TestSortPermissionScopes_NilSlice(t *testing.T) {
	var nilSlice []PermissionScope

	// Should not panic with nil slice
	SortPermissionScopes(nilSlice)

	assert.Nil(t, nilSlice, "SortPermissionScopes should handle nil slice without panic")
}

func TestSanitizeWorkflowName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "lowercase conversion",
			input:    "MyWorkflow",
			expected: "myworkflow",
		},
		{
			name:     "spaces to dashes",
			input:    "My Workflow Name",
			expected: "my-workflow-name",
		},
		{
			name:     "colons to dashes",
			input:    "workflow:test",
			expected: "workflow-test",
		},
		{
			name:     "slashes to dashes",
			input:    "workflow/test",
			expected: "workflow-test",
		},
		{
			name:     "backslashes to dashes",
			input:    "workflow\\test",
			expected: "workflow-test",
		},
		{
			name:     "special characters to dashes",
			input:    "workflow@#$test",
			expected: "workflow-test",
		},
		{
			name:     "preserve dots and underscores",
			input:    "workflow.test_name",
			expected: "workflow.test_name",
		},
		{
			name:     "complex name",
			input:    "My Workflow: Test/Build",
			expected: "my-workflow-test-build",
		},
		{
			name:     "empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "only special characters",
			input:    "@#$%^&*()",
			expected: "-",
		},
		{
			name:     "unicode characters",
			input:    "workflow-αβγ-test",
			expected: "workflow-test",
		},
		{
			name:     "mixed case with numbers",
			input:    "MyWorkflow123Test",
			expected: "myworkflow123test",
		},
		{
			name:     "multiple consecutive spaces",
			input:    "workflow   test",
			expected: "workflow-test",
		},
		{
			name:     "preserve hyphens",
			input:    "my-workflow-name",
			expected: "my-workflow-name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SanitizeWorkflowName(tt.input)
			assert.Equal(t, tt.expected, result, "SanitizeWorkflowName failed for test case: %s", tt.name)
		})
	}
}

func TestEscapeYAMLSingleQuoted(t *testing.T) {
	assert.Equal(t, "owner''s workflow", escapeYAMLSingleQuoted("owner's workflow"))
	assert.Equal(t, "plain", escapeYAMLSingleQuoted("plain"))
}

func TestEscapeActionsSingleQuotedString(t *testing.T) {
	assert.Equal(t, "owner''s workflow", escapeActionsSingleQuotedString("owner's workflow"))
	assert.Equal(t, "plain", escapeActionsSingleQuotedString("plain"))
}

func TestSanitizeName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		opts     *SanitizeOptions
		expected string
	}{
		// Test basic functionality with nil options
		{
			name:     "nil options - simple name",
			input:    "MyWorkflow",
			opts:     nil,
			expected: "myworkflow",
		},
		{
			name:     "nil options - with spaces",
			input:    "My Workflow Name",
			opts:     nil,
			expected: "my-workflow-name",
		},

		// Test with PreserveSpecialChars (SanitizeWorkflowName-like behavior)
		{
			name:  "preserve dots and underscores",
			input: "workflow.test_name",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'.', '_'},
			},
			expected: "workflow.test_name",
		},
		{
			name:  "preserve dots only",
			input: "workflow.test_name",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'.'},
			},
			expected: "workflow.test-name",
		},
		{
			name:  "preserve underscores only",
			input: "workflow.test_name",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'_'},
			},
			expected: "workflow-test_name",
		},
		{
			name:  "complex name with preservation",
			input: "My Workflow: Test/Build",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'.', '_'},
			},
			expected: "my-workflow-test-build",
		},

		// Test TrimHyphens option
		{
			name:  "trim hyphens - leading and trailing",
			input: "---workflow---",
			opts: &SanitizeOptions{
				TrimHyphens: true,
			},
			expected: "workflow",
		},
		{
			name:  "no trim hyphens - leading and trailing consolidated",
			input: "---workflow---",
			opts: &SanitizeOptions{
				TrimHyphens: false,
			},
			expected: "-workflow-", // Multiple hyphens are always consolidated
		},
		{
			name:  "trim hyphens - with special chars at edges",
			input: "@@@workflow###",
			opts: &SanitizeOptions{
				TrimHyphens: true,
			},
			expected: "workflow",
		},

		// Test DefaultValue option
		{
			name:  "empty result with default",
			input: "@@@",
			opts: &SanitizeOptions{
				DefaultValue: "default-name",
			},
			expected: "default-name",
		},
		{
			name:  "empty result without default",
			input: "@@@",
			opts: &SanitizeOptions{
				DefaultValue: "",
			},
			expected: "",
		},
		{
			name:  "empty string with default",
			input: "",
			opts: &SanitizeOptions{
				DefaultValue: "github-agentic-workflow",
			},
			expected: "github-agentic-workflow",
		},

		// Test combined options (SanitizeIdentifier-like behavior)
		{
			name:  "identifier-like: simple name",
			input: "Test Workflow Name",
			opts: &SanitizeOptions{
				TrimHyphens:  true,
				DefaultValue: "github-agentic-workflow",
			},
			expected: "test-workflow-name",
		},
		{
			name:  "identifier-like: with underscores",
			input: "Test_Workflow_Name",
			opts: &SanitizeOptions{
				TrimHyphens:  true,
				DefaultValue: "github-agentic-workflow",
			},
			expected: "test-workflow-name",
		},
		{
			name:  "identifier-like: only special chars",
			input: "@#$%!",
			opts: &SanitizeOptions{
				TrimHyphens:  true,
				DefaultValue: "github-agentic-workflow",
			},
			expected: "github-agentic-workflow",
		},

		// Test edge cases
		{
			name:  "multiple consecutive hyphens",
			input: "test---multiple----hyphens",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'.', '_'},
			},
			expected: "test-multiple-hyphens",
		},
		{
			name:  "unicode characters",
			input: "workflow-αβγ-test",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'.', '_'},
			},
			expected: "workflow-test",
		},
		{
			name:  "common separators replacement",
			input: "path/to\\file:name",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'.', '_'},
			},
			expected: "path-to-file-name",
		},
		{
			name:  "preserve hyphens in input",
			input: "my-workflow-name",
			opts: &SanitizeOptions{
				PreserveSpecialChars: []rune{'.', '_'},
			},
			expected: "my-workflow-name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SanitizeName(tt.input, tt.opts)
			assert.Equal(t, tt.expected, result, "SanitizeName failed for test case: %s", tt.name)
		})
	}
}

func TestSanitizeName_NilOptions(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "nil options - empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "nil options - only hyphens",
			input:    "---",
			expected: "-", // Multiple hyphens consolidated to single hyphen
		},
		{
			name:     "nil options - leading/trailing hyphens",
			input:    "-workflow-",
			expected: "-workflow-", // Preserved with nil opts (TrimHyphens is false)
		},
		{
			name:     "nil options - underscores replaced",
			input:    "test_workflow_name",
			expected: "test-workflow-name", // Underscores replaced when not in PreserveSpecialChars
		},
		{
			name:     "nil options - dots removed",
			input:    "workflow.test.name",
			expected: "workflowtestname", // Dots removed when PreserveSpecialChars is empty
		},
		{
			name:     "nil options - complex name",
			input:    "Test_Workflow.Name@123",
			expected: "test-workflowname123", // Special chars removed when PreserveSpecialChars is empty
		},
		{
			name:     "nil options - multiple special characters",
			input:    "workflow@#$%test",
			expected: "workflowtest", // Special chars removed when PreserveSpecialChars is empty
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SanitizeName(tt.input, nil)
			assert.Equal(t, tt.expected, result, "SanitizeName with nil options failed for test case: %s", tt.name)
		})
	}
}

func TestGenerateHeredocDelimiterFromContent_Stability(t *testing.T) {
	content := `{"key":"value","items":[1,2,3]}`

	// Same name and content must always produce the same delimiter.
	result1 := GenerateHeredocDelimiterFromContent("MCP_CONFIG", content)
	result2 := GenerateHeredocDelimiterFromContent("MCP_CONFIG", content)
	assert.Equal(t, result1, result2, "Same name+content should produce identical delimiters")

	// Format should match GH_AW_<NAME>_<16hex>_EOF.
	pattern := regexp.MustCompile(`^GH_AW_MCP_CONFIG_[0-9a-f]{16}_EOF$`)
	assert.True(t, pattern.MatchString(result1), "Content-based delimiter should match expected format, got %q", result1)
}

func TestGenerateHeredocDelimiterFromContent_KnownChecksum(t *testing.T) {
	result := GenerateHeredocDelimiterFromContent("MCP_CONFIG", `{"key":"value","items":[1,2,3]}`)
	assert.Equal(t, "GH_AW_MCP_CONFIG_1987a252437b4244_EOF", result)
}

func TestGenerateHeredocDelimiterFromContent_ContentSensitive(t *testing.T) {
	// Different content should produce different delimiters.
	delim1 := GenerateHeredocDelimiterFromContent("PROMPT", "hello world")
	delim2 := GenerateHeredocDelimiterFromContent("PROMPT", "hello world!")
	assert.NotEqual(t, delim1, delim2, "Different content should produce different delimiters")
}

func TestGenerateHeredocDelimiterFromContent_DifferentNames(t *testing.T) {
	content := "shared content"

	// Same content, different names → different delimiters.
	promptDelim := GenerateHeredocDelimiterFromContent("PROMPT", content)
	mcpDelim := GenerateHeredocDelimiterFromContent("MCP_CONFIG", content)
	safeDelim := GenerateHeredocDelimiterFromContent("SAFE_OUTPUTS_CONFIG", content)

	assert.NotEqual(t, promptDelim, mcpDelim, "Different names should produce different delimiters")
	assert.NotEqual(t, mcpDelim, safeDelim, "Different names should produce different delimiters")
	assert.NotEqual(t, promptDelim, safeDelim, "Different names should produce different delimiters")

	assert.Contains(t, promptDelim, "GH_AW_PROMPT_", "Delimiter should contain the name")
	assert.Contains(t, mcpDelim, "GH_AW_MCP_CONFIG_", "Delimiter should contain the name")
	assert.Contains(t, safeDelim, "GH_AW_SAFE_OUTPUTS_CONFIG_", "Delimiter should contain the name")
}

func TestGenerateHeredocDelimiterFromContent_EmptyName(t *testing.T) {
	// Empty name should produce GH_AW_<16hex>_EOF (no name segment).
	result := GenerateHeredocDelimiterFromContent("", "some content")
	pattern := regexp.MustCompile(`^GH_AW_[0-9a-f]{16}_EOF$`)
	assert.True(t, pattern.MatchString(result), "Empty-name content delimiter should match GH_AW_<hex>_EOF, got %q", result)
}

func TestGenerateHeredocDelimiterFromContent_EmptyContent(t *testing.T) {
	// Empty content should still produce a valid, stable delimiter.
	result1 := GenerateHeredocDelimiterFromContent("PROMPT", "")
	result2 := GenerateHeredocDelimiterFromContent("PROMPT", "")
	assert.Equal(t, result1, result2, "Empty content should produce a stable delimiter")

	pattern := regexp.MustCompile(`^GH_AW_PROMPT_[0-9a-f]{16}_EOF$`)
	assert.True(t, pattern.MatchString(result1), "Empty-content delimiter should match expected format, got %q", result1)
}

func TestGenerateHeredocDelimiterFromContent_NameCaseNormalized(t *testing.T) {
	// Name should be uppercased, so mixed and upper case produce the same delimiter.
	lower := GenerateHeredocDelimiterFromContent("prompt", "content")
	upper := GenerateHeredocDelimiterFromContent("PROMPT", "content")
	assert.Equal(t, lower, upper, "Name casing should be normalised to uppercase")
}

func TestValidateHeredocContent(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		delimiter string
		wantErr   bool
	}{
		{
			name:      "safe content without delimiter",
			content:   "console.log('hello world');",
			delimiter: "GH_AW_PROMPT_abc123def456789a_EOF",
			wantErr:   false,
		},
		{
			name:      "content containing delimiter",
			content:   "line1\nGH_AW_PROMPT_abc123def456789a_EOF\nline3",
			delimiter: "GH_AW_PROMPT_abc123def456789a_EOF",
			wantErr:   true,
		},
		{
			name:      "delimiter embedded in larger string",
			content:   "echo GH_AW_PROMPT_abc123def456789a_EOF done",
			delimiter: "GH_AW_PROMPT_abc123def456789a_EOF",
			wantErr:   true,
		},
		{
			name:      "empty content",
			content:   "",
			delimiter: "GH_AW_PROMPT_abc123def456789a_EOF",
			wantErr:   false,
		},
		{
			name:      "empty delimiter",
			content:   "some content",
			delimiter: "",
			wantErr:   true,
		},
		{
			name:      "multiline content without delimiter",
			content:   "line1\nline2\nline3",
			delimiter: "GH_AW_MCP_SCRIPTS_JS_TOOL_abc123def456789a_EOF",
			wantErr:   false,
		},
		{
			name:      "delimiter with single quote rejected",
			content:   "safe content",
			delimiter: "GH_AW_PROMPT'_EOF",
			wantErr:   true,
		},
		{
			name:      "delimiter with newline rejected",
			content:   "safe content",
			delimiter: "GH_AW_PROMPT\n_EOF",
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateHeredocContent(tt.content, tt.delimiter)
			if tt.wantErr {
				assert.Error(t, err, "Expected error for test case: %s", tt.name)
			} else {
				assert.NoError(t, err, "Expected no error for test case: %s", tt.name)
			}
		})
	}
}

func TestValidateHeredocDelimiter(t *testing.T) {
	tests := []struct {
		name      string
		delimiter string
		wantErr   bool
	}{
		{
			name:      "valid delimiter",
			delimiter: "GH_AW_PROMPT_abc123def456789a_EOF",
			wantErr:   false,
		},
		{
			name:      "single quote",
			delimiter: "DELIM'QUOTE",
			wantErr:   true,
		},
		{
			name:      "newline",
			delimiter: "DELIM\nNEWLINE",
			wantErr:   true,
		},
		{
			name:      "carriage return",
			delimiter: "DELIM\rCR",
			wantErr:   true,
		},
		{
			name:      "non-printable control char",
			delimiter: "DELIM\x01CTRL",
			wantErr:   true,
		},
		{
			name:      "tab allowed",
			delimiter: "DELIM\tTAB",
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateHeredocDelimiter(tt.delimiter)
			if tt.wantErr {
				assert.Error(t, err, "Expected error for test case: %s", tt.name)
			} else {
				assert.NoError(t, err, "Expected no error for test case: %s", tt.name)
			}
		})
	}
}
