package workqueue

import "regexp"

// object is a decoded JSON object.
type object = map[string]any

// Patterns shared across the package (runtime.tsp RuntimePatterns).
var (
	workerIDPattern = regexp.MustCompile(runtimePatternWorkerID)
)
