package jobsteps

import (
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var secretMaskingLog = logger.New("workflow:secret_masking")

// secretsPrefix is the literal string used to locate secret references.
// Pattern (informational): `secrets\.([A-Z][A-Z0-9_]*)`
const secretsPrefix = "secrets."

var secretLog = logger.New("workflow:secret_extraction")

// CollectSecretReferences extracts all secret references from the workflow YAML
// This scans for patterns like ${{ secrets.SECRET_NAME }} or secrets.SECRET_NAME
func CollectSecretReferences(yamlContent string) []string {
	secretMaskingLog.Printf("Scanning workflow YAML (%d bytes) for secret references", len(yamlContent))
	secretsMap := make(map[string]struct {
	})

	// Walk through the content looking for every occurrence of "secrets."
	// followed by an uppercase identifier [A-Z][A-Z0-9_]*.
	rest := yamlContent
	for {
		idx := strings.Index(rest, secretsPrefix)
		if idx == -1 {
			break
		}
		// Advance past "secrets."
		rest = rest[idx+len(secretsPrefix):]

		// First character of the name must be an uppercase letter
		first, _ := utf8.DecodeRuneInString(rest)
		if first < 'A' || first > 'Z' {
			continue
		}

		// Consume [A-Z0-9_]* for the rest of the name
		end := 1
		for i := range rest {
			if i == 0 {
				continue
			}
			c := rest[i]
			if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
				end = i + 1
				continue
			}
			end = i
			break
		}
		secretsMap[rest[:end]] = struct {
		}{}
		rest = rest[end:]
	}

	for name := range conditions.ExtractSecretsFromValue(yamlContent) {
		if name == strings.ToUpper(name) {
			secretsMap[name] = struct{}{}
		}
	}

	// Convert map to sorted slice for consistent ordering
	secrets := sliceutil.SortedKeys(secretsMap)

	secretMaskingLog.Printf("Found %d unique secret reference(s) in workflow", len(secrets))

	return secrets
}

func CollectDynamicSecretReferences(yamlContent string) []string {
	references := make(map[string]struct{})
	for _, reference := range ExtractDynamicSecretReferencesFromValue(yamlContent) {
		references[reference] = struct{}{}
	}
	return sliceutil.SortedKeys(references)
}

func ExtractDynamicSecretReferencesFromValue(value string) []string {
	spans, err := actionslanguageservice.ExtractExpressions(value)
	if err != nil {
		secretLog.Printf("Cannot scan complete expression value: %v", err)
	}
	references := make(map[string]struct{})
	for _, span := range spans {
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err != nil || expression == nil {
			continue
		}
		actionslanguageservice.Walk(expression, func(node *actionslanguageservice.Expression) bool {
			if node.Kind != "index" || node.Child(1).Kind == "literal" || node.Child(1).Kind == "star" {
				return true
			}
			path, ok := actionslanguageservice.Reference(node.Child(0))
			if !ok || len(path) != 1 || !strings.EqualFold(path[0], "secrets") {
				return true
			}
			references["${{ "+span.Content[node.Start:node.End]+" }}"] = struct{}{}
			return true
		})
	}
	return sliceutil.SortedKeys(references)
}

type References struct{ Static, Dynamic []string }

func ScanSecrets(text string) References {
	return References{CollectSecretReferences(text), CollectDynamicSecretReferences(text)}
}
func (job *List) Secrets(extra ...string) References {
	var values strings.Builder
	for _, text := range extra {
		values.WriteString(text)
		values.WriteByte('\n')
	}
	for _, s := range job.steps {
		if s.legacy != nil {
			for _, f := range s.legacy.fields {
				values.WriteString(f.prefix)
				values.WriteString(f.value)
				values.WriteString(f.suffix)
			}
		} else {
			visitStrings(s.fields, func(value string) { values.WriteString(value); values.WriteByte('\n') })
		}
	}
	return ScanSecrets(values.String())
}
