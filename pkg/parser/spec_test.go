//go:build !integration

package parser_test

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/validationerror"
)

// SPEC_MISMATCH: The README Resolve imports example references
// FrontmatterResult.FrontmatterYAML, which is absent from the exported type
// declaration; that example cannot compile as written.

// TestSpec_PublicAPI_ExtractFrontmatterFromContent validates the documented
// behavior of ExtractFrontmatterFromContent as described in the package README.md.
//
// Specification: Extracts YAML frontmatter between --- delimiters from markdown.
// The markdown body that follows the frontmatter serves as the AI agent's prompt text.
func TestSpec_PublicAPI_ExtractFrontmatterFromContent(t *testing.T) {
	t.Run("extracts YAML frontmatter between --- delimiters", func(t *testing.T) {
		content := "---\non: push\n---\n# My Workflow\nSome prompt text."
		result, err := parser.ExtractFrontmatterFromContent(content)
		require.NoError(t, err,
			"parser.ExtractFrontmatterFromContent should not error on valid frontmatter")
		require.NotNil(t, result,
			"parser.ExtractFrontmatterFromContent should return non-nil result")
		assert.NotNil(t, result.Frontmatter["on"],
			"result.Frontmatter should contain the 'on' key from YAML")
	})

	t.Run("markdown body follows frontmatter block", func(t *testing.T) {
		content := "---\non: push\n---\n# My Workflow\nPrompt text here."
		result, err := parser.ExtractFrontmatterFromContent(content)
		require.NoError(t, err,
			"parser.ExtractFrontmatterFromContent should not error on valid content")
		assert.Contains(t, result.Markdown, "Prompt text here",
			"result.Markdown should contain the body text after frontmatter")
	})

}

// TestSpec_PublicAPI_ExtractMarkdownSection validates the documented behavior
// of ExtractMarkdownSection as described in the package README.md.
//
// Specification: Extracts a named ## section from markdown.
func TestSpec_PublicAPI_ExtractMarkdownSection(t *testing.T) {
	t.Run("extracts the named section content", func(t *testing.T) {
		content := "# Title\n\n## Tools\n\nSome tool config.\n\n## Other\n\nOther stuff."
		section, err := parser.ExtractMarkdownSection(content, "Tools")
		require.NoError(t, err,
			"parser.ExtractMarkdownSection should not error when section exists")
		assert.Contains(t, section, "Some tool config",
			"extracted section should contain the body following the matched heading")
	})

	t.Run("stops at next same-or-higher level heading", func(t *testing.T) {
		content := "## Tools\n\nTool A.\n\n## Engine\n\nEngine X."
		section, err := parser.ExtractMarkdownSection(content, "Tools")
		require.NoError(t, err,
			"parser.ExtractMarkdownSection should not error when section exists")
		assert.Contains(t, section, "Tool A",
			"extracted section should contain text from inside the matched section")
		assert.NotContains(t, section, "Engine X",
			"extracted section should not bleed into the next ## section")
	})
}

// SPEC_AMBIGUITY: IsWorkflowSpec path grammar is not defined in README.

// TestSpec_InlineSubAgents_GetEngineSubAgentExt validates the documented
// behavior of GetEngineSubAgentExt as described in the package README.md.
//
// Specification: Returns the file extension for sub-agent files for a given
// engine (.md for claude/codex/gemini, .agent.md otherwise).
func TestSpec_InlineSubAgents_GetEngineSubAgentExt(t *testing.T) {
	tests := []struct {
		name     string
		engineID string
		expected string
	}{
		{
			name:     "claude engine uses .md",
			engineID: "claude",
			expected: ".md",
		},
		{
			name:     "codex engine uses .md",
			engineID: "codex",
			expected: ".md",
		},
		{
			name:     "gemini engine uses .md",
			engineID: "gemini",
			expected: ".md",
		},
		{
			name:     "unknown engine uses .agent.md",
			engineID: "copilot",
			expected: ".agent.md",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.GetEngineSubAgentExt(tt.engineID)
			assert.Equal(t, tt.expected, result,
				"parser.GetEngineSubAgentExt(%q) should return documented sub-agent file extension", tt.engineID)
		})
	}
}

// TestSpec_PublicAPI_ExtractMarkdownContent validates the documented behavior
// of ExtractMarkdownContent as described in the package README.md.
//
// Specification: Returns the markdown body (everything after frontmatter).
func TestSpec_PublicAPI_ExtractMarkdownContent(t *testing.T) {
	t.Run("returns body after frontmatter block", func(t *testing.T) {
		content := "---\non: push\n---\n# Agent Prompt\nDo the thing."
		body, err := parser.ExtractMarkdownContent(content)
		require.NoError(t, err,
			"parser.ExtractMarkdownContent should not error on valid content")
		assert.Contains(t, body, "Do the thing",
			"parser.ExtractMarkdownContent should return text after the frontmatter block")
	})

}

// TestSpec_ScheduleDetection_IsCronExpression validates the documented behavior
// of IsCronExpression as described in the package README.md.
//
// Specification: Detects whether a string is already a cron expression.
func TestSpec_ScheduleDetection_IsCronExpression(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "standard 5-field cron returns true",
			input:    "0 9 * * *",
			expected: true,
		},
		{
			name:     "every-5-minutes cron returns true",
			input:    "*/5 * * * *",
			expected: true,
		},
		{
			name:     "natural language schedule returns false",
			input:    "every day at 9am",
			expected: false,
		},
		{
			name:     "empty string returns false",
			input:    "",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.IsCronExpression(tt.input)
			assert.Equal(t, tt.expected, result,
				"parser.IsCronExpression(%q) should detect cron format correctly", tt.input)
		})
	}
}

// TestSpec_ScheduleDetection_IsDailyCron validates the documented behavior of
// IsDailyCron as described in the package README.md.
//
// Specification: Detects whether a cron expression runs daily.
func TestSpec_ScheduleDetection_IsDailyCron(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "daily cron at 9am returns true",
			input:    "0 9 * * *",
			expected: true,
		},
		{
			name:     "weekly cron returns false",
			input:    "0 9 * * 1",
			expected: false,
		},
		{
			name:     "hourly cron returns false",
			input:    "0 * * * *",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.IsDailyCron(tt.input)
			assert.Equal(t, tt.expected, result,
				"parser.IsDailyCron(%q) should detect daily cron correctly", tt.input)
		})
	}
}

// TestSpec_ScheduleDetection_IsHourlyCron validates the documented behavior of
// IsHourlyCron as described in the package README.md.
//
// Specification: Detects whether a cron expression runs hourly.
func TestSpec_ScheduleDetection_IsHourlyCron(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			// A one-hour interval is an hourly cron expression.
			name:     "hourly cron with interval pattern returns true",
			input:    "0 */1 * * *",
			expected: true,
		},
		{
			name:     "daily cron returns false",
			input:    "0 9 * * *",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.IsHourlyCron(tt.input)
			assert.Equal(t, tt.expected, result,
				"parser.IsHourlyCron(%q) should detect hourly cron correctly", tt.input)
		})
	}
}

// TestSpec_ScheduleDetection_IsWeeklyCron validates the documented behavior of
// IsWeeklyCron as described in the package README.md.
//
// Specification: Detects whether a cron expression runs weekly.
func TestSpec_ScheduleDetection_IsWeeklyCron(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "weekly on Monday returns true",
			input:    "0 9 * * 1",
			expected: true,
		},
		{
			name:     "daily cron returns false",
			input:    "0 9 * * *",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.IsWeeklyCron(tt.input)
			assert.Equal(t, tt.expected, result,
				"parser.IsWeeklyCron(%q) should detect weekly cron correctly", tt.input)
		})
	}
}

// TestSpec_PublicAPI_IsValidGitHubIdentifier validates the documented behavior
// of IsValidGitHubIdentifier as described in the package README.md.
//
// Specification: Validates a GitHub username/org identifier.
func TestSpec_PublicAPI_IsValidGitHubIdentifier(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "simple lowercase name is valid",
			input:    "myrepo",
			expected: true,
		},
		{
			name:     "name with hyphens is valid",
			input:    "my-repo",
			expected: true,
		},
		{
			name:     "name with digits is valid",
			input:    "repo123",
			expected: true,
		},
		{
			name:     "empty string is invalid",
			input:    "",
			expected: false,
		},
		{
			name:     "name with slash is invalid",
			input:    "owner/repo",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.IsValidGitHubIdentifier(tt.input)
			assert.Equal(t, tt.expected, result,
				"parser.IsValidGitHubIdentifier(%q) should match documented behavior", tt.input)
		})
	}
}

// SPEC_AMBIGUITY: README does not define identifier or repository length limits.

// TestSpec_PublicAPI_IsMCPType validates the documented behavior of IsMCPType
// as described in the package README.md.
//
// Specification: Validates an MCP transport type string.
// ValidMCPTypes contains "stdio", "http", "local".
func TestSpec_PublicAPI_IsMCPType(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "stdio is a valid MCP type",
			input:    "stdio",
			expected: true,
		},
		{
			name:     "http is a valid MCP type",
			input:    "http",
			expected: true,
		},
		{
			name:     "local is a valid MCP type",
			input:    "local",
			expected: true,
		},
		{
			name:     "unknown type is invalid",
			input:    "grpc",
			expected: false,
		},
		{
			name:     "empty string is invalid",
			input:    "",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.IsMCPType(tt.input)
			assert.Equal(t, tt.expected, result,
				"parser.IsMCPType(%q) should validate against documented MCP transport types", tt.input)
		})
	}
}

// TestSpec_Constants_ValidMCPTypes validates the documented ValidMCPTypes
// variable values as described in the package README.md.
//
// Specification: ValidMCPTypes contains "stdio", "http", "local".
func TestSpec_Constants_ValidMCPTypes(t *testing.T) {
	assert.Contains(t, parser.ValidMCPTypes, "stdio",
		"parser.ValidMCPTypes should contain 'stdio' per specification")
	assert.Contains(t, parser.ValidMCPTypes, "http",
		"parser.ValidMCPTypes should contain 'http' per specification")
	assert.Contains(t, parser.ValidMCPTypes, "local",
		"parser.ValidMCPTypes should contain 'local' per specification")
	assert.Len(t, parser.ValidMCPTypes, 3,
		"parser.ValidMCPTypes should contain exactly the 3 documented types")
}

// TestSpec_PublicAPI_ParseImportDirective validates the documented behavior of
// ParseImportDirective as described in the package README.md.
//
// Specification: Parses a single @import or @include line.
func TestSpec_PublicAPI_ParseImportDirective(t *testing.T) {
	t.Run("@import directive is parsed correctly", func(t *testing.T) {
		line := "@import shared/base.md"
		result := parser.ParseImportDirective(line)
		require.NotNil(t, result,
			"parser.ParseImportDirective should return non-nil for valid @import line")
		assert.Equal(t, "shared/base.md", result.Path,
			"parser.ParseImportDirective should extract the path from @import directive")
	})

	t.Run("@include directive is parsed correctly", func(t *testing.T) {
		line := "@include shared/tools.md"
		result := parser.ParseImportDirective(line)
		require.NotNil(t, result,
			"parser.ParseImportDirective should return non-nil for valid @include line")
		assert.Equal(t, "shared/tools.md", result.Path,
			"parser.ParseImportDirective should extract the path from @include directive")
	})

	t.Run("non-directive line returns nil", func(t *testing.T) {
		line := "# Just a heading"
		result := parser.ParseImportDirective(line)
		assert.Nil(t, result,
			"parser.ParseImportDirective should return nil for non-directive lines")
	})
}

// TestSpec_PublicAPI_NewImportCache validates the documented behavior of
// NewImportCache as described in the package README.md.
//
// Specification: Creates a new import cache rooted at the repository.
// ImportCache is designed for use within a single goroutine per compilation run.
func TestSpec_PublicAPI_NewImportCache(t *testing.T) {
	t.Run("creates non-nil cache for given repo root", func(t *testing.T) {
		cache := parser.NewImportCache("/path/to/repo")
		assert.NotNil(t, cache,
			"parser.NewImportCache should return a non-nil ImportCache")
	})

	t.Run("creates separate cache instances", func(t *testing.T) {
		cache1 := parser.NewImportCache("/repo/a")
		cache2 := parser.NewImportCache("/repo/b")
		assert.NotSame(t, cache1, cache2,
			"parser.NewImportCache should create separate cache instances for concurrent compilations")
	})
}

// TestSpec_PublicAPI_ParseSchedule validates the documented behavior of ParseSchedule
// as described in the package README.md.
//
// Specification: Parses natural-language or cron schedule to a cron expression.
// Example: parser.ParseSchedule("every day at 9am") → cron = "0 9 * * *"
func TestSpec_PublicAPI_ParseSchedule(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		expectedCron string
		wantErr      bool
	}{
		{
			name:         "documented example: every day at 9am",
			input:        "every day at 9am",
			expectedCron: "0 9 * * *",
		},
		{
			name:         "already a cron expression is returned as-is",
			input:        "0 9 * * *",
			expectedCron: "0 9 * * *",
		},
		{
			name:    "empty input returns error",
			input:   "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cron, _, err := parser.ParseSchedule(tt.input)
			if tt.wantErr {
				assert.Error(t, err, "parser.ParseSchedule(%q) should return error", tt.input)
				return
			}
			require.NoError(t, err, "parser.ParseSchedule(%q) unexpected error", tt.input)
			assert.Equal(t, tt.expectedCron, cron,
				"parser.ParseSchedule(%q) should return documented cron expression", tt.input)
		})
	}
}

// TestSpec_ScheduleDetection_IsFuzzyCron validates the documented behavior of
// IsFuzzyCron as described in the package README.md.
//
// Specification: Detects whether a cron is a fuzzy wildcard.
func TestSpec_ScheduleDetection_IsFuzzyCron(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{
			name:     "FUZZY-prefixed value returns true",
			input:    "FUZZY:daily",
			expected: true,
		},
		{
			name:     "standard cron expression returns false",
			input:    "0 9 * * *",
			expected: false,
		},
		{
			name:     "empty string returns false",
			input:    "",
			expected: false,
		},
		{
			name:     "natural language schedule returns false",
			input:    "every day at 9am",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parser.IsFuzzyCron(tt.input)
			assert.Equal(t, tt.expected, result,
				"parser.IsFuzzyCron(%q) should detect fuzzy wildcard correctly", tt.input)
		})
	}
}

// TestSpec_PublicAPI_ExtractWorkflowNameFromMarkdownBody validates the documented
// behavior of ExtractWorkflowNameFromMarkdownBody as described in the package README.md.
//
// Specification: Derives the workflow name from the first # heading in the markdown body.
func TestSpec_PublicAPI_ExtractWorkflowNameFromMarkdownBody(t *testing.T) {
	t.Run("extracts name from first H1 heading", func(t *testing.T) {
		body := "# My Workflow\n\nSome prompt text."
		name, err := parser.ExtractWorkflowNameFromMarkdownBody(body, "my-workflow.md")
		require.NoError(t, err,
			"parser.ExtractWorkflowNameFromMarkdownBody should not error on content with H1")
		assert.NotEmpty(t, name,
			"parser.ExtractWorkflowNameFromMarkdownBody should return a non-empty name from H1 heading")
	})

}

// TestSpec_PublicAPI_NewFormattedParserError validates the documented behavior of
// NewFormattedParserError as described in the package README.md.
//
// Specification: Creates a pre-formatted parser error.
func TestSpec_PublicAPI_NewFormattedParserError(t *testing.T) {
	t.Run("returns non-nil FormattedParserError implementing error", func(t *testing.T) {
		msg := "error: bad import at line 5"
		err := parser.NewFormattedParserError(msg)
		require.NotNil(t, err, "parser.NewFormattedParserError should return a non-nil error")
		var _ error = err
		assert.Equal(t, msg, err.Error(),
			"parser.NewFormattedParserError.Error() should return the formatted message")
	})

	t.Run("empty message is preserved", func(t *testing.T) {
		err := parser.NewFormattedParserError("")
		require.NotNil(t, err, "parser.NewFormattedParserError should return non-nil for empty message")
		assert.Empty(t, err.Error(),
			"parser.NewFormattedParserError should preserve empty message")
	})
}

// TestSpec_PublicAPI_EnsureToolsSection validates the documented behavior of
// EnsureToolsSection as described in the package README.md.
//
// Specification: Ensures `tools` exists and is a map in frontmatter.
func TestSpec_PublicAPI_EnsureToolsSection(t *testing.T) {
	t.Run("creates tools map when absent from frontmatter", func(t *testing.T) {
		fm := map[string]any{}
		tools := parser.EnsureToolsSection(fm)
		require.NotNil(t, tools,
			"parser.EnsureToolsSection should return a non-nil tools map")
		_, ok := fm["tools"]
		assert.True(t, ok, "parser.EnsureToolsSection should set 'tools' key in frontmatter")
	})

	t.Run("returns existing tools map when already present", func(t *testing.T) {
		existing := map[string]any{"gh": map[string]any{}}
		fm := map[string]any{"tools": existing}
		tools := parser.EnsureToolsSection(fm)
		require.NotNil(t, tools,
			"parser.EnsureToolsSection should return the existing tools map")
		assert.Equal(t, existing, tools,
			"parser.EnsureToolsSection should return the same map that was already present")
	})
}

// TestSpec_VirtualFilesystem_RegisterBuiltinVirtualFile validates the documented
// behavior of RegisterBuiltinVirtualFile and BuiltinVirtualFileExists as described
// in the package README.md.
//
// Specification:
//   - RegisterBuiltinVirtualFile registers embedded virtual file content under an @builtin: path.
//   - BuiltinVirtualFileExists returns whether a built-in virtual file path has been registered.
func TestSpec_VirtualFilesystem_RegisterBuiltinVirtualFile(t *testing.T) {
	t.Run("registered path is detectable via parser.BuiltinVirtualFileExists", func(t *testing.T) {
		path := "@builtin:spec-test-" + t.Name()
		content := []byte("spec test content")

		before := parser.BuiltinVirtualFileExists(path)
		assert.False(t, before,
			"parser.BuiltinVirtualFileExists should return false before registration")

		parser.RegisterBuiltinVirtualFile(path, content)

		after := parser.BuiltinVirtualFileExists(path)
		assert.True(t, after,
			"parser.BuiltinVirtualFileExists should return true after parser.RegisterBuiltinVirtualFile")
	})

	t.Run("unregistered path returns false", func(t *testing.T) {
		path := "@builtin:spec-test-never-registered-" + t.Name()
		assert.False(t, parser.BuiltinVirtualFileExists(path),
			"parser.BuiltinVirtualFileExists should return false for paths that were never registered")
	})

}

// TestSpec_PublicAPI_FindClosestMatches derives from Schema Validation:
// close candidates provide typo suggestions.
func TestSpec_PublicAPI_FindClosestMatches(t *testing.T) {
	tests := []struct {
		name      string
		target    string
		candidate string
	}{
		{name: "transposed field name", target: "naem", candidate: "name"},
		{name: "missing trigger letter", target: "pus", candidate: "push"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			matches := parser.FindClosestMatches(tt.target, []string{tt.candidate}, 3)
			assert.Contains(t, matches, tt.candidate, "a close candidate should provide a suggestion for a typo")
		})
	}
}

// SPEC_AMBIGUITY: README does not define exact-match behavior, typo-distance
// thresholds, or ordering for FindClosestMatches.

// TestSpec_PublicAPI_IsSimpleSecretExpression validates the README contract
// that only a direct secrets reference is considered a simple expression.
func TestSpec_PublicAPI_IsSimpleSecretExpression(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{name: "direct secret reference", input: "${{ secrets.API_TOKEN }}", expected: true},
		{name: "reference with an additional operator", input: "${{ secrets.API_TOKEN || 'fallback' }}", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, parser.IsSimpleSecretExpression(tt.input),
				"parser.IsSimpleSecretExpression(%q) should enforce the documented direct-reference contract", tt.input)
		})
	}
}

// TestSpec_Constants_ParserValues validates the constant values documented in
// the package README.md.
func TestSpec_Constants_ParserValues(t *testing.T) {
	assert.Equal(t, "@builtin:", parser.BuiltinPathPrefix,
		"parser.BuiltinPathPrefix should equal the documented prefix")
	assert.Equal(t, ".github/aw/imports", parser.ImportCacheDir,
		"parser.ImportCacheDir should equal the documented cache directory")
	assert.ElementsMatch(t, []string{"stdio", "http", "local"}, parser.ValidMCPTypes,
		"parser.ValidMCPTypes should contain exactly the documented MCP transport types")

	urlTypes := map[string]parser.GitHubURLType{
		"blob":       parser.URLTypeBlob,
		"issue":      parser.URLTypeIssue,
		"pull":       parser.URLTypePullRequest,
		"raw":        parser.URLTypeRaw,
		"rawcontent": parser.URLTypeRawContent,
		"run":        parser.URLTypeRun,
		"tree":       parser.URLTypeTree,
		"unknown":    parser.URLTypeUnknown,
	}
	for expected, actual := range urlTypes {
		assert.Equal(t, expected, string(actual),
			"parser.GitHubURLType constant should equal its documented value")
	}
}

// TestSpec_PublicAPI_NormalizeScheduleExpression derives from Schedule Parsing:
// collapse whitespace while preserving the expression instead of compiling it.
func TestSpec_PublicAPI_NormalizeScheduleExpression(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		wantErr  bool
	}{
		{name: "cron expression preserved", input: "0 9 * * *", expected: "0 9 * * *"},
		{name: "surrounding whitespace removed", input: "  0 9 * * *  ", expected: "0 9 * * *"},
		{name: "internal whitespace collapsed", input: "0   9  *   *  *", expected: "0 9 * * *"},
		{name: "overlong expression rejected", input: strings.Repeat("0", 129) + " 9 * * *", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parser.NormalizeScheduleExpression(tt.input)
			if tt.wantErr {
				assert.Error(t, err, "NormalizeScheduleExpression should reject an expression exceeding the documented bound")
				return
			}
			require.NoError(t, err, "NormalizeScheduleExpression should accept the cron fixture %q", tt.input)
			assert.Equal(t, tt.expected, got, "normalization should collapse whitespace without changing the cron expression")
		})
	}
}

// SPEC_AMBIGUITY: README does not enumerate fuzzy schedule syntax, DoubleSchedule
// output grammar, or whether the 128-character limit precedes whitespace collapse.

// TestSpec_PublicAPI_CompileMarkdownMetadata derives from Frontmatter Extraction:
// YAML metadata becomes JSON-compatible values.
func TestSpec_PublicAPI_CompileMarkdownMetadata(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		expected map[string]any
	}{
		{name: "string and boolean mapping", source: "name: reviewer\nenabled: true\n", expected: map[string]any{"name": "reviewer", "enabled": true}},
		{name: "nested mapping and sequence", source: "tools:\n  bash: true\nlabels:\n  - docs\n  - tests\n", expected: map[string]any{"tools": map[string]any{"bash": true}, "labels": []any{"docs", "tests"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parser.CompileMarkdownMetadata(tt.source)
			require.NoError(t, err, "documented YAML metadata should compile")
			assert.Equal(t, tt.expected, got, "compiled metadata should preserve the YAML mapping values")
			_, err = json.Marshal(got)
			assert.NoError(t, err, "compiled metadata should be JSON-compatible")
		})
	}
}

// TestSpec_PublicAPI_CompileAgentMetadata derives from Frontmatter Extraction:
// mapping metadata retains only name, model, and tools.
func TestSpec_PublicAPI_CompileAgentMetadata(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		expected map[string]any
	}{
		{name: "supported fields retained", source: "name: reviewer\nmodel: gpt-4.1\ntools:\n  - bash\n", expected: map[string]any{"name": "reviewer", "model": "gpt-4.1", "tools": []any{"bash"}}},
		{name: "unsupported fields removed", source: "name: reviewer\ndescription: internal note\nunsupported: true\n", expected: map[string]any{"name": "reviewer"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parser.CompileAgentMetadata(tt.source)
			require.NoError(t, err, "agent mapping metadata should compile")
			assert.Equal(t, tt.expected, got, "only documented supported mapping fields should remain")
		})
	}
}

// TestSpec_PublicAPI_ExtractMarkdownMetadataBlocks derives from Frontmatter
// Extraction and the inline agent/skill heading syntax in the README.
func TestSpec_PublicAPI_ExtractMarkdownMetadataBlocks(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		document bool
		skill    bool
	}{
		{name: "document metadata", content: "---\nname: reviewer\n---\n# Workflow\nBody outside metadata.\n", document: true},
		{name: "inline agent metadata", content: "# Workflow\n\n## agent: `reviewer`\n---\ndescription: review changes\n---\nBody outside metadata.\n"},
		{name: "inline skill metadata", content: "# Workflow\n\n## skill: `reviewer`\n---\ndescription: review changes\n---\nBody outside metadata.\n", skill: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocks := parser.ExtractMarkdownMetadataBlocks(tt.content)
			require.Len(t, blocks, 1, "the authored metadata block should be extracted")
			assert.Equal(t, tt.document, blocks[0].Document, "the block should identify document-level metadata")
			assert.Equal(t, tt.skill, blocks[0].Skill, "the block should identify inline skill metadata")
			assert.NotEmpty(t, blocks[0].Source, "the metadata block should retain its source")
			assert.NotContains(t, blocks[0].Source, "Body outside metadata.", "metadata should stop at the first closing fence")
			assert.Empty(t, blocks[0].Error, "valid metadata fences should not report a parse error")
		})
	}
}

// TestSpec_PublicAPI_NewValidationError derives from Error Formatting and Types:
// the error embeds Payload and is detectable through errors.As.
func TestSpec_PublicAPI_NewValidationError(t *testing.T) {
	err := parser.NewValidationError("engine", "unknown", "unsupported engine", "choose a documented engine")
	require.NotNil(t, err, "NewValidationError should create an error")
	var structured validationerror.ValidationError
	require.ErrorAs(t, err, &structured, "the parser error should support the documented shared validation-error interface")
	assert.Equal(t, "engine", err.Field, "the payload should retain the field")
	assert.Equal(t, "unknown", err.Value, "the payload should retain the value")
	assert.Equal(t, "unsupported engine", err.Reason, "the payload should retain the reason")
	assert.Equal(t, "choose a documented engine", err.Suggestion, "the payload should retain the suggestion")
	for _, text := range []string{err.Field, err.Reason, err.Suggestion} {
		assert.Contains(t, err.Error(), text, "the documented error message should include field, reason, and suggestion")
	}
}

// TestSpec_PublicAPI_RemoveConnectorDocumentation derives from Connector Imports:
// invalid or unrelated comments remain intact.
func TestSpec_PublicAPI_RemoveConnectorDocumentation(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "ordinary workflow body", content: "# Workflow\nReview changes.\n"},
		{name: "unrelated comment", content: "# Workflow\n<!-- author note -->\nReview changes.\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.content, parser.RemoveConnectorDocumentation(tt.content), "unrelated content and its newlines should remain intact")
		})
	}
}

// SPEC_AMBIGUITY: README omits valid connector-documentation comment syntax and
// connector registration shape, so removal and trigger fixtures cannot be derived.

// TestSpec_PublicAPI_GetSafeOutputFieldKeys derives from Connector Imports:
// reserved operation and metadata field names are returned in sorted order.
func TestSpec_PublicAPI_GetSafeOutputFieldKeys(t *testing.T) {
	keys, err := parser.GetSafeOutputFieldKeys()
	require.NoError(t, err, "the built-in grammar should provide its reserved field keys")
	require.NotEmpty(t, keys, "the built-in grammar should reserve field keys")
	operationKeys, err := parser.GetSafeOutputTypeKeys()
	require.NoError(t, err, "the schema should provide its safe-output operation keys")
	require.NotEmpty(t, operationKeys, "the schema should define safe-output operations")
	for _, key := range operationKeys {
		assert.Contains(t, keys, key, "safe-output operation keys should be reserved")
	}
	assert.True(t, slices.IsSorted(keys), "safe-output operation and metadata field names should be sorted")
}

// TestSpec_PublicAPI_ReconstructWorkflowFile derives from workflow update helpers:
// reconstruct a workflow and verify its frontmatter/body semantically.
func TestSpec_PublicAPI_ReconstructWorkflowFile(t *testing.T) {
	body := "# Contract Workflow\n\nReview changes.\n"
	content, err := parser.ReconstructWorkflowFile("on: push\n", body)
	require.NoError(t, err, "valid frontmatter and markdown should reconstruct")
	result, err := parser.ExtractFrontmatterFromContent(content)
	require.NoError(t, err, "a reconstructed workflow should parse")
	require.NotNil(t, result, "a reconstructed workflow should produce frontmatter and body")
	assert.Equal(t, "push", result.Frontmatter["on"], "reconstruction should preserve the trigger")
	assert.Equal(t, strings.TrimSpace(body), strings.TrimSpace(result.Markdown), "reconstruction should preserve the markdown body")
}

// TestSpec_PublicAPI_ParseGitHubURLs derives from GitHub URL Parsing; these
// fixtures parse URL text only and perform no remote reads.
func TestSpec_PublicAPI_ParseGitHubURLs(t *testing.T) {
	t.Run("pull request URL", func(t *testing.T) {
		owner, repo, number, err := parser.ParsePRURL("https://github.com/github/gh-aw/pull/42")
		require.NoError(t, err, "a pull request URL should parse")
		assert.Equal(t, "github", owner, "the owner should come from the URL")
		assert.Equal(t, "gh-aw", repo, "the repository should come from the URL")
		assert.Equal(t, 42, number, "the pull request number should come from the URL")
	})
	t.Run("repository file URL", func(t *testing.T) {
		owner, repo, ref, path, err := parser.ParseRepoFileURL("https://github.com/github/gh-aw/blob/main/pkg/parser/README.md")
		require.NoError(t, err, "a repository file URL should parse")
		assert.Equal(t, "github", owner, "the owner should come from the URL")
		assert.Equal(t, "gh-aw", repo, "the repository should come from the URL")
		assert.Equal(t, "main", ref, "the reference should come from the URL")
		assert.Equal(t, "pkg/parser/README.md", path, "the file path should come from the URL")
	})
}

// TestSpec_PublicAPI_BuiltinFrontmatterCache derives from virtual-file helpers:
// store and retrieve a builtin frontmatter parse result.
func TestSpec_PublicAPI_BuiltinFrontmatterCache(t *testing.T) {
	path := parser.BuiltinPathPrefix + "cache-" + t.TempDir()
	_, found := parser.GetBuiltinFrontmatterCache(path)
	assert.False(t, found, "an unused builtin path should have no cached result")
	result := &parser.FrontmatterResult{Frontmatter: map[string]any{"on": "push"}, Markdown: "# Cached Workflow"}
	parser.SetBuiltinFrontmatterCache(path, result)
	got, found := parser.GetBuiltinFrontmatterCache(path)
	require.True(t, found, "the stored builtin result should be available")
	require.NotNil(t, got, "the cached frontmatter result should exist")
	assert.Equal(t, result.Frontmatter, got.Frontmatter, "the cache should retain parsed frontmatter")
	assert.Equal(t, result.Markdown, got.Markdown, "the cache should retain the markdown body")
}

// TestSpec_PublicAPI_ImportCacheReadOnly derives from Import Processing:
// read-only caches retain existing content and prevent new writes.
func TestSpec_PublicAPI_ImportCacheReadOnly(t *testing.T) {
	if runtime.GOOS == "plan9" || runtime.GOARCH == "wasm" {
		t.Skip("the README says confined disk caching is unavailable on this platform")
	}

	cache := parser.NewImportCache(t.TempDir())
	sha := strings.Repeat("a", 40)
	path, err := cache.Set("owner", "repo", "existing.md", sha, []byte("original"))
	require.NoError(t, err, "a writable cache should store an entry")

	cache.SetReadOnly(true)
	_, _ = cache.Set("owner", "repo", "existing.md", sha, []byte("replacement"))
	_, _ = cache.Set("owner", "repo", "new.md", sha, []byte("new"))

	content, err := cache.ReadFile(path)
	require.NoError(t, err, "a read-only cache should read existing content")
	assert.Equal(t, "original", string(content), "read-only mode should prevent replacing cached content")
	_, found := cache.Get("owner", "repo", "new.md", sha)
	assert.False(t, found, "read-only mode should prevent creating a cache entry")
}

// TestSpec_PublicAPI_ImportCacheReadFile rejects non-regular files as documented.
func TestSpec_PublicAPI_ImportCacheReadFile(t *testing.T) {
	if runtime.GOOS == "plan9" || runtime.GOARCH == "wasm" {
		t.Skip("the README says confined disk caching is unavailable on this platform")
	}

	cache := parser.NewImportCache(t.TempDir())
	sha := strings.Repeat("b", 40)
	_, err := cache.Set("owner", "repo", "entry.md", sha, []byte("cached"))
	require.NoError(t, err, "a writable cache should create its directory")

	_, err = cache.ReadFile(filepath.Join(cache.GetCacheDir(), "owner"))
	assert.ErrorContains(t, err, "not a regular file", "cache reads should reject directories because they are not regular files")
}
