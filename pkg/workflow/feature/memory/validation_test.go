//go:build !integration

package memory_test

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsValidCacheID(t *testing.T) {
	tests := []struct {
		name  string
		id    string
		valid bool
	}{
		// Valid IDs
		{"simple word", "default", true},
		{"plain word", "session", true},
		{"with hyphen", "my-cache", true},
		{"with underscore", "my_cache", true},
		{"alphanumeric", "cache123", true},
		{"mixed", "A1-b2_C3", true},
		{"exactly 64 chars", strings.Repeat("a", 64), true},

		// Invalid IDs
		{"empty string", "", false},
		{"65 chars", strings.Repeat("a", 65), false},
		{"path traversal dot-dot-slash", "../etc", false},
		{"path traversal nested", "../../etc/passwd", false},
		{"forward slash", "cache/sub", false},
		{"backslash", `cache\sub`, false},
		{"dot separator", "cache.mem", false},
		{"space", "cache mem", false},
		{"colon", "cache:mem", false},
		{"wildcard asterisk", "cache*", false},
		{"question mark", "cache?", false},
		{"angle brackets", "cache<mem>", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.valid, memory.IsValidCacheID(tt.id), "memory.IsValidCacheID(%q)", tt.id)
		})
	}
}

func TestBranchPrefixValidation(t *testing.T) {
	tests := []struct {
		name    string
		prefix  string
		wantErr bool
		errMsg  string
	}{
		{
			name:    "empty prefix (use default)",
			prefix:  "",
			wantErr: false,
		},
		{
			name:    "valid prefix - alphanumeric",
			prefix:  "memories",
			wantErr: false,
		},
		{
			name:    "valid prefix - daily (5 chars)",
			prefix:  "daily",
			wantErr: false,
		},
		{
			name:    "valid prefix - with hyphens",
			prefix:  "my-memory",
			wantErr: false,
		},
		{
			name:    "valid prefix - with underscores",
			prefix:  "my_memory",
			wantErr: false,
		},
		{
			name:    "valid prefix - mixed",
			prefix:  "test_mem-123",
			wantErr: false,
		},
		{
			name:    "valid prefix - exactly 4 chars",
			prefix:  "mem1",
			wantErr: false,
		},
		{
			name:    "valid prefix - 5 chars",
			prefix:  "mem12",
			wantErr: false,
		},
		{
			name:    "valid prefix - exactly 32 chars",
			prefix:  "12345678901234567890123456789012",
			wantErr: false,
		},
		{
			name:    "invalid - too short (3 chars)",
			prefix:  "mem",
			wantErr: true,
			errMsg:  "must be at least 4 characters long",
		},
		{
			name:    "invalid - too long (33 chars)",
			prefix:  "123456789012345678901234567890123",
			wantErr: true,
			errMsg:  "must be at most 32 characters long",
		},
		{
			name:    "invalid - contains slash",
			prefix:  "memory/branch",
			wantErr: true,
			errMsg:  "must contain only alphanumeric characters",
		},
		{
			name:    "invalid - contains space",
			prefix:  "my memory",
			wantErr: true,
			errMsg:  "must contain only alphanumeric characters",
		},
		{
			name:    "invalid - contains special char",
			prefix:  "memory@branch",
			wantErr: true,
			errMsg:  "must contain only alphanumeric characters",
		},
		{
			name:    "invalid - reserved word 'copilot'",
			prefix:  "copilot",
			wantErr: true,
			errMsg:  "cannot be 'copilot' (reserved)",
		},
		{
			name:    "invalid - reserved word 'Copilot' (case-insensitive)",
			prefix:  "Copilot",
			wantErr: true,
			errMsg:  "cannot be 'copilot' (reserved)",
		},
		{
			name:    "invalid - reserved word 'COPILOT' (case-insensitive)",
			prefix:  "COPILOT",
			wantErr: true,
			errMsg:  "cannot be 'copilot' (reserved)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := memory.ValidateBranchPrefix(tt.prefix)
			if tt.wantErr {
				require.Error(t, err, "Expected error for prefix: %s", tt.prefix)
				require.ErrorContains(t, err, tt.errMsg, "Error message should contain: %s", tt.errMsg)
			} else {
				require.NoError(t, err, "Expected no error for prefix: %s", tt.prefix)
			}
		})
	}
}

func TestValidateFileGlobPatterns(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		wantErr  bool
		errMsg   string
	}{
		{
			name:     "empty patterns list",
			patterns: []string{},
			wantErr:  false,
		},
		{
			name:     "valid slashless extension glob",
			patterns: []string{"*.json", "*.md"},
			wantErr:  false,
		},
		{
			name:     "valid subfolder-scoped pattern",
			patterns: []string{"metrics/**"},
			wantErr:  false,
		},
		{
			name:     "valid mixed patterns",
			patterns: []string{"*.json", "*.jsonl", "*.csv", "*.md"},
			wantErr:  false,
		},
		{
			name:     "valid depth-1 exact pattern",
			patterns: []string{"discussion-task-miner/processed-discussions.json"},
			wantErr:  false,
		},
		{
			name:     "invalid - pattern starts with /",
			patterns: []string{"/etc/passwd"},
			wantErr:  true,
			errMsg:   "must not start with '/'",
		},
		{
			name:     "invalid - absolute path /file.json",
			patterns: []string{"/file.json"},
			wantErr:  true,
			errMsg:   "must not start with '/'",
		},
		{
			name:     "invalid - second pattern starts with /",
			patterns: []string{"*.json", "/absolute/path.md"},
			wantErr:  true,
			errMsg:   "must not start with '/'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := memory.ValidateFileGlobPatterns(tt.patterns)
			if tt.wantErr {
				require.Error(t, err, "Expected error for patterns: %v", tt.patterns)
				require.ErrorContains(t, err, tt.errMsg, "Error message should contain: %s", tt.errMsg)
			} else {
				require.NoError(t, err, "Expected no error for patterns: %v", tt.patterns)
			}
		})
	}
}
