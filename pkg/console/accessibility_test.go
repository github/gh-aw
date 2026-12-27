//go:build !integration

package console

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsAccessibleMode(t *testing.T) {
	tests := []struct {
		name     string
		envVars  map[string]string
		expected bool
	}{
		{
			name:     "ACCESSIBLE set",
			envVars:  map[string]string{"ACCESSIBLE": "1"},
			expected: true,
		},
		{
			name:     "TERM=dumb",
			envVars:  map[string]string{"TERM": "dumb"},
			expected: true,
		},
		{
			name:     "NO_COLOR set",
			envVars:  map[string]string{"NO_COLOR": "1"},
			expected: true,
		},
		{
			name:     "no accessibility indicators",
			envVars:  map[string]string{},
			expected: false,
		},
		{
			name:     "TERM not dumb",
			envVars:  map[string]string{"TERM": "xterm-256color"},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// t.Setenv restores the original value on cleanup; clearing via
			// Unsetenv after it ensures the variable is absent for the test.
			for _, key := range []string{"ACCESSIBLE", "TERM", "NO_COLOR"} {
				t.Setenv(key, "")
				os.Unsetenv(key)
			}
			for key, value := range tt.envVars {
				t.Setenv(key, value)
			}

			assert.Equal(t, tt.expected, IsAccessibleMode())
		})
	}
}
