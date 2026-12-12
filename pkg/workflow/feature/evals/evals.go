// Package evals owns decoding and validation for the experimental BinEval
// evals workflow setting.
package evals

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var evalsLog = logger.New("workflow:evals_config")

// FieldName is the frontmatter key for BinEval evaluations.
const FieldName = "evals"

// MaxQuestions is the maximum number of binary questions supported in one
// Decisions request.
const MaxQuestions = 400

// Question represents a single binary evaluation question in a BinEval workflow.
// Questions share one Decisions request and receive YES, NO, or UNKNOWN choices.
type Question struct {
	ID       string `json:"id"`
	Question string `json:"question"`
}

// Config holds the decoded configuration for BinEval-style evaluations declared
// in workflow frontmatter. Its zero value means no evals are configured.
type Config struct {
	// Questions is the ordered list of binary evaluation questions.
	Questions []Question
	// Model is the Decisions-compatible model for the entire batch.
	// When empty, copilot/gpt-6-luna-decisions is used, subject to GH_AW_DEFAULT_EVALS_MODEL.
	Model string
	// RunsOn holds the raw runner override (string, []any, or map[string]any)
	// rendered to YAML by the compiler adapter.
	RunsOn any
}

// HasEvals reports whether the config contains at least one evaluation question.
func (c Config) HasEvals() bool {
	return len(c.Questions) > 0
}

// HasQuestion reports whether a question with id is declared.
func (c Config) HasQuestion(id string) bool {
	for _, q := range c.Questions {
		if q.ID == id {
			return true
		}
	}
	return false
}

// FindQuestion returns the question text for id, or an empty string if absent.
func (c Config) FindQuestion(id string) string {
	for _, q := range c.Questions {
		if q.ID == id {
			return q.Question
		}
	}
	return ""
}

// Decode decodes and validates a workflow's evals section.
// Absent or null values return the zero Config.
//
// Supported forms:
//
//	# Shorthand — plain list
//	evals:
//	  - id: builds
//	    question: Does the generated code compile?
//
//	# Extended — object with questions list and optional model/runs-on
//	evals:
//	  questions:
//	    - id: builds
//	      question: Does the generated code compile?
//	  model: copilot/gpt-6-luna-decisions
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}

	var cfg Config

	switch v := section.(type) {
	case []any:
		questions, err := decodeQuestions(v)
		if err != nil {
			return Config{}, fmt.Errorf("evals: %w", err)
		}
		cfg.Questions = questions

	case map[string]any:
		if questionsRaw, ok := v["questions"]; ok {
			questionsList, ok := questionsRaw.([]any)
			if !ok {
				return Config{}, fmt.Errorf("evals.questions must be a list of question objects, got %T. Example:\nevals:\n  questions:\n    - id: readme\n      question: Does the README explain setup?", questionsRaw)
			}
			questions, err := decodeQuestions(questionsList)
			if err != nil {
				return Config{}, fmt.Errorf("evals.questions: %w", err)
			}
			cfg.Questions = questions
		}

		if modelRaw, ok := v["model"]; ok {
			modelStr, ok := modelRaw.(string)
			if !ok {
				return Config{}, fmt.Errorf("evals.model must be a string, got %T. Example:\nevals:\n  model: copilot/gpt-6-luna-decisions", modelRaw)
			}
			cfg.Model = strings.TrimSpace(modelStr)
		}

		if runsOnRaw, ok := v["runs-on"]; ok && runsOnRaw != nil {
			cfg.RunsOn = runsOnRaw
		}

	default:
		return Config{}, errors.New("evals must be a list of questions or an object with a questions list. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?")
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	evalsLog.Printf("Parsed %d eval definitions (Decisions model: %q)", len(cfg.Questions), cfg.Model)
	return cfg, nil
}

// Validate checks an explicitly configured evals section. The zero value is
// valid for absent settings but does not pass this check.
func (c Config) Validate() error {
	if len(c.Questions) == 0 {
		return errors.New("evals requires at least one question when configured. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?")
	}
	if len(c.Questions) > MaxQuestions {
		return errors.New("evals supports at most 400 questions in one Decisions request. Reduce the question list to 400 or fewer")
	}

	seen := make(map[string]struct{}, len(c.Questions))
	for i, q := range c.Questions {
		switch q.ID {
		case constants.RoutingJudgeQualityID, constants.RoutingJudgeEnvironmentID:
			return fmt.Errorf("evals id %q is reserved for adaptive routing's built-in judge", q.ID)
		}
		if _, dup := seen[q.ID]; dup {
			return fmt.Errorf("evals has a duplicate id %q at index %d. Use a unique 'id' for each question. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?\n  - id: security\n    question: Are secrets handled safely?", q.ID, i)
		}
		seen[q.ID] = struct{}{}

		if strings.TrimSpace(q.Question) == "" {
			return fmt.Errorf("evals question for id %q must be non-empty. Example:\nevals:\n  - id: %s\n    question: Does the README explain setup?", q.ID, q.ID)
		}
	}
	return nil
}

func decodeQuestions(items []any) ([]Question, error) {
	defs := make([]Question, 0, len(items))
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("evals item %d must be an object with 'id' and 'question' fields, got a different type. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?", i)
		}
		def, err := decodeQuestion(m, i)
		if err != nil {
			return nil, err
		}
		defs = append(defs, def)
	}
	return defs, nil
}

func decodeQuestion(m map[string]any, idx int) (Question, error) {
	idRaw, hasID := m["id"]
	questionRaw, hasQuestion := m["question"]

	if !hasID {
		return Question{}, fmt.Errorf("evals item %d is missing the required 'id' field. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?", idx)
	}
	if !hasQuestion {
		return Question{}, fmt.Errorf("evals item %d is missing the required 'question' field. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?", idx)
	}

	id, ok := idRaw.(string)
	if !ok || strings.TrimSpace(id) == "" {
		return Question{}, fmt.Errorf("evals item %d has an 'id' that is not a non-empty string. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?", idx)
	}

	question, ok := questionRaw.(string)
	if !ok || strings.TrimSpace(question) == "" {
		return Question{}, fmt.Errorf("evals item %d has a 'question' that is not a non-empty string. Example:\nevals:\n  - id: readme\n    question: Does the README explain setup?", idx)
	}

	if _, ok := m["model"]; ok {
		return Question{}, fmt.Errorf("evals question %q cannot override the model: all questions share one Decisions request. Set evals.model for the entire batch", id)
	}

	return Question{
		ID:       strings.TrimSpace(id),
		Question: strings.TrimSpace(question),
	}, nil
}
