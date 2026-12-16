// This file provides utilities for compiling agentic workflows into GitHub Actions YAML.
//
// This file contains YAML marshaling utilities with deterministic field ordering,
// which is essential for GitHub Actions workflows to maintain readability and consistency.
//
// # Why Field Ordering Matters
//
// GitHub Actions workflows follow conventional field ordering that improves readability
// and aligns with GitHub's official documentation. While YAML and GitHub Actions don't
// technically require any specific field order, maintaining consistent ordering provides
// several benefits:
//
//   - Readability: Developers expect to see "name" first, followed by "on", then "jobs"
//   - Consistency: All workflows in a repository follow the same structure
//   - Diff-friendliness: Deterministic ordering makes git diffs more meaningful
//   - Maintainability: Easier to locate and update specific fields
//
// # The MapSlice Solution
//
// Go's built-in map type uses random iteration order for security reasons, which means
// marshaling a map[string]any to YAML produces non-deterministic field ordering.
// The goccy/go-yaml library provides yaml.MapSlice, which maintains insertion order:
//
//   - MapSlice is a slice of MapItem structs, each containing a Key and Value
//   - Fields appear in YAML in the exact order they're appended to the MapSlice
//   - This gives us full control over field ordering during marshaling
//
// # GitHub Actions Field Order Conventions
//
// This package follows GitHub Actions' conventional field ordering:
//
// Workflow-level fields (top to bottom):
//   - name: Workflow name (always first for easy identification)
//   - on: Trigger events (defines when the workflow runs)
//   - permissions: Workflow-level permissions
//   - env: Workflow-level environment variables
//   - defaults: Default settings for all jobs
//   - concurrency: Concurrency control settings
//   - jobs: Job definitions (the main content)
//
// Job-level fields (within each job):
//   - name: Job name
//   - runs-on: Runner specification
//   - permissions: Job-level permissions
//   - environment: Deployment environment
//   - if: Conditional execution
//   - needs: Job dependencies
//   - env: Job-level environment variables
//   - steps: Step definitions (the job's tasks)
//
// Step-level fields (within each step):
//   - name: Step name
//   - id: Step identifier
//   - if: Conditional execution
//   - uses: Action reference (for action steps)
//   - run: Command to run (for shell steps)
//   - with: Action inputs
//   - env: Step-level environment variables
//
// Event-specific and other nested fields are typically ordered alphabetically
// when no specific convention applies.
//
// # When to Use Ordered vs. Unordered Maps
//
// Use OrderMapFields/MarshalWithFieldOrder when:
//   - Creating top-level workflow structure (name, on, jobs)
//   - Defining job configurations
//   - Building step definitions
//   - Generating user-facing YAML that should be readable
//
// Use regular map marshaling when:
//   - Field order doesn't matter for readability
//   - Working with internal data structures not marshaled to YAML
//   - Performance is critical and ordering isn't needed
//
// # References
//
// GitHub Actions workflow syntax:
// https://docs.github.com/en/actions/using-workflows/workflow-syntax-for-github-actions
//
// GitHub Actions best practices:
// https://docs.github.com/en/actions/learn-github-actions/usage-limits-billing-and-administration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/goccy/go-yaml"
)

var yamlLog = logger.New("workflow:yaml")

// unquoteYAMLKeyCache caches compiled regexes for UnquoteYAMLKey by key name
var unquoteYAMLKeyCache sync.Map

// readWorkflowYAML reads and parses a trusted workflow YAML file path.
// The caller is responsible for repository-boundary validation (for example via
// findWorkflowFile/isPathWithinDir) before passing workflowPath.
func readWorkflowYAML(workflowPath string) (map[string]any, error) {
	yamlLog.Printf("Reading workflow YAML: %s", workflowPath)
	cleanPath := filepath.Clean(workflowPath)
	absPath, err := filepath.Abs(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve workflow path %s: %w", workflowPath, err)
	}

	content, err := os.ReadFile(absPath) // #nosec G304 -- Caller provides trusted path, and path is normalized/absolute-resolved above
	if err != nil {
		yamlLog.Printf("Failed to read workflow file %s: %v", workflowPath, err)
		return nil, fmt.Errorf("failed to read workflow file %s: %w", workflowPath, err)
	}

	var workflow map[string]any
	if err := yaml.Unmarshal(content, &workflow); err != nil {
		yamlLog.Printf("Failed to parse workflow file %s: %v", workflowPath, err)
		return nil, fmt.Errorf("failed to parse workflow file %s: %w", workflowPath, err)
	}

	yamlLog.Printf("Read workflow YAML: %s (%d bytes, %d top-level keys)", workflowPath, len(content), len(workflow))
	return workflow, nil
}

// UnquoteYAMLKey removes quotes from a YAML key at the start of a line.
//
// The YAML marshaler automatically adds quotes around YAML reserved words and keywords
// to prevent parsing ambiguity. For example, the word "on" is a YAML boolean value,
// so the marshaler outputs it as "on": to distinguish it from the boolean.
//
// However, GitHub Actions uses "on" as a top-level key for workflow triggers, and
// the Actions UI and documentation always show it unquoted. This function removes
// those quotes to match the conventional GitHub Actions syntax.
//
// The function only replaces quoted keys at the start of a line (optionally preceded
// by whitespace) to avoid incorrectly unquoting string values that happen to contain
// the same text. For example, description: "This is about on: something" would be
// left unchanged.
//
// Parameters:
//   - yamlStr: The YAML string to process
//   - key: The key to unquote (e.g., "on", "if", "true", "false")
//
// Returns:
//   - The YAML string with the specified key unquoted at line starts
//
// Example:
//
//	input := "\"on\":\n  push:\n    branches:\n      - main"
//	result := UnquoteYAMLKey(input, "on")
//	// result: "on:\n  push:\n    branches:\n      - main"
func UnquoteYAMLKey(yamlStr string, key string) string {
	yamlLog.Printf("Unquoting YAML key: %s", key)

	// Create a regex pattern that matches the quoted key at the start of a line
	// Pattern: (start of line or newline) + (optional whitespace) + quoted key + colon
	pattern := `(^|\n)([ \t]*)"` + regexp.QuoteMeta(key) + `":`

	// Use cached compiled regex to avoid recompiling on every call
	var re *regexp.Regexp
	if cached, ok := unquoteYAMLKeyCache.Load(key); ok {
		var typeOK bool
		re, typeOK = cached.(*regexp.Regexp)
		if !typeOK {
			unquoteYAMLKeyCache.Delete(key)
			re = compileUnquoteYAMLKeyPattern(pattern)
			if re == nil {
				return yamlStr
			}
			unquoteYAMLKeyCache.Store(key, re)
		}
	} else {
		re = compileUnquoteYAMLKeyPattern(pattern)
		if re == nil {
			return yamlStr
		}
		unquoteYAMLKeyCache.Store(key, re)
	}
	// Use ReplaceAllString with capture group references for a single-pass replacement.
	// ${1} = line start (^ or \n), ${2} = optional whitespace
	return re.ReplaceAllString(yamlStr, "${1}${2}"+key+":")
}

func compileUnquoteYAMLKeyPattern(pattern string) *regexp.Regexp {
	//nolint:regexpdynamicpattern // Keys are quoted before this helper is called and failures are handled.
	re, err := regexp.Compile(pattern)
	if err != nil {
		yamlLog.Printf("Failed to compile YAML key pattern: %v", err)
		return nil
	}
	return re
}

// UnquoteYAMLTopLevelKey removes quotes from a YAML key only when it appears
// at the very start of the YAML content.
//
// This intentionally leaves nested quoted keys unchanged.
// Example:
//
//	"on":
//	  push:
//
// becomes:
//
//	on:
//	  push:
//
// but:
//
//	parent:
//	  "on":
//
// remains unchanged.
func UnquoteYAMLTopLevelKey(yamlStr string, key string) string {
	quotedPrefix := `"` + key + `":`
	if strings.HasPrefix(yamlStr, quotedPrefix) {
		return key + ":" + yamlStr[len(quotedPrefix):]
	}
	return yamlStr
}

// MarshalWithFieldOrder marshals a map to YAML with fields in a specific order.
//
// This function ensures deterministic field ordering in the generated YAML by using
// yaml.MapSlice internally. Priority fields are emitted first in the order specified,
// then remaining fields are emitted alphabetically.
//
// This is the primary function used throughout the workflow compiler to generate
// user-facing YAML for GitHub Actions workflows. It ensures workflows follow the
// conventional GitHub Actions field ordering, making them more readable and consistent
// with GitHub's documentation.
//
// Parameters:
//   - data: A map of field names to values to marshal
//   - priorityFields: A slice of field names that should appear first, in order
//
// Returns:
//   - The marshaled YAML bytes with deterministic field ordering
//   - An error if marshaling fails
//
// The function uses the following YAML marshaling options:
//   - 2-space indentation (GitHub Actions standard)
//   - Literal block scalars for multiline strings (improves readability)
//
// Example:
//
//	data := map[string]any{
//	    "jobs": map[string]any{...},
//	    "name": "My Workflow",
//	    "on": map[string]any{...},
//	    "permissions": map[string]any{...},
//	}
//	// Generate YAML with conventional field order: name, on, permissions, jobs
//	yaml, err := MarshalWithFieldOrder(data, []string{"name", "on", "permissions", "jobs"})
//	// Result:
//	// name: My Workflow
//	// on: ...
//	// permissions: ...
//	// jobs: ...
func MarshalWithFieldOrder(data map[string]any, priorityFields []string) ([]byte, error) {
	yamlLog.Printf("Marshaling YAML with field order: %d priority fields", len(priorityFields))

	// Convert the map to an ordered MapSlice structure
	orderedData := OrderMapFields(data, priorityFields)

	// Marshal the ordered data with proper options for GitHub Actions
	return marshalYAMLWithOptions(orderedData, model.DefaultMarshalOptions...)
}

func OrderMapFields(data map[string]any, priorityFields []string) yaml.MapSlice {
	return model.OrderMapFields(data, priorityFields)
}

func prepareNestedMapValueForYAML(fieldName string, value any) any {
	return model.PrepareNestedMapValueForYAML(fieldName, value)
}

// formatYAMLValue formats a value for YAML output, quoting strings and rendering
// booleans/numbers as unquoted scalars.
func formatYAMLValue(value any) string {
	switch v := value.(type) {
	case string:
		// Quote strings if they contain special characters or look like non-string types
		if v == "true" || v == "false" || v == "null" {
			return fmt.Sprintf("'%s'", v)
		}
		// Check if it's a number
		if _, err := fmt.Sscanf(v, "%f", new(float64)); err == nil {
			return fmt.Sprintf("'%s'", v)
		}
		// Return as-is for simple strings, quote for complex ones
		return fmt.Sprintf("'%s'", v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(v)
	case int8:
		return strconv.Itoa(int(v))
	case int16:
		return strconv.Itoa(int(v))
	case int32:
		return strconv.Itoa(int(v))
	case int64:
		return strconv.FormatInt(v, 10)
	case uint:
		return strconv.FormatUint(uint64(v), 10)
	case uint8:
		return strconv.FormatUint(uint64(v), 10)
	case uint16:
		return strconv.FormatUint(uint64(v), 10)
	case uint32:
		return strconv.FormatUint(uint64(v), 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float32:
		return fmt.Sprintf("%v", v)
	case float64:
		return fmt.Sprintf("%v", v)
	default:
		// For other types, convert to string and quote
		return fmt.Sprintf("'%v'", v)
	}
}
