//go:build !integration

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func installFakeGHForSetupRepoExists(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o700))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestCheckSetupRepositoryExists(t *testing.T) {
	tests := []struct {
		name       string
		script     string
		wantExists bool
		wantErr    bool
	}{
		{
			name:       "stdout name means repository exists",
			script:     `printf 'owner/repo\n'`,
			wantExists: true,
		},
		{
			name:       "stderr notice with empty stdout does not mean repository exists",
			script:     `echo 'A new release of gh is available' >&2`,
			wantExists: false,
		},
		{
			name:       "stderr notice does not hide stdout result",
			script:     `echo 'notice' >&2; printf 'owner/repo\n'`,
			wantExists: true,
		},
		{
			name:       "not found on stderr is classified as missing repository",
			script:     `echo 'GraphQL: Could not resolve to a Repository with the name owner/repo.' >&2; exit 1`,
			wantExists: false,
		},
		{
			name:    "other failures are returned as errors",
			script:  `echo 'gh: connection reset' >&2; exit 1`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installFakeGHForSetupRepoExists(t, tt.script)

			exists, err := checkSetupRepositoryExists(t.Context(), "owner/repo")
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantExists, exists)
		})
	}
}
