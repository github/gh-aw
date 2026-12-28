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
		if step.legacy != nil {
			for _, f := range step.legacy.fields {
				paths = append(paths, conditions.InterpolationReferences(f.prefix+f.value+f.suffix)...)
			}
			continue
		}
		visitStrings(step.fields, func(text string) { paths = append(paths, conditions.InterpolationReferences(text)...) })
	}
	return paths
}

// ExtractStepName extracts the step name from a YAML step string
// Returns empty string if no name is found
func ExtractStepName(stepYAML string) string {
	// Look for "name: " in the step YAML
	// Format is typically "      - name: Step Name" with various indentation
	lines := strings.SplitSeq(stepYAML, "\n")
	for line := range lines {
		trimmed := strings.TrimSpace(line)
		// Remove leading dash if present
		trimmed = strings.TrimPrefix(trimmed, "-")
		trimmed = strings.TrimSpace(trimmed)

		if after, ok := strings.CutPrefix(trimmed, "name:"); ok {
			// Extract the name value after "name:"
			name := strings.TrimSpace(after)
			// Remove quotes if present
			name = strings.Trim(name, "\"'")
			return name
		}
	}
	return ""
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
		if step.legacy != nil {
			position += step.legacy.fragmentCount
			stepName = step.legacy.diagnosticName
		} else {
			position++
		}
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

// DeclarationIndex returns the byte offset of the first step declaring
// `id: <stepID>` in the rendered job, or -1 when no such step exists.
func DeclarationIndex(jobYAML string, stepID string) int {
	//nolint:regexpdynamicpattern // The step id is escaped with regexp.QuoteMeta before compilation.
	pattern := regexp.MustCompile(`(?m)^\s*(?:-\s+)?id:\s*["']?` + regexp.QuoteMeta(stepID) + `["']?\s*$`)
	loc := pattern.FindStringIndex(jobYAML)
	if loc == nil {
		return -1
	}
	return loc[0]
}

// ConsumptionIndex returns the byte offset of the first place where the
// rendered job assigns a `${{ steps.<stepID>.outputs.* }}` expression to a YAML key (for
// example `token:`, `github-token:` or an env variable), or -1 when the job does not
// consume the step output. Free-form occurrences inside run scripts or prompt text are
// ignored so documentation-like content does not trigger false positives.
func ConsumptionIndex(jobYAML string, stepID string) int {
	return consumptionIndex(jobYAML, stepID, false)
}

func consumptionIndex(text, stepID string, fieldValue bool) int {
	spans, _ := actionslanguageservice.ExtractExpressions(text)
	for _, span := range spans {
		lineStart := strings.LastIndex(text[:span.Start], "\n") + 1
		// A field already supplies the assignment on its first line. Keep
		// ignoring free-form lines in multiline scripts and prompts.
		if (!fieldValue || lineStart != 0) && !yamlAssignmentPattern.MatchString(text[lineStart:span.Start]) {
			continue
		}
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err != nil {
			continue
		}
		if referencesOutput(actionslanguageservice.References(expression), stepID) {
			return lineStart
		}
	}

	return -1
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
				if step.legacy != nil {
					for _, f := range step.legacy.fields {
						if use < 0 && ConsumptionIndex(f.prefix+f.value+f.suffix, id) >= 0 {
							use = i
						}
					}
					continue
				}
				for key, value := range step.fields {
					if key == "run" || use >= 0 {
						continue
					}
					visitStrings(value, func(text string) {
						if strings.Contains(text, "${{") && consumptionIndex(text, id, true) >= 0 {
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
