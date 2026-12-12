// Package skipifdecision owns decoding, validation, and run-phase gating for
// the experimental skip-if-decision workflow setting.
package skipifdecision

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const maxQuestions = 64

var errInvalidList = errors.New("skip-if-decision must be a list of at most 64 questions. Example:\nskip-if-decision:\n  - Is there no actionable work remaining in @context/task.md?")

// RunKind identifies which execution phase is evaluating the skip-if-decision gate.
type RunKind string

const (
	RunKindAgent     RunKind = "agent"
	RunKindDetection RunKind = "detection"
	RunKindEvals     RunKind = "evals"
)

// Capabilities describes the workflow execution capabilities that constrain
// whether skip-if-decision can be enabled.
type Capabilities struct {
	FirewallEnabled         bool
	ProtectedSessionCapture bool
}

// Config holds decoded skip-if-decision questions for a workflow.
// Its zero value means no skip-if-decision gate is configured.
type Config struct {
	Questions []string
}

// EnabledFor reports whether the decision gate is active for the given run kind.
// Threat detection and eval runs always suppress the gate.
func (c Config) EnabledFor(kind RunKind) bool {
	return kind == RunKindAgent && len(c.Questions) > 0
}

// Decode decodes a workflow's skip-if-decision section and validates its
// question count, non-empty strings, and absence of Actions expressions.
// Passing nil (such as `skip-if-decision: null`) is rejected; callers should
// skip calling Decode when the frontmatter key is absent.
func Decode(section any) (Config, error) {
	items, ok := section.([]any)
	if !ok || len(items) > maxQuestions {
		return Config{}, errInvalidList
	}
	if len(items) == 0 {
		return Config{}, nil
	}
	questions := make([]string, 0, len(items))
	for index, item := range items {
		question, ok := item.(string)
		if !ok || strings.TrimSpace(question) == "" {
			return Config{}, fmt.Errorf("skip-if-decision question %d must be a non-empty string", index+1)
		}
		if strings.Contains(question, "${{") {
			return Config{}, fmt.Errorf("skip-if-decision question %d cannot contain Actions expressions: use runtime @file references for context", index+1)
		}
		questions = append(questions, question)
	}
	return Config{Questions: questions}, nil
}

// Resolve validates a decoded skip-if-decision configuration against the
// workflow's execution capabilities. Imports do not contribute to
// skip-if-decision.
func Resolve(cfg Config, caps Capabilities) (Config, error) {
	if len(cfg.Questions) == 0 {
		return Config{}, nil
	}
	if !caps.FirewallEnabled {
		return Config{}, errors.New("skip-if-decision requires the AWF agent sandbox: enable sandbox.agent or remove skip-if-decision")
	}
	if caps.ProtectedSessionCapture {
		return Config{}, errors.New("skip-if-decision is incompatible with protected-session-capture: the decision wrapper retains a capture descriptor and skipped invocations have no verified protected session; remove skip-if-decision or use an engine without protected-session-capture")
	}
	return Config{Questions: slices.Clone(cfg.Questions)}, nil
}
