package jobsteps

import (
	"fmt"
	"iter"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func (job *List) CheckAgentUploads(redact func(string), upload func(string, []string)) error {
	if job.err != nil {
		return job.err
	}
	for _, s := range job.steps {
		name, _ := s.fields["name"].(string)
		if s.agentUpload {
			with, _ := s.fields["with"].(map[string]any)
			paths, ok := with["path"].(string)
			if !ok {
				return fmt.Errorf("missing upload paths for %q", name)
			}
			upload(name, strings.Split(strings.TrimSuffix(paths, "\n"), "\n"))
		} else if s.redaction {
			redact(name)
		}
	}
	return nil
}

func visitStrings(value any, visit func(string)) {
	switch v := value.(type) {
	case string:
		visit(v)
	case map[string]string:
		for key, item := range v {
			visit(key)
			visit(item)
		}
	case []any:
		for _, item := range v {
			visitStrings(item, visit)
		}
	case map[string]any:
		for key, item := range v {
			visit(key)
			visitStrings(item, visit)
		}
	}
}

func (job *List) InterpolationReferences() [][]string {
	var paths [][]string
	for _, step := range job.steps {
		visitStrings(step.fields, func(text string) { paths = append(paths, conditions.InterpolationReferences(text)...) })
	}
	return paths
}

func (job *List) DuplicateName() (string, int, int) {
	// Track seen steps to detect duplicates
	seen := make(map[string]int)

	position := 0
	for _, step := range job.steps {
		if step.internal {
			continue
		}
		i := position
		stepName, _ := step.fields["name"].(string)
		position++
		if stepName == "" {
			// Steps without names can't be checked for duplicates
			continue
		}

		if firstIndex, exists := seen[stepName]; exists {
			return stepName, firstIndex, i
		}

		seen[stepName] = i
	}
	return "", 0, 0
}

var yamlAssignmentPattern = regexp.MustCompile(`^\s*[A-Za-z0-9_.-]+:\s*`)

func consumesOutput(text, stepID string) bool {
	spans, _ := actionslanguageservice.ExtractExpressions(text)
	for _, span := range spans {
		lineStart := strings.LastIndex(text[:span.Start], "\n") + 1
		// A field already supplies the assignment on its first line. Keep
		// ignoring free-form lines in multiline scripts and prompts.
		if lineStart != 0 && !yamlAssignmentPattern.MatchString(text[lineStart:span.Start]) {
			continue
		}
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err != nil {
			continue
		}
		if referencesOutput(actionslanguageservice.References(expression), stepID) {
			return true
		}
	}

	return false
}

func referencesOutput(paths [][]string, id string) bool {
	for _, path := range paths {
		if len(path) >= 4 && strings.EqualFold(path[0], "steps") && path[1] == id && strings.EqualFold(path[2], "outputs") {
			return true
		}
	}
	return false
}

type TokenUse struct {
	ID                          string
	Declared, DeclaredBeforeUse bool
}

func (job *List) TokenUses(ids []string) iter.Seq[TokenUse] {
	return func(yield func(TokenUse) bool) {
		for _, id := range ids {
			declared, use := -1, -1
			for i, step := range job.steps {
				if declared < 0 && step.fields["id"] == id {
					declared = i
				}
				for key, value := range step.fields {
					if key == "run" || use >= 0 {
						continue
					}
					visitStrings(value, func(text string) {
						if strings.Contains(text, "${{") && consumesOutput(text, id) {
							use = i
						}
					})
				}
			}
			if use < 0 {
				continue
			}
			if !yield(TokenUse{ID: id, Declared: declared >= 0, DeclaredBeforeUse: declared >= 0 && declared < use}) {
				return
			}
		}
	}
}
