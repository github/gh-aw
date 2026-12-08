//go:build !integration

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSafePercent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		part     int
		total    int
		expected float64
	}{
		{name: "zero total", part: 1, total: 0, expected: 0.0},
		{name: "zero part", part: 0, total: 4, expected: 0.0},
		{name: "percentage", part: 1, total: 4, expected: 25.0},
		{name: "whole", part: 4, total: 4, expected: 100.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.InDelta(t, tt.expected, safePercent(tt.part, tt.total), 1e-12)
		})
	}
}
