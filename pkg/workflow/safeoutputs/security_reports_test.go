//go:build !integration

package safeoutputs

import (
	"testing"
)

// TestParseCodeScanningAlertsConfig tests the parsing function directly
func TestParseCodeScanningAlertsConfig(t *testing.T) {

	tests := []struct {
		name           string
		outputMap      map[string]any
		expectedMax    *string
		expectedDriver string
		expectNil      bool
	}{
		{
			name: "basic configuration",
			outputMap: map[string]any{
				"create-code-scanning-alert": nil,
			},
			expectedMax:    nil,
			expectedDriver: "",
			expectNil:      false,
		},
		{
			name: "configuration with max",
			outputMap: map[string]any{
				"create-code-scanning-alert": map[string]any{
					"max": 100,
				},
			},
			expectedMax:    strPtr("100"),
			expectedDriver: "",
			expectNil:      false,
		},
		{
			name: "configuration with driver",
			outputMap: map[string]any{
				"create-code-scanning-alert": map[string]any{
					"driver": "Test Security Scanner",
				},
			},
			expectedMax:    nil,
			expectedDriver: "Test Security Scanner",
			expectNil:      false,
		},
		{
			name: "configuration with max and driver",
			outputMap: map[string]any{
				"create-code-scanning-alert": map[string]any{
					"max":    50,
					"driver": "Combined Scanner",
				},
			},
			expectedMax:    strPtr("50"),
			expectedDriver: "Combined Scanner",
			expectNil:      false,
		},
		{
			name: "no configuration",
			outputMap: map[string]any{
				"other-config": nil,
			},
			expectedMax:    nil,
			expectedDriver: "",
			expectNil:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := new(safeOutputDecoder).parseCodeScanningAlertsConfig(tt.outputMap)

			if tt.expectNil {
				if config != nil {
					t.Errorf("Expected nil config, got: %+v", config)
				}
				return
			}

			if config == nil {
				t.Errorf("Expected config, got nil")
				return
			}

			if (config.Max == nil) != (tt.expectedMax == nil) ||
				(config.Max != nil && *config.Max != *tt.expectedMax) {
				t.Errorf("Expected Max=%v, got Max=%v", tt.expectedMax, config.Max)
			}

			if config.Driver != tt.expectedDriver {
				t.Errorf("Expected Driver=%s, got Driver=%s", tt.expectedDriver, config.Driver)
			}
		})
	}
}
