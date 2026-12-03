package lint

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/aw"
)

func HardcodedContainerCredentialsRule() Rule {
	return Rule{
		ID:          "hardcoded-container-credentials",
		Description: "Reject literal username and password values in container credentials blocks",
		Severity:    Error,
		Targets:     ActionsAST | AWAST,
		Check:       checkHardcodedContainerCredentials,
	}
}

func checkHardcodedContainerCredentials(ctx context.Context, input Input) ([]Diagnostic, error) {
	if err := integrityInput(ctx, input); err != nil {
		return nil, err
	}
	var diagnostics []Diagnostic
	var failures []error
	check := func(raw any, path string, source ASTTargets) {
		found, err := hardcodedContainerCredentials(raw, path)
		for index := range found {
			found[index].Source = source
		}
		diagnostics = append(diagnostics, found...)
		failures = append(failures, err)
	}
	checkServices := func(services map[string]any, path string, source ASTTargets) error {
		for _, name := range slices.Sorted(maps.Keys(services)) {
			if err := ctx.Err(); err != nil {
				return err
			}
			check(services[name], path+"."+name, source)
		}
		return nil
	}
	if input.Workflow != nil {
		for _, job := range input.Workflow.Jobs {
			if err := ctx.Err(); err != nil {
				return diagnostics, errors.Join(append(failures, err)...)
			}
			path := "jobs." + string(job.ID)
			check(job.Container, path+".container", ActionsAST)
			failures = append(failures, checkServices(job.Services, path+".services", ActionsAST))
		}
	} else {
		blocks, err := aw.ExecutionBlocks(ctx, input.Document)
		failures = append(failures, err)
		for _, block := range blocks {
			if err := ctx.Err(); err != nil {
				return diagnostics, errors.Join(append(failures, err)...)
			}
			check(block.Fields["container"], block.FieldPath("container"), AWAST)
			services, err := policyMapping(block.Fields["services"], block.FieldPath("services"))
			failures = append(failures, err)
			failures = append(failures, checkServices(services, block.FieldPath("services"), AWAST))
		}
	}
	return diagnostics, errors.Join(failures...)
}

func hardcodedContainerCredentials(raw any, path string) ([]Diagnostic, error) {
	if raw == nil {
		return nil, nil
	}
	fields, ok := raw.(map[string]any)
	if !ok {
		return nil, nil
	}
	credentials, ok := fields["credentials"]
	if !ok {
		return nil, nil
	}
	if expression, ok := credentials.(string); ok && strings.Contains(expression, "${{") {
		return nil, nil
	}
	credentialFields, ok := credentials.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("hardcoded-container-credentials requires a credential map at %s", path+".credentials")
	}
	var diagnostics []Diagnostic
	for _, key := range []string{"username", "password"} {
		value, exists := credentialFields[key]
		if exists && isLiteralCredential(value) {
			diagnostics = append(diagnostics, Diagnostic{
				Path:    path + ".credentials." + key,
				Message: "Container credentials use literal values; reference secrets or environment variables instead",
			})
		}
	}
	return diagnostics, nil
}

func isLiteralCredential(value any) bool {
	stringValue, ok := value.(string)
	if !ok {
		return false
	}
	trimmed := strings.TrimSpace(stringValue)
	if trimmed == "" {
		return false
	}
	if strings.Contains(trimmed, "${{") {
		return false
	}
	return true
}
