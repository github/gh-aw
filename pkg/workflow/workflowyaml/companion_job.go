package workflowyaml

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/token"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

type JobEntry [2]string

type CompanionJob struct {
	ID, Name, Needs, Condition, Runner string
	Timeout                            int
	Concurrency                        string
	Reason, Schedule                   string
	SpaceBeforeSteps                   bool
	ConditionFirst                     bool
	Permissions, Outputs               []JobEntry
	// A group keeps adjacent steps together without an intervening blank line.
	Groups [][]actions.Step
}

func (j *CompanionJob) Add(steps ...actions.Step) {
	j.Groups = append(j.Groups, steps)
}

func (j CompanionJob) Write(b *strings.Builder) error {
	fmt.Fprintf(b, "  %s:\n", j.ID)
	field := func(key, value string) {
		fmt.Fprintf(b, "    %s: %s\n", key, value)
	}
	entries := func(key string, values []JobEntry) {
		fmt.Fprintf(b, "    %s:\n", key)
		for _, entry := range values {
			fmt.Fprintf(b, "      %s: %s\n", entry[0], entry[1])
		}
	}
	if j.ConditionFirst {
		field("if", "${{ "+j.Condition+" }}")
	}
	if j.Name != "" {
		field("name", j.Name)
	}
	if j.Needs != "" {
		field("needs", j.Needs)
	}
	if j.Condition != "" && !j.ConditionFirst {
		field("if", "${{ "+j.Condition+" }}")
	}
	field("runs-on", j.Runner)
	if j.Timeout != 0 {
		field("timeout-minutes", strconv.Itoa(j.Timeout))
	}
	if j.Concurrency != "" {
		entries("concurrency", []JobEntry{{"group", j.Concurrency}, {"cancel-in-progress", "true"}})
	}
	if j.Reason != "" {
		for line := range strings.SplitSeq(j.Reason, "\n") {
			fmt.Fprintf(b, "    # %s\n", line)
		}
	}
	if len(j.Permissions) > 0 {
		entries("permissions", j.Permissions)
	}
	if len(j.Outputs) > 0 {
		entries("outputs", j.Outputs)
	}
	if j.Schedule != "" {
		fmt.Fprintf(b, "    # Runs on schedule: %s\n", j.Schedule)
	}
	if j.SpaceBeforeSteps {
		b.WriteByte('\n')
	}
	entries("steps", nil)
	for i, group := range j.Groups {
		if i > 0 {
			b.WriteByte('\n')
		}
		for _, step := range group {
			fields, err := actions.LowerStep(step, actions.JobID(j.ID), &actions.Workflow{})
			if err != nil {
				return fmt.Errorf("%s: %w", j.ID, err)
			}
			text, err := actions.RenderStep(step, fields)
			if err != nil {
				return fmt.Errorf("%s: %w", j.ID, err)
			}
			b.WriteString(text)
		}
	}
	return nil
}

func CompanionScalar(value string) string {
	_, numberErr := strconv.ParseFloat(value, 64)
	if numberErr == nil || token.IsNeedQuoted(value) || strings.ContainsAny(value, "\r\n\t\u0085\u2028\u2029") || strings.HasPrefix(value, "? ") || value == "?" {
		return strconv.Quote(value)
	}
	return value
}

func CompanionRunner(labels repoconfig.RunsOnValue, fallback string) string {
	if len(labels) > 1 {
		return FormatRunsOn(labels, fallback)
	}
	return CompanionScalar(FormatRunsOn(labels, fallback))
}
