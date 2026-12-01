//go:build !integration

package typeutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseInt64KMSuffix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		expected int64
		ok       bool
	}{
		{name: "plain integer", input: "10000000", expected: 10_000_000, ok: true},
		{name: "uppercase K suffix", input: "100000K", expected: 100_000_000, ok: true},
		{name: "lowercase m suffix", input: "100m", expected: 100_000_000, ok: true},
		{name: "whitespace trimmed", input: " 42M ", expected: 42_000_000, ok: true},
		{name: "maximum K multiplier", input: "9223372036854775K", expected: 9223372036854775000, ok: true},
		{name: "maximum M multiplier", input: "9223372036854M", expected: 9223372036854000000, ok: true},
		{name: "zero invalid", input: "0", expected: 0, ok: false},
		{name: "invalid suffix", input: "10G", expected: 0, ok: false},
		{name: "invalid string", input: "abc", expected: 0, ok: false},
		{name: "K multiplier overflow", input: "9223372036854776K", expected: 0, ok: false},
		{name: "M multiplier overflow", input: "9223372036855M", expected: 0, ok: false},
		{name: "integer overflow", input: "9999999999999999999K", expected: 0, ok: false},
		{name: "max plain int64", input: "9223372036854775807", expected: 9223372036854775807, ok: true},
		{name: "empty string", input: "", expected: 0, ok: false},
		{name: "whitespace only", input: "   ", expected: 0, ok: false},
		{name: "bare suffix", input: "K", expected: 0, ok: false},
		{name: "negative value", input: "-5K", expected: 0, ok: false},
		{name: "fractional value", input: "1.5K", expected: 0, ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseInt64KMSuffix(tt.input)
			require.Equal(t, tt.ok, ok, "ParseInt64KMSuffix(%q) ok", tt.input)
			assert.Equal(t, tt.expected, got, "ParseInt64KMSuffix(%q)", tt.input)
		})
	}
}

func TestNormalizeInt64KMSuffix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		input    string
		expected string
		ok       bool
	}{
		{name: "plain integer", input: "1234", expected: "1234", ok: true},
		{name: "uppercase M suffix", input: "100M", expected: "100000000", ok: true},
		{name: "lowercase k suffix", input: "250k", expected: "250000", ok: true},
		{name: "invalid string", input: "0M", expected: "", ok: false},
		{name: "max plain int64", input: "9223372036854775807", expected: "9223372036854775807", ok: true},
		{name: "bare suffix", input: "K", expected: "", ok: false},
		{name: "negative value", input: "-1", expected: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizeInt64KMSuffix(tt.input)
			require.Equal(t, tt.ok, ok, "NormalizeInt64KMSuffix(%q) ok", tt.input)
			assert.Equal(t, tt.expected, got, "NormalizeInt64KMSuffix(%q)", tt.input)
		})
	}
}
