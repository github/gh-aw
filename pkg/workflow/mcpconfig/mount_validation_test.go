//go:build !integration

package mcpconfig

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidateMCPMountsSyntax tests the MCP mount syntax validation function.
func TestValidateMCPMountsSyntax(t *testing.T) {
	tests := []struct {
		name      string
		toolName  string
		mountsRaw any
		wantErr   bool
		errMsg    string
	}{
		{
			name:      "valid []string - ro mount",
			toolName:  "my-tool",
			mountsRaw: []string{"/host/data:/data:ro"},
			wantErr:   false,
		},
		{
			name:      "valid []string - rw mount",
			toolName:  "my-tool",
			mountsRaw: []string{"/host/data:/data:rw"},
			wantErr:   false,
		},
		{
			name:     "valid []any with string items",
			toolName: "my-tool",
			mountsRaw: []any{
				"/host/data:/data:ro",
				"/usr/bin/tool:/usr/bin/tool:ro",
			},
			wantErr: false,
		},
		{
			name:      "empty []string",
			toolName:  "my-tool",
			mountsRaw: []string{},
			wantErr:   false,
		},
		{
			name:      "invalid type — neither []any nor []string",
			toolName:  "my-tool",
			mountsRaw: "not-an-array",
			wantErr:   true,
			errMsg:    "must be an array of strings",
		},
		{
			name:      "invalid format — too few parts",
			toolName:  "my-tool",
			mountsRaw: []string{"/host/path:/container/path"},
			wantErr:   true,
			errMsg:    "must follow 'source:destination:mode' format",
		},
		{
			name:      "invalid format — too many parts",
			toolName:  "my-tool",
			mountsRaw: []string{"/host/path:/container/path:ro:extra"},
			wantErr:   true,
			errMsg:    "must follow 'source:destination:mode' format",
		},
		{
			name:      "invalid mode value",
			toolName:  "my-tool",
			mountsRaw: []string{"/host/path:/container/path:invalid"},
			wantErr:   true,
			errMsg:    "mode must be 'ro' or 'rw'",
		},
		{
			name:      "invalid mode uppercase — case sensitive",
			toolName:  "my-tool",
			mountsRaw: []string{"/host/path:/container/path:RO"},
			wantErr:   true,
			errMsg:    "mode must be 'ro' or 'rw'",
		},
		{
			name:      "empty source path",
			toolName:  "my-tool",
			mountsRaw: []string{":/container/path:ro"},
			wantErr:   true,
			errMsg:    "source path cannot be empty",
		},
		{
			name:      "empty destination path",
			toolName:  "my-tool",
			mountsRaw: []string{"/host/path::ro"},
			wantErr:   true,
			errMsg:    "destination path cannot be empty",
		},
		{
			name:      "error message includes tool name",
			toolName:  "special-tool",
			mountsRaw: []string{"/host/path:/container/path"},
			wantErr:   true,
			errMsg:    "special-tool",
		},
		{
			name:     "error message includes mount index",
			toolName: "my-tool",
			mountsRaw: []string{
				"/host/data:/data:ro",
				"/invalid/mount",
			},
			wantErr: true,
			errMsg:  "mounts[1]",
		},
		{
			name:     "[]any with non-string items are silently skipped",
			toolName: "my-tool",
			mountsRaw: []any{
				123,                   // non-string, skipped
				"/host/data:/data:ro", // valid string
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMCPMountsSyntax(tt.toolName, tt.mountsRaw)

			if tt.wantErr {
				require.Error(t, err, "expected an error")
				if tt.errMsg != "" {
					require.ErrorContains(t, err, tt.errMsg,
						"error message should contain %q", tt.errMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// TestValidateMountStringFormat tests the shared mount format validation primitive.
func TestValidateMountStringFormat(t *testing.T) {
	tests := []struct {
		name     string
		mount    string
		wantErr  bool
		wantSrc  string
		wantDest string
		wantMode string
		allEmpty bool // true when format error (all three return values are empty)
	}{
		{
			name:     "valid ro mount",
			mount:    "/host/data:/data:ro",
			wantSrc:  "/host/data",
			wantDest: "/data",
			wantMode: "ro",
		},
		{
			name:     "valid rw mount",
			mount:    "/host/data:/data:rw",
			wantSrc:  "/host/data",
			wantDest: "/data",
			wantMode: "rw",
		},
		{
			name:     "too few parts — format error, all values empty",
			mount:    "/host/path:/container/path",
			wantErr:  true,
			allEmpty: true,
		},
		{
			name:     "too many parts — format error, all values empty",
			mount:    "/host/path:/container/path:ro:extra",
			wantErr:  true,
			allEmpty: true,
		},
		{
			name:     "invalid mode — source and dest returned, mode returned",
			mount:    "/host/path:/container/path:xyz",
			wantErr:  true,
			wantSrc:  "/host/path",
			wantDest: "/container/path",
			wantMode: "xyz",
		},
		{
			name:     "empty mode — source and dest returned, mode empty string",
			mount:    "/host/path:/container/path:",
			wantErr:  true,
			wantSrc:  "/host/path",
			wantDest: "/container/path",
			wantMode: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src, dest, mode, err := validateMountStringFormat(tt.mount)

			if tt.wantErr {
				require.Error(t, err, "expected an error for mount %q", tt.mount)
				if tt.allEmpty {
					assert.Empty(t, src, "source should be empty on format error")
					assert.Empty(t, dest, "dest should be empty on format error")
					assert.Empty(t, mode, "mode should be empty on format error")
				} else {
					assert.Equal(t, tt.wantSrc, src, "source mismatch")
					assert.Equal(t, tt.wantDest, dest, "dest mismatch")
					assert.Equal(t, tt.wantMode, mode, "mode mismatch")
				}
			} else {
				require.NoError(t, err, "unexpected error for mount %q", tt.mount)
				assert.Equal(t, tt.wantSrc, src, "source mismatch")
				assert.Equal(t, tt.wantDest, dest, "dest mismatch")
				assert.Equal(t, tt.wantMode, mode, "mode mismatch")
			}
		})
	}
}

func TestParseMountEntry(t *testing.T) {
	tests := []struct {
		name     string
		mount    string
		wantKind mountValidationKind
		want     mountParts
	}{
		{
			name:     "valid mount",
			mount:    "/host/data:/data:ro",
			wantKind: mountValidationOK,
			want:     mountParts{source: "/host/data", dest: "/data", mode: "ro"},
		},
		{
			name:     "format error",
			mount:    "/host/data:/data",
			wantKind: mountValidationFormatError,
		},
		{
			name:     "mode error",
			mount:    "/host/data:/data:nope",
			wantKind: mountValidationModeError,
			want:     mountParts{source: "/host/data", dest: "/data", mode: "nope"},
		},
		{
			name:     "empty source",
			mount:    ":/data:ro",
			wantKind: mountValidationEmptySource,
			want:     mountParts{source: "", dest: "/data", mode: "ro"},
		},
		{
			name:     "empty destination",
			mount:    "/host/data::ro",
			wantKind: mountValidationEmptyDestination,
			want:     mountParts{source: "/host/data", dest: "", mode: "ro"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotKind := parseMountEntry(tt.mount)
			assert.Equal(t, tt.wantKind, gotKind, "mount kind for %q", tt.mount)
			assert.Equal(t, tt.want, got, "mount parts for %q", tt.mount)
		})
	}
}
