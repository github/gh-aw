package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/permissions"
	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
)

var frontmatterLog = logger.New("workflow:frontmatter_extraction")

// indentYAMLLines adds indentation to all lines of a multi-line YAML string except the first
func (c *compilation) indentYAMLLines(yamlContent, indent string) string {
	if yamlContent == "" {
		return yamlContent
	}

	lines := strings.Split(yamlContent, "\n")
	if len(lines) <= 1 {
		return yamlContent
	}

	// First line doesn't get additional indentation
	var result strings.Builder
	result.WriteString(lines[0])
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "" {
			result.WriteString("\n" + indent + lines[i])
		} else {
			// Emit a bare newline for blank/whitespace-only lines so we don't
			// carry the surrounding indentation as trailing whitespace, which
			// yamllint flags as trailing-spaces.
			result.WriteString("\n")
		}
	}

	return result.String()
}

// extractTopLevelYAMLSection extracts a top-level YAML section from frontmatter
func (c *resolver) extractTopLevelYAMLSection(frontmatter map[string]any, key string) string {
	yamlStr := renderTopLevelYAMLSection(frontmatter, key)
	if yamlStr == "" {
		return ""
	}
	// Special handling for "on" section - comment out draft and fork fields from pull_request
	if key == "on" {
		yamlStr = c.commentOutProcessedFieldsInOnSection(yamlStr, frontmatter)
		// Add zizmor ignore comment if workflow_run trigger is present
		yamlStr = c.addZizmorIgnoreForWorkflowRun(yamlStr)
	}

	return yamlStr
}

func renderTopLevelYAMLSection(frontmatter map[string]any, key string) string {
	value, exists := frontmatter[key]
	if !exists {
		return ""
	}

	frontmatterLog.Printf("Extracting YAML section: %s", key)

	// Convert the value back to YAML format with field ordering
	var yamlBytes []byte
	var err error

	// Check if value is a map that we should order alphabetically
	if valueMap, ok := value.(map[string]any); ok {
		// For the "on" section, exclude gh-aw-specific keys that are processed
		// separately and must not appear in the compiled GitHub Actions workflow.
		// The "needs" key (on.needs) controls job dependency wiring and is invalid
		// as a top-level on: trigger key in GitHub Actions.
		if key == "on" {
			valueMap = excludeMapKeys(valueMap, "needs")
		}
		// Use OrderMapFields for alphabetical sorting (empty priority list = all alphabetical)
		orderedValue := OrderMapFields(valueMap, []string{})
		// Wrap the ordered value with the key using MapSlice
		wrappedData := yaml.MapSlice{{Key: key, Value: orderedValue}}
		marshalOptions := DefaultMarshalOptions
		if key == "on" || key == "services" {
			// Indent sequence items (e.g. schedule cron lists, event `types:`
			// arrays, and service `ports:` lists) under their parent key so that
			// yamllint's default indentation rule (indent-sequences: true) is
			// satisfied. Scoped to the `on:` and `services:` sections so that
			// custom `steps:` marshaling elsewhere is unaffected.
			marshalOptions = append(append([]yaml.EncodeOption{}, DefaultMarshalOptions...), yaml.IndentSequence(true))
		}
		yamlBytes, err = marshalYAMLWithImplicitMappingNulls(wrappedData, marshalOptions...)
		if err != nil {
			return ""
		}
	} else {
		// Use standard marshaling for non-map types
		marshalOptions := DefaultMarshalOptions
		if key == "on" || key == "services" {
			marshalOptions = append(append([]yaml.EncodeOption{}, DefaultMarshalOptions...), yaml.IndentSequence(true))
		}
		yamlBytes, err = marshalYAMLWithImplicitMappingNulls(map[string]any{key: value}, marshalOptions...)
		if err != nil {
			return ""
		}
	}

	yamlStr := string(yamlBytes)
	// Remove the trailing newline
	yamlStr = strings.TrimSuffix(yamlStr, "\n")

	// Post-process YAML to ensure cron expressions are quoted
	// The YAML library may drop quotes from cron expressions like "0 14 * * 1-5"
	// which causes validation errors since they start with numbers but contain spaces
	yamlStr = parser.QuoteCronExpressions(yamlStr)

	// For top-level env values, quote plain scalars containing ": " because YAML
	// treats this token sequence as a mapping separator in plain style.
	if key == "env" {
		yamlStr = quoteEnvValuesContainingColonSpace(yamlStr)
	}

	// Clean up quoted keys - replace "key": with key: at the start of a line
	// Don't unquote "on" key as it's a YAML boolean keyword and must remain quoted
	if key != "on" {
		yamlStr = UnquoteYAMLKey(yamlStr, key)
	}

	return yamlStr
}

func extractPermissions(frontmatter map[string]any) *Permissions {
	value, exists := frontmatter["permissions"]
	if !exists {
		return nil
	}
	perms := permissions.NewParserFromValue(value).ToPermissions()
	if scopes, ok := value.(map[string]any); ok {
		if scopes["all"] == "read" {
			// Resolve the same individual scopes that a job would receive.
			return perms.ForJob()
		}
		perms.ScopeErr = validatePermissionScopeNames(scopes)
	}
	return perms
}

// Keep the workflow_run filter separate as well: pre-activation cannot
// evaluate the merged expression when it depends on that job's own outputs.
func (c *resolver) extractIfCondition(frontmatter map[string]any) (ifExpr, conclusionCondition string, err error) {
	if value, exists := frontmatter["if"]; exists {
		if strValue, ok := value.(string); ok {
			// Strip "if: " prefix and ${{ }} wrapper to get a bare expression for safe merging
			ifExpr = conditions.StripExpressionWrapper(extractExpressionFromIfString(strValue))
			frontmatterLog.Printf("Extracted if condition from frontmatter: %s", ifExpr)
		}
	}

	// Merge any condition generated from on.deployment_status.state
	stateCondition, err := extractDeploymentStatusStateCondition(frontmatter)
	if err != nil {
		return "", "", err
	}
	if stateCondition != "" {
		frontmatterLog.Printf("Merging deployment_status state condition: %s", stateCondition)
		if ifExpr != "" {
			ifExpr = "(" + ifExpr + ") && (" + stateCondition + ")"
		} else {
			ifExpr = stateCondition
		}
	}

	// Merge any condition generated from on.workflow_run.conclusion
	conclusionCondition, err = extractWorkflowRunConclusionCondition(frontmatter)
	if err != nil {
		return "", "", err
	}
	if conclusionCondition != "" {
		frontmatterLog.Printf("Merging workflow_run conclusion condition: %s", conclusionCondition)
		if ifExpr != "" {
			ifExpr = "(" + ifExpr + ") && (" + conclusionCondition + ")"
		} else {
			ifExpr = conclusionCondition
		}
	}

	return ifExpr, conclusionCondition, nil
}

// extractExpressionFromIfString extracts the expression part from a string that might
// contain "if: expression" or just "expression", returning just the expression
func extractExpressionFromIfString(ifString string) string {
	if ifString == "" {
		return ""
	}

	// Check if the string starts with "if: " and strip it
	if strings.HasPrefix(ifString, "if: ") {
		expr := strings.TrimSpace(ifString[4:]) // Remove "if: " prefix
		frontmatterLog.Printf("Stripped 'if: ' prefix from if condition: %s", expr)
		return expr
	}

	// Return the string as-is (it's just the expression)
	return ifString
}
