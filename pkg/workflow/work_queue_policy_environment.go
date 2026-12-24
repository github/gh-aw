package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

const workQueuePolicyChunkBytes = workflowyaml.WorkQueuePolicyChunkBytes

func splitWorkQueuePolicyJSON(encoded string) []string {
	return workflowyaml.SplitWorkQueuePolicyJSON(encoded)
}
