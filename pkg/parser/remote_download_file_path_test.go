//go:build !integration && !js && !wasm

package parser

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveAndValidateRemoteSymlinkBase(t *testing.T) {
	tests := []struct {
		name      string
		target    string
		want      string
		wantError bool
	}{
		{name: "parent-like name is local", target: "..foo", want: "..foo"},
		{name: "parent directory escapes root", target: "..", wantError: true},
		{name: "nested parent directory escapes root", target: "../secret", wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveAndValidateRemoteSymlinkBase("", tt.target, "link")
			if tt.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestRemotePathEscapesRepositoryRoot(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: "..foo", want: false},
		{path: "..", want: true},
		{path: "../secret", want: true},
		{path: "/secret", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			require.Equal(t, tt.want, remotePathEscapesRepositoryRoot(tt.path))
		})
	}
}
