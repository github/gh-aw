package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/stringutil"
)

// runContainsSafeOutputType checks if a run's agent_output.json contains a specific safe output type
func runContainsSafeOutputType(runDir string, safeOutputType string, verbose bool) (bool, error) {
	logsOrchestratorLog.Printf("Checking run for safe output type: dir=%s, type=%s", runDir, safeOutputType)
	// Normalize the type for comparison (convert dashes to underscores)
	normalizedType := stringutil.NormalizeSafeOutputIdentifier(safeOutputType)

	// Look for agent_output.json in the run directory
	agentOutputPath := filepath.Join(runDir, constants.AgentOutputFilename.String())

	// Support both new flattened form and old directory form
	if stat, err := os.Stat(agentOutputPath); err != nil || stat.IsDir() {
		// Try old structure
		oldPath := filepath.Join(runDir, constants.AgentOutputArtifactName.String(), constants.AgentOutputArtifactName.String())
		if fileutil.FileExists(oldPath) {
			agentOutputPath = oldPath
		} else {
			// No agent_output.json found
			return false, nil
		}
	}

	// Read the file
	content, err := os.ReadFile(agentOutputPath)
	if err != nil {
		// File doesn't exist or can't be read
		return false, nil
	}

	// Parse the JSON
	var safeOutput struct {
		Items []json.RawMessage `json:"items"`
	}

	if err := json.Unmarshal(content, &safeOutput); err != nil {
		return false, fmt.Errorf("could not parse agent_output.json, expected valid JSON with an \"items\" array: %w", err)
	}

	// Check each item for the specified type
	for _, itemRaw := range safeOutput.Items {
		var item struct {
			Type string `json:"type"`
		}

		if err := json.Unmarshal(itemRaw, &item); err != nil {
			continue // Skip malformed items
		}

		// Normalize the item type for comparison
		normalizedItemType := stringutil.NormalizeSafeOutputIdentifier(item.Type)

		if normalizedItemType == normalizedType {
			return true, nil
		}
	}

	return false, nil
}

// inferWorkflowPathFromDisplayName derives a best-effort workflow file path from a
// workflow display name when the GitHub API returns an empty path for the run.
//
// The inference converts the display name to a kebab-case slug using the same
// character-replacement rules as the JS sanitizeWorkflowName helper, then wraps it
// in the conventional lock-file path:
//
//	"Auto-Triage Issues"  →  ".github/workflows/auto-triage-issues.lock.yml"
//	"CI Failure Doctor"   →  ".github/workflows/ci-failure-doctor.lock.yml"
//
// The result is a best-effort guess and may not exactly match the actual file when
// the workflow filename was chosen independently of its display name. It is only used
// when no authoritative path is available.
func inferWorkflowPathFromDisplayName(displayName string) string {
	if displayName == "" {
		return ""
	}
	// Match sanitizeWorkflowName.cjs: lowercase, replace :[\/\s] with "-",
	// replace other non-identifier chars with "-", preserve "." and "_".
	slug := stringutil.SanitizeName(displayName, &stringutil.SanitizeOptions{
		PreserveSpecialChars: []rune{'.', '_'},
		TrimHyphens:          true,
	})
	if slug == "" {
		return ""
	}
	return constants.WorkflowsDirSlash + slug + ".lock.yml"
}

// runHasDifcFilteredItems checks if a run's gateway logs contain any DIFC_FILTERED events.
// It parses the gateway logs (falling back to rpc-messages.jsonl when gateway.jsonl is absent)
// and returns true when at least one DIFC integrity- or secrecy-filtered event is present.
func runHasDifcFilteredItems(runDir string, verbose bool) (bool, error) {
	logsOrchestratorLog.Printf("Checking run for DIFC filtered items: dir=%s", runDir)

	gatewayMetrics, err := parseGatewayLogs(runDir, verbose)
	if err != nil {
		// No gateway log file present — not an error for workflows without MCP
		return false, nil
	}

	if gatewayMetrics == nil {
		return false, nil
	}

	return gatewayMetrics.TotalFiltered > 0, nil
}

// runHasEvals reports whether any invocation has evals results.
func runHasEvals(runDir string, verbose bool) bool {
	files, _ := findEvalsArtifacts(runDir)
	if len(files) > 0 {
		return true
	}
	if verbose {
		logsOrchestratorLog.Printf("No evals results found in: %s", runDir)
	}
	return false
}

// findEvalsArtifacts returns one results file per invocation and a not-evaluated
// marker, if present, to prevent branch fallback. A marker rules out both copies
// of that invocation's results (which can hold a routing verdict alone).
func findEvalsArtifacts(runDir string) (map[string]string, string) {
	evalsName := constants.EvalsArtifactName.String()
	usageName := constants.UsageArtifactName.String()
	resultName := constants.EvalsResultFilename.String()
	candidates := map[string][]string{
		"": {
			filepath.Join(runDir, resultName),
			filepath.Join(runDir, usageName, resultName),
			filepath.Join(runDir, evalsName, resultName),
		},
	}
	if entries, err := os.ReadDir(runDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			for _, name := range []string{evalsName, usageName} {
				if hash, ok := strings.CutSuffix(entry.Name(), "-"+name); ok && hash != "" {
					prefix := hash + "-"
					candidates[prefix] = append(candidates[prefix], filepath.Join(runDir, entry.Name(), resultName))
				}
			}
		}
	}
	files := map[string]string{}
	var marker string
	for prefix, paths := range candidates {
		if status := evalsNotEvaluatedMarker(runDir, prefix); status != "" {
			marker = status
			continue
		}
		for _, path := range paths {
			if fileutil.FileExists(path) {
				files[prefix] = path
				break
			}
		}
	}
	return files, marker
}

func evalsNotEvaluatedMarker(runDir, prefix string) string {
	statusName := constants.EvalsStatusFilename.String()
	evalsName := constants.EvalsArtifactName.String()
	candidates := []string{
		filepath.Join(runDir, prefix+evalsName, statusName),
		filepath.Join(runDir, prefix+constants.UsageArtifactName.String(), evalsName, statusName),
	}
	if prefix == "" {
		candidates = append(candidates, filepath.Join(runDir, statusName))
	}
	for _, candidate := range candidates {
		data, readErr := os.ReadFile(candidate)
		if readErr != nil {
			continue
		}
		var marker struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(data, &marker) == nil && marker.Status == "not_evaluated" {
			logsOrchestratorLog.Printf("Found evals not-evaluated marker at: %s", candidate)
			return candidate
		}
	}
	return ""
}
