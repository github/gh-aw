//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEffectiveFirewallConfig(t *testing.T) {
	var data WorkflowData
	require.Nil(t, effectiveFirewallConfig(data.Sandbox, data.Network))
	data.Sandbox.Agent = &AgentSandboxConfig{Version: "v0.29.22", Disabled: true}
	require.Equal(t, &FirewallConfig{Version: "v0.29.22"}, effectiveFirewallConfig(data.Sandbox, data.Network))

	data.Sandbox.Agent.Disabled = false
	data.Sandbox.Agent.Args = []string{"--debug"}
	data.Network.Firewall = &FirewallConfig{Version: "v0.29.10", Args: []string{"--verbose"}}
	require.Equal(t, &FirewallConfig{Version: "v0.29.22", Args: []string{"--verbose"}}, effectiveFirewallConfig(data.Sandbox, data.Network))
	require.Empty(t, getAWFVersionForSetup(effectiveFirewallConfig(data.Sandbox, data.Network)))
	require.Equal(t, []string{"--debug", "--verbose"}, customAWFArgs(data.Sandbox, data.Network))
	run := workflowEngineSettings(&data)
	getFirewallConfig(run).Args[0] = "--changed"
	getAgentConfig(run).Args[0] = "--changed"
	require.Equal(t, []string{"--debug"}, data.Sandbox.Agent.Args)
	require.Equal(t, []string{"--verbose"}, data.Network.Firewall.Args)
	require.Equal(t, "v0.29.10", data.Network.Firewall.Version)
}

// TestValidateLogLevel tests the ValidateLogLevel function with various inputs
func TestValidateLogLevel(t *testing.T) {
	tests := []struct {
		name      string
		logLevel  string
		expectErr bool
		errMsg    string
	}{
		{
			name:      "valid log-level: debug",
			logLevel:  "debug",
			expectErr: false,
		},
		{
			name:      "valid log-level: info",
			logLevel:  "info",
			expectErr: false,
		},
		{
			name:      "valid log-level: warn",
			logLevel:  "warn",
			expectErr: false,
		},
		{
			name:      "valid log-level: error",
			logLevel:  "error",
			expectErr: false,
		},
		{
			name:      "empty log-level (allowed, defaults to info)",
			logLevel:  "",
			expectErr: false,
		},
		{
			name:      "invalid log-level: verbose",
			logLevel:  "verbose",
			expectErr: true,
			errMsg:    "invalid log-level 'verbose'",
		},
		{
			name:      "invalid log-level: trace",
			logLevel:  "trace",
			expectErr: true,
			errMsg:    "invalid log-level 'trace'",
		},
		{
			name:      "invalid log-level: warning",
			logLevel:  "warning",
			expectErr: true,
			errMsg:    "invalid log-level 'warning'",
		},
		{
			name:      "invalid log-level: fatal",
			logLevel:  "fatal",
			expectErr: true,
			errMsg:    "invalid log-level 'fatal'",
		},
		{
			name:      "invalid log-level: DEBUG (uppercase)",
			logLevel:  "DEBUG",
			expectErr: true,
			errMsg:    "invalid log-level 'DEBUG'",
		},
		{
			name:      "invalid log-level: Info (mixed case)",
			logLevel:  "Info",
			expectErr: true,
			errMsg:    "invalid log-level 'Info'",
		},
		{
			name:      "invalid log-level: random string",
			logLevel:  "random",
			expectErr: true,
			errMsg:    "invalid log-level 'random'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateLogLevel(tt.logLevel)
			if tt.expectErr {
				if err == nil {
					t.Errorf("ValidateLogLevel(%q) expected error but got none", tt.logLevel)
					return
				}
				if tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("ValidateLogLevel(%q) error = %q, should contain %q", tt.logLevel, err.Error(), tt.errMsg)
				}
				// Check that error message lists all valid options
				if !strings.Contains(err.Error(), "debug") || !strings.Contains(err.Error(), "info") ||
					!strings.Contains(err.Error(), "warn") || !strings.Contains(err.Error(), "error") {
					t.Errorf("ValidateLogLevel(%q) error message should list all valid options (debug, info, warn, error), got: %q", tt.logLevel, err.Error())
				}
			} else {
				if err != nil {
					t.Errorf("ValidateLogLevel(%q) unexpected error: %v", tt.logLevel, err)
				}
			}
		})
	}
}

// TestValidateFirewallConfig tests the validateFirewallConfig method
func TestValidateFirewallConfig(t *testing.T) {
	tests := []struct {
		name         string
		workflowData *WorkflowData
		expectErr    bool
		errMsg       string
	}{
		{
			name: "valid log-level: debug",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "debug",
					},
				},
			},
			expectErr: false,
		},
		{
			name: "valid log-level: info",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "info",
					},
				},
			},
			expectErr: false,
		},
		{
			name: "valid log-level: warn",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "warn",
					},
				},
			},
			expectErr: false,
		},
		{
			name: "valid log-level: error",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "error",
					},
				},
			},
			expectErr: false,
		},
		{
			name: "empty log-level (allowed)",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "",
					},
				},
			},
			expectErr: false,
		},
		{
			name: "no firewall config (allowed)",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{},
			},
			expectErr: false,
		},
		{
			name:         "no network permissions (allowed)",
			workflowData: &WorkflowData{},
			expectErr:    false,
		},
		{
			name: "invalid log-level: verbose",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "verbose",
					},
				},
			},
			expectErr: true,
			errMsg:    "invalid log-level 'verbose'",
		},
		{
			name: "invalid log-level: trace",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "trace",
					},
				},
			},
			expectErr: true,
			errMsg:    "invalid log-level 'trace'",
		},
		{
			name: "invalid log-level: DEBUG (uppercase)",
			workflowData: &WorkflowData{
				Network: NetworkPermissions{
					Firewall: &FirewallConfig{
						Enabled:  true,
						LogLevel: "DEBUG",
					},
				},
			},
			expectErr: true,
			errMsg:    "invalid log-level 'DEBUG'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateFirewallConfig(tt.workflowData.Network.Firewall)
			if tt.expectErr {
				if err == nil {
					t.Errorf("validateFirewallConfig() expected error but got none")
					return
				}
				if tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("validateFirewallConfig() error = %q, should contain %q", err.Error(), tt.errMsg)
				}
			} else {
				if err != nil {
					t.Errorf("validateFirewallConfig() unexpected error: %v", err)
				}
			}
		})
	}
}

// TestValidateLogLevelErrorMessageQuality tests the error message quality
func TestValidateLogLevelErrorMessageQuality(t *testing.T) {
	err := ValidateLogLevel("verbose")
	if err == nil {
		t.Fatal("Expected error for invalid log-level 'verbose'")
	}

	errMsg := err.Error()

	// Check that error message contains key information
	requiredStrings := []string{
		"verbose",           // The invalid value
		"invalid log-level", // Clear error type
		"debug",             // Valid option 1
		"info",              // Valid option 2
		"warn",              // Valid option 3
		"error",             // Valid option 4
	}

	for _, required := range requiredStrings {
		if !strings.Contains(errMsg, required) {
			t.Errorf("Error message should contain %q, got: %q", required, errMsg)
		}
	}

	// Check that error message is concise and helpful
	if len(errMsg) > 200 {
		t.Errorf("Error message is too long (%d chars): %q", len(errMsg), errMsg)
	}
}

// TestValidateFirewallConfigIntegration tests the integration with workflow compilation
func TestValidateFirewallConfigIntegration(t *testing.T) {
	// Test that valid log-level passes through compilation validation
	validWorkflow := &WorkflowData{
		DisplayName: "test-workflow",
		Network: NetworkPermissions{
			Firewall: &FirewallConfig{
				Enabled:  true,
				LogLevel: "debug",
			},
		},
	}

	err := validateFirewallConfig(validWorkflow.Network.Firewall)
	if err != nil {
		t.Errorf("Valid firewall config should not produce error: %v", err)
	}

	// Test that invalid log-level is caught during compilation validation
	invalidWorkflow := &WorkflowData{
		DisplayName: "test-workflow",
		Network: NetworkPermissions{
			Firewall: &FirewallConfig{
				Enabled:  true,
				LogLevel: "verbose",
			},
		},
	}

	err = validateFirewallConfig(invalidWorkflow.Network.Firewall)
	if err == nil {
		t.Error("Invalid firewall config should produce error")
	} else if !strings.Contains(err.Error(), "verbose") {
		t.Errorf("Error should mention the invalid value 'verbose', got: %v", err)
	}
}

// TestGetSSLBumpArgs tests the getSSLBumpArgs helper function
func TestGetSSLBumpArgs(t *testing.T) {
	tests := []struct {
		name     string
		config   *FirewallConfig
		expected []string
	}{
		{
			name:     "nil config returns empty slice",
			config:   nil,
			expected: nil,
		},
		{
			name:     "SSLBump disabled returns empty slice",
			config:   &FirewallConfig{Enabled: true, SSLBump: false},
			expected: nil,
		},
		{
			name:     "SSLBump enabled without AllowURLs returns only ssl-bump flag",
			config:   &FirewallConfig{Enabled: true, SSLBump: true},
			expected: []string{"--ssl-bump"},
		},
		{
			name: "SSLBump enabled with single AllowURL returns both flags",
			config: &FirewallConfig{
				Enabled:   true,
				SSLBump:   true,
				AllowURLs: []string{"https://github.com/githubnext/*"},
			},
			expected: []string{"--ssl-bump", "--allow-urls", "https://github.com/githubnext/*"},
		},
		{
			name: "SSLBump enabled with multiple AllowURLs returns comma-separated",
			config: &FirewallConfig{
				Enabled:   true,
				SSLBump:   true,
				AllowURLs: []string{"https://github.com/githubnext/*", "https://api.github.com/repos/*"},
			},
			expected: []string{"--ssl-bump", "--allow-urls", "https://github.com/githubnext/*,https://api.github.com/repos/*"},
		},
		{
			name: "Empty AllowURLs slice does not add allow-urls flag",
			config: &FirewallConfig{
				Enabled:   true,
				SSLBump:   true,
				AllowURLs: []string{},
			},
			expected: []string{"--ssl-bump"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := getSSLBumpArgs(tt.config)

			if tt.expected == nil && result != nil {
				t.Errorf("getSSLBumpArgs() = %v, expected nil", result)
				return
			}
			if len(result) != len(tt.expected) {
				t.Errorf("getSSLBumpArgs() = %v, expected %v", result, tt.expected)
				return
			}
			for i, v := range result {
				if v != tt.expected[i] {
					t.Errorf("getSSLBumpArgs()[%d] = %v, expected %v", i, v, tt.expected[i])
				}
			}
		})
	}
}
