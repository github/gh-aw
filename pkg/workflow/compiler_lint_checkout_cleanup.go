package workflow

import (
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

func (c *Compiler) artipackedCheckoutLintPaths(graph *actions.Workflow) (map[string]struct{}, error) {
	paths := make(map[string]struct{})
	for _, job := range graph.Jobs {
		switch string(job.ID) {
		case string(constants.AgentJobName), string(constants.SafeOutputsJobName):
		default:
			continue
		}
		assembled, ok := c.jobManager.GetJob(string(job.ID))
		if !ok || len(assembled.checkoutStepStarts) == 0 {
			continue
		}
		owned := assembled.emittedCheckoutOrigins
		// Post-render passes may edit fields but must not reorder or replace
		// steps. Never apply positional exemptions to a different sequence.
		if len(owned) != len(job.Steps) {
			return nil, fmt.Errorf("checkout origins do not align with emitted steps in job %q", job.ID)
		}
		for i, step := range job.Steps {
			raw, ok := step.(actions.RawStep)
			if owned[i] == 0 || !ok { //nolint:uncheckedsliceindex // The sequence lengths match.
				continue
			}
			uses, _ := raw.Fields["uses"].(string)
			with, _ := raw.Fields["with"].(map[string]any)
			if !strings.HasPrefix(uses, "actions/checkout@") || with["persist-credentials"] != true {
				continue
			}
			if job.ID == actions.JobID(constants.AgentJobName) &&
				(!checkoutWithinCleanupDiscovery(with) || i+1 >= len(owned) || owned[i+1] == 0 || !isVerifiedCheckoutCleanup(job.Steps[i+1])) { //nolint:uncheckedsliceindex // The next step is checked against both sequence lengths.
				continue
			}
			paths[fmt.Sprintf("jobs.%s.steps[%d].with.persist-credentials", job.ID, i)] = struct{}{}
		}
	}
	return paths, nil
}

func isVerifiedCheckoutCleanup(step actions.Step) bool {
	raw, ok := step.(actions.RawStep)
	// Reject any extra fields (such as if, shell, or continue-on-error).
	return ok && len(raw.Fields) == 2 &&
		raw.Fields["name"] == checkoutCredentialsCleanupName && raw.Fields["run"] == checkoutCredentialsCleanupRun
}

func checkoutWithinCleanupDiscovery(with map[string]any) bool {
	value, present := with["path"]
	if !present {
		return true
	}
	checkoutPath, literal := value.(string)
	if !literal || strings.Contains(checkoutPath, "${{") || strings.ContainsAny(checkoutPath, ":\\\r\n") {
		return false
	}
	checkoutPath = strings.TrimSpace(checkoutPath)
	if checkout.ValidatePath(checkoutPath) != nil {
		return false
	}
	// Both scripts find regular .git/config files at maxdepth 15 from the
	// workspace. Reserve two components for .git/config; backslashes above
	// remain unproven because their separator semantics depend on the platform.
	cleaned := path.Clean(checkoutPath)
	return cleaned == "." || strings.Count(cleaned, "/")+1 <= 13
}
