package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
)

// FeatureSlices holds resolved per-feature slice state on WorkflowData.
// Each field is a plain value whose zero value means not configured.
// Separate exported fields with blank lines to avoid gofmt rebase conflicts.
type FeatureSlices struct {
	SkipConditions skipconditions.Config
}
