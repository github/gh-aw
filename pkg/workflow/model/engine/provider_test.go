//go:build !integration

package engine

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestAuthDefinition_RequiredSecretNames verifies that RequiredSecretNames returns the
// correct secret names depending on the auth strategy.
func TestAuthDefinition_RequiredSecretNames(t *testing.T) {
	tests := []struct {
		name     string
		auth     *AuthDefinition
		expected []string
	}{
		{
			name:     "nil auth returns empty",
			auth:     nil,
			expected: []string{},
		},
		{
			name: "api-key strategy returns Secret",
			auth: &AuthDefinition{
				Strategy: AuthStrategyAPIKey,
				Secret:   "MY_API_KEY",
			},
			expected: []string{"MY_API_KEY"},
		},
		{
			name: "bearer strategy returns Secret",
			auth: &AuthDefinition{
				Strategy: AuthStrategyBearer,
				Secret:   "MY_BEARER_TOKEN",
			},
			expected: []string{"MY_BEARER_TOKEN"},
		},
		{
			name: "oauth-client-credentials returns ClientIDRef and ClientSecretRef",
			auth: &AuthDefinition{
				Strategy:        AuthStrategyOAuthClientCreds,
				TokenURL:        "https://auth.example.com/oauth/token",
				ClientIDRef:     "MY_CLIENT_ID",
				ClientSecretRef: "MY_CLIENT_SECRET",
				HeaderName:      "api-key",
			},
			expected: []string{"MY_CLIENT_ID", "MY_CLIENT_SECRET"},
		},
		{
			name: "oauth with only ClientIDRef returns just that",
			auth: &AuthDefinition{
				Strategy:    AuthStrategyOAuthClientCreds,
				ClientIDRef: "MY_CLIENT_ID",
			},
			expected: []string{"MY_CLIENT_ID"},
		},
		{
			name: "empty strategy with Secret treated like api-key/bearer",
			auth: &AuthDefinition{
				Secret: "SOME_SECRET",
			},
			expected: []string{"SOME_SECRET"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.auth.RequiredSecretNames()
			assert.Equal(t, tt.expected, result, "RequiredSecretNames() should return expected secrets")
		})
	}
}
