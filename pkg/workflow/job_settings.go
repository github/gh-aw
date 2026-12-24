package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/workflow/model/engine"
)

type jobField struct {
	key   string
	value any
}

func (job *Job) writePlacement(b *strings.Builder) error {
	return job.writeFields(b,
		jobField{"runs-on", job.RunsOn},
		jobField{"strategy", job.Strategy},
		jobField{"environment", job.Environment},
		jobField{"container", job.Container},
		jobField{"services", job.Services},
		jobField{"defaults", job.Defaults})
}

func (job *Job) writeLimits(b *strings.Builder) error {
	var timeout any
	if job.TimeoutMinutesExpression != "" {
		timeout = job.TimeoutMinutesExpression
	} else if job.TimeoutMinutes > 0 {
		timeout = job.TimeoutMinutes
	}
	return job.writeFields(b,
		jobField{"concurrency", job.Concurrency},
		jobField{"timeout-minutes", timeout},
		jobField{"cancel-timeout-minutes", job.CancelTimeoutMinutes},
		jobField{"snapshot", job.Snapshot})
}

func (job *Job) writeFields(b *strings.Builder, fields ...jobField) error {
	for _, field := range fields {
		if field.value == nil {
			continue
		}
		if m, ok := field.value.(map[string]any); ok && m == nil {
			continue
		}
		text, err := job.formatField(field)
		if err != nil {
			return fmt.Errorf("rendering job %q field %s: %w", job.Name, field.key, err)
		}
		b.WriteString("    ")
		b.WriteString(text)
		if field.key == "runs-on" && job.RunnerComment != "" {
			b.WriteString(" # " + job.RunnerComment)
		}
		b.WriteByte('\n')
	}
	return nil
}

func (job *Job) formatField(field jobField) (string, error) {
	switch value := field.value.(type) {
	case string:
		if field.key == "environment" && job.quoteEnvironment {
			return field.key + ": " + strconv.Quote(value), nil
		}
		if field.key == "timeout-minutes" {
			if _, err := strconv.Atoi(value); err == nil {
				return field.key + ": " + value, nil
			}
		}
		return field.key + ": " + authorYAMLString(value), nil
	case engine.JobConcurrency:
		group := strconv.Quote(value.Group)
		if value.Expression {
			group = value.Group
		}
		text := field.key + ":\n      group: " + group
		if value.Cancel != nil {
			text += "\n      cancel-in-progress: " + strconv.FormatBool(*value.Cancel)
		}
		if value.Queue != "" {
			text += "\n      queue: " + authorYAMLString(value.Queue)
		}
		return text, nil
	}
	// Workflow runners and containers use indentless sequences; custom mappings keep
	// their separating blank line in the published lock format.
	if (field.key == "runs-on" && job.workflowRunner) || (field.key == "container" && !job.customFields) {
		return encodeJobField(field.key, field.value, DefaultMarshalOptions)
	}
	blank := job.customFields && (field.key == "services" || field.key == "container" || field.key == "concurrency")
	return formatIndentedYAMLField(field.key, field.value, !blank)
}

func formatIndentedYAMLField(fieldName string, value any, trimTrailingNewline bool) (string, error) {
	opts := append(append([]yaml.EncodeOption{}, DefaultMarshalOptions...), yaml.IndentSequence(true))
	text, err := encodeJobField(fieldName, value, opts)
	if err != nil {
		return "", err
	}
	if !trimTrailingNewline {
		text += "\n"
	}
	return text, nil
}

func encodeJobField(fieldName string, value any, opts []yaml.EncodeOption) (string, error) {
	encoded, err := marshalYAMLWithOptions(map[string]any{fieldName: value}, opts...)
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(strings.TrimSuffix(string(encoded), "\n"), "\n", "\n    ")
	return text, nil
}
