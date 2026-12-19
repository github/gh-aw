package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var secretsValidationLog = logger.New("workflow:secrets_validation")

// secretsExpressionPattern matches GitHub Actions secrets expressions for jobs.secrets validation.
// Pattern matches: ${{ secrets.NAME }} or ${{ secrets.NAME1 || secrets.NAME2 }}
// This is the same pattern used in the github_token schema definition ($defs/github_token).
var secretsExpressionPattern = conditions.CredentialExpressionPattern(false, false, false)

// validateSecretsExpression validates that a value is a proper GitHub Actions secrets expression.
// Returns an error if the value is not in the format: ${{ secrets.NAME }} or ${{ secrets.NAME || secrets.NAME2 }}
// Note: This function intentionally does not accept the secret key name as a parameter to prevent
// CodeQL from detecting a data flow of sensitive information (secret key names) to logging or error outputs.
func validateSecretsExpression(value string) error {
	if !secretsExpressionPattern.MatchString(value) {
		secretsValidationLog.Printf("Invalid secret expression detected")
		return errors.New("invalid secrets expression: must be a GitHub Actions expression with secrets reference (e.g., '${{ secrets.MY_SECRET }}' or '${{ secrets.SECRET1 || secrets.SECRET2 }}')")
	}
	secretsValidationLog.Printf("Valid secret expression validated")
	return nil
}
