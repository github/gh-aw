//go:build !integration

// Package workflow – ledger formal-spec configuration predicates.
//
// This file encodes the Go-side configuration predicates described in
// specs/ledger/README.md: ledger name and primary-key grammars, storage and
// type enumerations, record/segment size bounds, and the table/counter/notes
// declaration rules. TLC-checked protocol invariants (ReplayAgreement,
// ImmutableHistory, CounterBound, …) are verified by the JavaScript conformance
// tests listed in the spec, not by this file.
package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLedgerFormalNameGrammar(t *testing.T) {
	for _, name := range []string{"a", "A1", "a-b_c", strings.Repeat("a", 64)} {
		_, err := parseLedgerToolConfig(map[string]any{name: map[string]any{"type": "log"}})
		require.NoErrorf(t, err, "name %q should be accepted", name)
	}
	for _, name := range []string{"", "-a", "_a", "a.b", "a b", strings.Repeat("a", 65)} {
		_, err := parseLedgerToolConfig(map[string]any{name: map[string]any{"type": "log"}})
		require.ErrorContainsf(t, err, "must contain only letters, numbers, hyphens, and underscores", "name %q should be rejected", name)
	}
}

func TestLedgerFormalKeyGrammar(t *testing.T) {
	for _, key := range []string{"id", "a_1", strings.Repeat("k", 64)} {
		_, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": "table", "key": key}})
		require.NoErrorf(t, err, "key %q should be accepted", key)
	}
	for _, key := range []string{"", "1id", "_id", "id-x", "id.x", strings.Repeat("k", 65)} {
		_, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": "table", "key": key}})
		require.ErrorContainsf(t, err, "must be a valid primary key field", "key %q should be rejected", key)
	}
}

func TestLedgerFormalEnumerations(t *testing.T) {
	_, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"storage": "s3"}})
	require.ErrorContains(t, err, "storage must be git or comment-memory")

	for _, storage := range []string{"git", "comment-memory"} {
		t.Run(storage, func(t *testing.T) {
			config, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"storage": storage}})
			require.NoErrorf(t, err, "storage %q should be accepted", storage)
			require.Equal(t, storage, config.Ledgers[0].Storage)
		})
	}

	for _, kind := range []string{"log", "set", "map", "counter", "notes"} {
		_, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": kind}})
		require.NoErrorf(t, err, "type %q should be accepted", kind)
	}
	for _, kind := range []string{"Log", "claims", ""} {
		_, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": kind}})
		require.ErrorContainsf(t, err, "type must be one of: log, set, map, table, counter, notes", "type %q should be rejected", kind)
	}
	_, err = parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": 3}})
	require.ErrorContains(t, err, "type must be one of")
}

func TestLedgerFormalSizeBounds(t *testing.T) {
	cases := []struct {
		name    string
		decl    map[string]any
		wantErr string
	}{
		{"record at 32 KB cap", map[string]any{"max-record-kb": 32}, ""},
		{"record above 32 KB cap", map[string]any{"max-record-kb": 33}, "max-record-kb cannot exceed 32"},
		{"record zero", map[string]any{"max-record-kb": 0}, "max-record-kb must be a positive integer"},
		{"record fractional", map[string]any{"max-record-kb": 1.5}, "max-record-kb must be a positive integer"},
		{"record string", map[string]any{"max-record-kb": "16"}, "max-record-kb must be a positive integer"},
		{"segment at 10240 KB", map[string]any{"max-segment-kb": 10240}, ""},
		{"segment above 10240 KB", map[string]any{"max-segment-kb": 10241}, "max-segment-kb must be a positive integer"},
		{"record equals segment", map[string]any{"max-record-kb": 16, "max-segment-kb": 16}, ""},
		{"record above segment", map[string]any{"max-record-kb": 16, "max-segment-kb": 15}, "max-record-kb cannot exceed max-segment-kb"},
		{"default record above small segment", map[string]any{"max-segment-kb": 10}, "max-record-kb cannot exceed max-segment-kb"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseLedgerToolConfig(tc.decl)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestLedgerFormalTableAndSchemaRules(t *testing.T) {
	_, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": "log", "key": "id"}})
	require.ErrorContains(t, err, "key is required only for type: table")

	_, err = parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": "table"}})
	require.ErrorContains(t, err, "key is required only for type: table")

	for _, kind := range []string{"counter", "notes"} {
		_, err := parseLedgerToolConfig(map[string]any{"records": map[string]any{"type": kind, "schema": map[string]any{"type": "object"}}})
		require.ErrorContainsf(t, err, kind+" does not accept a value schema", "type %q must reject a value schema", kind)
	}
}
