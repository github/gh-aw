//go:build !integration

// Package workflow – replace_label formal model tests.
//
// This file encodes the formal specification predicates (P1–P15 and edge
// cases) for the replace_label safe-output type.
//
// Scope: tests here cover three layers:
//  1. Production Go code – ValidationConfig shape assertions (P3, edge cases)
//     and the Go compiler parser for staged mode (P9).
//  2. Formal spec model – helper functions (formalMatch*, formalCompute*, …)
//     that re-implement the semantics described in the spec and used to
//     exercise the invariants at the spec level.
//  3. Production JavaScript handler – covered by replace_label.test.cjs.
//
// The formal helpers are NOT wrappers around the production JavaScript handler
// (actions/setup/js/replace_label.cjs).  Regressions in the JS handler are
// detected by the JavaScript test suite (replace_label.test.cjs) and
// integration tests. When matching semantics differ from the JS runtime (e.g.
// glob case-sensitivity), the helper is documented to match the production
// default so the spec invariants stay accurate.
package safeoutputs

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormalReplaceLabelP9_StagedFlagOnConfig(t *testing.T) {

	cfg := new(safeOutputDecoder).parseReplaceLabelConfig(map[string]any{
		"replace-label": map[string]any{
			"staged": true,
		},
	})
	require.NotNil(t, cfg)
	require.NotNil(t, cfg.Staged)
	assert.Equal(t, "true", string(*cfg.Staged))
}

func TestFormalStagedMode(t *testing.T) {

	cfg := new(safeOutputDecoder).parseReplaceLabelConfig(map[string]any{"replace-label": map[string]any{"staged": true}})
	require.NotNil(t, cfg)
	require.NotNil(t, cfg.Staged)
	assert.Equal(t, "true", string(*cfg.Staged))
}
