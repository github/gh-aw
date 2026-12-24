package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

const workQueuePolicyChunkBytes = workflowyaml.WorkQueuePolicyChunkBytes

func workQueuePolicyJSONEnvironment(encoded string) []string {
	var lines []string
	for _, entry := range workflowyaml.WorkQueuePolicyJSONEnvironment(encoded) {
		lines = append(lines, formatYAMLEnv("          ", entry.Key, entry.Value))
	}
	return lines
}
func splitWorkQueuePolicyJSON(encoded string) []string {
	return workflowyaml.SplitWorkQueuePolicyJSON(encoded)
}
