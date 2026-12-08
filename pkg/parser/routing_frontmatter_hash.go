package parser

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// ComputeRoutingFrontmatterHash computes a frontmatter hash for adaptive-routing
// generations, excluding routing-only tier, goal, and learning settings while
// keeping task-defining configuration, model allow/block lists, and the
// compiler-resolved import graph (both frontmatter and prompt bodies).
func ComputeRoutingFrontmatterHash(
	frontmatterText, markdownBody string,
	parsedFrontmatter map[string]any,
	importedFiles []string,
	importedDocs map[string]string,
	resolvedImportFrontmatters map[string]map[string]any,
	baseDir string,
	cache *ImportCache,
	fileReader FileReader,
) (string, error) {
	frontmatterHashLog.Printf("Computing routing hash from parsed content (baseDir=%s)", baseDir)

	rawMain := normalizeFrontmatterText(frontmatterText)
	mainMap, mainDecoded := decodeRoutingFrontmatterMap(rawMain, WithFrontmatterImports(baseDir, cache))

	rawImportedFMs := make([]string, 0, len(importedDocs))
	normalizedImportedFMs := make([]string, 0, len(importedDocs))
	normalizedImportedBodies := make([]string, 0, len(importedDocs))
	for docPath, doc := range importedDocs {
		if strings.HasPrefix(docPath, BuiltinPathPrefix+"engines/") {
			continue
		}
		importFMText, importBody, err := extractFrontmatterAndBodyText(doc)
		if err != nil {
			return "", fmt.Errorf("extracting routing hash frontmatter from import %q: %w", docPath, err)
		}
		rawImport := normalizeFrontmatterText(importFMText)
		rawImportedFMs = append(rawImportedFMs, rawImport)
		importMap, importDecoded := decodeRoutingFrontmatterMap(rawImport)
		if !importDecoded {
			importMap, importDecoded = resolvedImportFrontmatters[docPath]
		}
		normalizedImportedFMs = append(normalizedImportedFMs, serializeRoutingFrontmatter(rawImport, importMap, importDecoded))
		if body := normalizeFrontmatterText(importBody); body != "" {
			normalizedImportedBodies = append(normalizedImportedBodies, body)
		}
	}

	if err := validateFrontmatterHashInputSize(rawMain, rawImportedFMs); err != nil {
		return "", err
	}

	canonical := make(map[string]any)
	canonical["frontmatter-text"] = serializeRoutingFrontmatter(rawMain, mainMap, mainDecoded)

	var sortedImports []string
	for _, imp := range importedFiles {
		if !strings.HasPrefix(imp, BuiltinPathPrefix+"engines/") {
			sortedImports = append(sortedImports, imp)
		}
	}
	if len(sortedImports) > 0 {
		slices.Sort(sortedImports)
		canonical["imports"] = sortedImports
	}
	if len(normalizedImportedFMs) > 0 {
		slices.Sort(normalizedImportedFMs)
		canonical["imported-frontmatters"] = strings.Join(normalizedImportedFMs, "\n---\n")
	}
	if len(normalizedImportedBodies) > 0 {
		slices.Sort(normalizedImportedBodies)
		canonical["imported-bodies"] = strings.Join(normalizedImportedBodies, "\n---\n")
	}

	if parseBoolFromFrontmatter(parsedFrontmatter, "inlined-imports") {
		if fullBody := normalizeFrontmatterText(markdownBody); fullBody != "" {
			canonical["body-text"] = fullBody
		}
	} else {
		expressions := extractRelevantTemplateExpressions(markdownBody)
		expressions = mergeSortedUniqueStrings(expressions, collectRuntimeImportTemplateExpressions(frontmatterText, markdownBody, baseDir, fileReader))
		if len(expressions) > 0 {
			canonical["template-expressions"] = expressions
		}
	}

	canonicalJSON := marshalSorted(canonical)
	hash := sha256.Sum256([]byte(canonicalJSON))
	return hex.EncodeToString(hash[:]), nil
}

func decodeRoutingFrontmatterMap(rawNormalized string, options ...FrontmatterOption) (map[string]any, bool) {
	if rawNormalized == "" {
		return nil, true
	}
	sanitized := strings.ReplaceAll(rawNormalized, "\u00A0", " ")
	var fm map[string]any
	err := yaml.Unmarshal([]byte(sanitized), &fm)
	if err == nil {
		return fm, true
	}
	if len(options) == 0 {
		return nil, false
	}
	resolved, _, constErr := parseFrontmatterWithConstants(sanitized, options, err)
	if constErr == nil {
		return resolved, true
	}
	return nil, false
}

func serializeRoutingFrontmatter(rawNormalized string, fm map[string]any, decoded bool) string {
	if !decoded {
		return rawNormalized
	}
	if len(fm) == 0 {
		return "{}"
	}
	cloned := maps.Clone(fm)
	stripRoutingOnlyFrontmatter(cloned)
	return marshalSorted(cloned)
}

func isExactRouterModelValue(model string) bool {
	switch strings.TrimSpace(model) {
	case "router", "router/economy", "router/balanced", "router/robust":
		return true
	default:
		return false
	}
}

// stripRoutingOnlyFrontmatter removes routing-tier, goal, and learning settings
// from a cloned frontmatter map without mutating any shared YAML anchor maps.
// Legacy engine.model-routing keeps its key (as an empty map when goal/mode are
// stripped) so removing a local block that masks an imported allowed-models list
// still changes the routing generation hash.
func stripRoutingOnlyFrontmatter(fm map[string]any) {
	if model, ok := fm["model"].(string); ok && isExactRouterModelValue(model) {
		delete(fm, "model")
	}
	if mr, ok := fm["model-routing"].(map[string]any); ok {
		mr = maps.Clone(mr)
		delete(mr, "learning")
		if len(mr) == 0 {
			delete(fm, "model-routing")
		} else {
			fm["model-routing"] = mr
		}
	}
	if eng, ok := fm["engine"].(map[string]any); ok {
		eng = maps.Clone(eng)
		if model, ok := eng["model"].(string); ok && isExactRouterModelValue(model) {
			delete(eng, "model")
		}
		if emr, ok := eng["model-routing"].(map[string]any); ok {
			emr = maps.Clone(emr)
			delete(emr, "goal")
			delete(emr, "mode")
			eng["model-routing"] = emr
		}
		if len(eng) == 0 {
			delete(fm, "engine")
		} else if len(eng) == 1 {
			if id, ok := eng["id"].(string); ok && id != "" {
				fm["engine"] = id
			} else {
				fm["engine"] = eng
			}
		} else {
			fm["engine"] = eng
		}
	}
}
