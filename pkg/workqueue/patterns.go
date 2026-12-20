package workqueue

import "regexp"

// object is a decoded JSON object.
type object = map[string]any

// Patterns shared across the package.
var (
	canonicalRepositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	workerIDPattern            = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	forbiddenPathPattern       = regexp.MustCompile(`[\\\x00-\x1f\x7f]`)
	ansiPattern                = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	templateKeyPattern         = regexp.MustCompile(`\{(\w+)\}`)
)
