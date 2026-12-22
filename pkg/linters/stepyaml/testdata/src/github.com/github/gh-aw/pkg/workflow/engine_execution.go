package workflow

import "github.com/github/gh-aw/pkg/workflow/jobsteps"

func legacySteps(lines []string) { jobsteps.LegacyText(lines, nil) }
