package cli

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
)

type ParallelExperimentCounts struct {
	Configured int `json:"configured"`
	Admitted   int `json:"admitted"`
	Executed   int `json:"executed"`
	Completed  int `json:"completed"`
	Failed     int `json:"failed"`
	Skipped    int `json:"skipped"`
}

type ParallelExperimentState struct {
	Version   int                                            `json:"version"`
	TotalRuns int                                            `json:"total_runs"`
	Counts    map[string]map[string]ParallelExperimentCounts `json:"counts"`
}

type ParallelExperimentVariantStats struct {
	Name       string `json:"name"`
	Variant    string `json:"variant"`
	Configured int    `json:"configured"`
	Admitted   int    `json:"admitted"`
	Executed   int    `json:"executed"`
	Completed  int    `json:"completed"`
	Failed     int    `json:"failed"`
	Skipped    int    `json:"skipped"`
}

func emptyParallelExperimentState() *ParallelExperimentState {
	return &ParallelExperimentState{Version: 1, Counts: map[string]map[string]ParallelExperimentCounts{}}
}

func parseParallelExperimentState(data []byte) *ParallelExperimentState {
	var state ParallelExperimentState
	if err := json.Unmarshal(data, &state); err != nil || state.Version != 1 || state.TotalRuns < 0 || state.Counts == nil {
		return emptyParallelExperimentState()
	}
	for _, variants := range state.Counts {
		for _, counts := range variants {
			if counts.Configured < 0 || counts.Admitted < 0 || counts.Executed < 0 ||
				counts.Completed < 0 || counts.Failed < 0 || counts.Skipped < 0 {
				return emptyParallelExperimentState()
			}
		}
	}
	return &state
}

func readLocalParallelExperimentState(ref string) *ParallelExperimentState {
	objectArg, err := buildSafeGitShowObjectArg(ref, "parallel.json")
	if err != nil {
		experimentsLog.Printf("Skipping unsafe git show argument (ref=%q file=%q): %v", ref, "parallel.json", err)
		return emptyParallelExperimentState()
	}
	cmd := exec.Command("git", "show", objectArg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		experimentsLog.Printf("Could not read optional local parallel experiment state on %s (%d bytes of output): %v", ref, len(out), err)
		return emptyParallelExperimentState()
	}
	return parseParallelExperimentState(out)
}

func readRemoteParallelExperimentState(repoOverride, branchName string) *ParallelExperimentState {
	decoded, err := readRemoteRepoBranchFile(repoOverride, branchName, "parallel.json", "")
	if err != nil {
		experimentsLog.Printf("Could not read optional parallel experiment state on %s: %v", branchName, err)
		return emptyParallelExperimentState()
	}
	return parseParallelExperimentState(decoded)
}

func parallelExperimentStats(state *ParallelExperimentState) []ParallelExperimentVariantStats {
	var stats []ParallelExperimentVariantStats
	for name, variants := range state.Counts {
		for variant, counts := range variants {
			stats = append(stats, ParallelExperimentVariantStats{
				Name: name, Variant: variant,
				Configured: counts.Configured, Admitted: counts.Admitted, Executed: counts.Executed,
				Completed: counts.Completed, Failed: counts.Failed, Skipped: counts.Skipped,
			})
		}
	}
	slices.SortFunc(stats, func(a, b ParallelExperimentVariantStats) int {
		if order := strings.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return strings.Compare(a.Variant, b.Variant)
	})
	return stats
}

func experimentInfoWithParallelState(workflowID, branchName string, state *ExperimentState, parallel *ParallelExperimentState) ExperimentInfo {
	info := experimentInfoFromState(workflowID, branchName, state)
	if parallel == nil {
		return info
	}
	info.ParallelRuns = parallel.TotalRuns
	for _, variants := range parallel.Counts {
		for _, counts := range variants {
			info.ParallelExecutions += counts.Executed
		}
	}
	return info
}

func experimentDetailsWithParallelState(workflowID, branchName string, state *ExperimentState, parallel *ParallelExperimentState) *ExperimentDetails {
	details := experimentDetailsFromState(workflowID, branchName, state)
	if parallel != nil {
		details.ParallelRuns = parallel.TotalRuns
		details.ParallelExperiments = parallelExperimentStats(parallel)
	}
	return details
}
