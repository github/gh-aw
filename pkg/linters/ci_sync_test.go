//go:build !integration

package linters_test

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidationLintersMatchCIEnforcedLinters(t *testing.T) {
	t.Parallel()
	workflow, err := os.ReadFile("../../.github/workflows/cgo.yml")
	require.NoError(t, err)
	native, wasm := parseCIEnforcedLinterSets(t, workflow)

	makefile, err := os.ReadFile("../../Makefile")
	require.NoError(t, err)
	_, target, found := strings.Cut(string(makefile), "\ngolint-custom-ci:\n")
	require.True(t, found, "Makefile must define golint-custom-ci")
	target, _, _ = strings.Cut(target, "\n\n")
	require.Contains(t, target, "golint-custom LINTER_TIER=all")
	matches := linterFlagsRe.FindAllStringSubmatch(target, -1)
	require.Len(t, matches, 1, "validation must explicitly select its analyzers")

	selected := make(map[string]struct{})
	flags := strings.Fields(matches[0][1])
	require.Contains(t, flags, "-test=false", "match CI's production-only enforcement")
	for _, flag := range flags {
		if flag == "-test=false" {
			continue
		}
		require.True(t, strings.HasPrefix(flag, "-"))
		selected[strings.TrimPrefix(flag, "-")] = struct{}{}
	}
	assert.Equal(t, sortedKeys(native), sortedKeys(selected),
		"validation must run exactly the native CI-enforced analyzers, not cleanup-only linters")
	assert.Equal(t, sortedKeys(wasm), sortedKeys(selected),
		"validation must run exactly the WebAssembly CI-enforced analyzers")
}

func TestCIEnforcedLinterSetsIgnoreShellComments(t *testing.T) {
	t.Parallel()
	workflow := []byte(`
jobs:
  lint-go-custom:
    steps:
      - run: |
          # GOOS=js GOARCH=wasm make golint-custom LINTER_FLAGS="-commentedout -test=false"
          echo skipped
      - run: |
          # GOOS=js GOARCH=wasm
          make golint-custom LINTER_FLAGS="-consolestderr -test=false"
      - env:
          GOOS: js
          GOARCH: wasm
        run: make golint-custom LINTER_FLAGS='-errstringmatch -test=false'
`)

	native, wasm := parseCIEnforcedLinterSets(t, workflow)
	assert.Equal(t, []string{"consolestderr"}, sortedKeys(native))
	assert.Equal(t, []string{"errstringmatch"}, sortedKeys(wasm))
}
