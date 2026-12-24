package workflowyaml

import (
	"fmt"
	"strconv"
	"strings"
)

const WorkQueuePolicyChunkBytes = 12 * 1024

func WorkQueuePolicyJSONEnvironment(encoded string) []WorkQueueEnv {
	if len(encoded) <= WorkQueuePolicyChunkBytes {
		return []WorkQueueEnv{{"GH_AW_WORK_QUEUE_POLICY", encoded}}
	}
	chunks := SplitWorkQueuePolicyJSON(encoded)
	env := []WorkQueueEnv{{"GH_AW_WORK_QUEUE_POLICY_PARTS", strconv.Itoa(len(chunks))}}
	for index, chunk := range chunks {
		env = append(env, WorkQueueEnv{fmt.Sprintf("GH_AW_WORK_QUEUE_POLICY_%d", index), chunk})
	}
	return env
}

// Split only at JSON delimiters so Actions expressions and UTF-8 stay intact.
func SplitWorkQueuePolicyJSON(encoded string) []string {
	var chunks []string
	var chunk strings.Builder
	quoted, escaped := false, false
	for _, character := range encoded {
		chunk.WriteRune(character)
		if escaped {
			escaped = false
		} else if quoted && character == '\\' {
			escaped = true
		} else if character == '"' {
			quoted = !quoted
		}
		if chunk.Len() >= WorkQueuePolicyChunkBytes && !quoted && character == ',' {
			chunks = append(chunks, chunk.String())
			chunk.Reset()
		}
	}
	if chunk.Len() > 0 {
		chunks = append(chunks, chunk.String())
	}
	return chunks
}
