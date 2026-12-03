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
