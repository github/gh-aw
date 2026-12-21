package lint

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHardcodedContainerCredentialsExpressionObject(t *testing.T) {
	source := contractJob + "    container:\n      credentials: '${{ fromJSON(secrets.REGISTRY_CREDENTIALS) }}'\n" + contractSafeSteps
	for _, target := range []ASTTargets{ActionsAST, AWAST} {
		input := ruleContractInput(t, source, target, false)
		runner, err := Default().Select("hardcoded-container-credentials")
		require.NoError(t, err)
		diagnostics, err := runner.Run(context.Background(), input)
		require.NoError(t, err)
		assert.Empty(t, diagnostics)
	}
}

func TestHardcodedContainerCredentialsDollarLiteral(t *testing.T) {
	source := contractJob + "    container:\n      credentials:\n        username: '${{ secrets.REGISTRY_USERNAME }}'\n        password: 'pa$$word'\n" + contractSafeSteps
	for _, target := range []ASTTargets{ActionsAST, AWAST} {
		input := ruleContractInput(t, source, target, false)
		runner, err := Default().Select("hardcoded-container-credentials")
		require.NoError(t, err)
		diagnostics, err := runner.Run(context.Background(), input)
		require.NoError(t, err)
		require.Len(t, diagnostics, 1)
		assert.Equal(t, "jobs.check.container.credentials.password", diagnostics[0].Path)
	}
}

func TestHardcodedContainerCredentialsUsernameSuppression(t *testing.T) {
	source := contractJob + "    container:\n      credentials:\n        # gh-aw: ignore[hardcoded-container-credentials] -- Reviewed username\n        username: user\n        password: pass\n" + contractSafeSteps
	for _, target := range []ASTTargets{ActionsAST, AWAST} {
		input := ruleContractInput(t, source, target, false)
		runner, err := Default().Select("hardcoded-container-credentials")
		require.NoError(t, err)
		diagnostics, err := runner.Run(context.Background(), input)
		require.NoError(t, err)
		require.Len(t, diagnostics, 1)
		assert.Equal(t, "jobs.check.container.credentials.password", diagnostics[0].Path)
	}
}

func TestHardcodedServiceCredentials(t *testing.T) {
	tests := []struct {
		name        string
		credentials string
		wantPath    string
	}{
		{
			name: "secret references",
			credentials: "username: '${{ secrets.REDIS_USERNAME }}'\n" +
				"          password: '${{ secrets.REDIS_PASSWORD }}'\n",
		},
		{
			name:        "literal credentials",
			credentials: "username: redis-user\n          password: redis-password\n",
			wantPath:    "jobs.check.services.cache.credentials.username",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := contractJob + "    services:\n      cache:\n        image: redis:7\n        credentials:\n          " +
				tt.credentials + contractSafeSteps
			for _, target := range []ASTTargets{ActionsAST, AWAST} {
				input := ruleContractInput(t, source, target, false)
				runner, err := Default().Select("hardcoded-container-credentials")
				require.NoError(t, err)
				diagnostics, err := runner.Run(context.Background(), input)
				require.NoError(t, err)
				if tt.wantPath == "" {
					assert.Empty(t, diagnostics)
					continue
				}
				require.Len(t, diagnostics, 2)
				assert.ElementsMatch(t, []string{
					tt.wantPath,
					"jobs.check.services.cache.credentials.password",
				}, []string{diagnostics[0].Path, diagnostics[1].Path})
			}
		})
	}
}
