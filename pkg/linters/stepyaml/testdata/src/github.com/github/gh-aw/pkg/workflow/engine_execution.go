package workflow // want "remove 1 stale.*job removed.go"

import "github.com/github/gh-aw/pkg/workflow/jobsteps"

func legacySteps(lines []string) { jobsteps.LegacyText(lines, nil) }
