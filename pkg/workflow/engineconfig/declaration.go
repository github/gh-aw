package engineconfig

import (
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/model/engine"
)

// Declaration describes the main workflow before imports, overrides and defaults.
type Declaration struct {
	Setting                     string
	Config                      *engine.EngineConfig
	Model                       string
	AuthoredEnv                 map[string]string
	Fields                      []string
	HasObject                   bool
	IsStringForm                bool
	SelectsEngine               bool
	DisablesModelRouting        bool
	DeclaresModelChoice         bool
	CanPinGitHubProviderLocally bool
	AuthoredAutoModelLocally    bool
	ModelCatalogExplicit        *bool
}

// Read returns the declaration from standalone frontmatter, without applying defaults.
func Read(frontmatter map[string]any) Declaration {
	return DecodeMain(frontmatter, modelpolicy.DecodeTopLevelModel(frontmatter[modelpolicy.ModelFieldName]))
}

// DecodeMain uses the top-level model already decoded by modelpolicy.
func DecodeMain(frontmatter map[string]any, topLevelModel string) Declaration {
	value, exists := frontmatter["engine"]
	setting, config, choice := Decode(value, topLevelModel)
	_, _, auto := AuthoredAutoModelPath(value, topLevelModel)
	d := Declaration{Setting: setting, Config: config, Model: choice, SelectsEngine: exists, AuthoredAutoModelLocally: auto}
	switch obj := value.(type) {
	case string:
		d.IsStringForm = true
		d.CanPinGitHubProviderLocally = strings.TrimSpace(obj) != ""
	case map[string]any:
		d.HasObject = true
		d.Fields = slices.Sorted(maps.Keys(obj))
		d.SelectsEngine = !IsPreferenceOnly(obj)
		id, _ := obj["id"].(string)
		d.CanPinGitHubProviderLocally = strings.TrimSpace(id) != ""
		if catalog, ok := obj["model-catalog"].(bool); ok {
			d.ModelCatalogExplicit = &catalog
		}
		d.DeclaresModelChoice = DeclaresModelChoice(obj)
		if pi, ok := obj["pi"].(map[string]any); ok {
			obj = pi
		}
		applyEngineModelsField(config, obj)
		d.AuthoredEnv = AuthoredEnv(obj)
		routing, ok := obj["model-routing"].(bool)
		d.DisablesModelRouting = ok && !routing
	}
	return d
}

// IsPreferenceOnly accepts only nonempty objects containing model or MCP preferences.
func IsPreferenceOnly(obj map[string]any) bool {
	for key := range obj {
		if key != "model" && key != "mcp" {
			return false
		}
	}
	return len(obj) != 0
}

// AutoModelPathFromFrontmatter locates an authored auto model without resolving imports.
func AutoModelPathFromFrontmatter(frontmatter map[string]any) ([]string, string, bool) {
	return AuthoredAutoModelPath(frontmatter["engine"], modelpolicy.DecodeTopLevelModel(frontmatter[modelpolicy.ModelFieldName]))
}

// AuthoredAutoModelPath returns the YAML mapping path and value when an engine
// section or top-level model statically authors `auto` or `copilot/auto`
// (following engine.pi.model > engine.model > top-level model precedence).
func AuthoredAutoModelPath(engineVal any, topLevelModel string) ([]string, string, bool) {
	if engineObj, ok := engineVal.(map[string]any); ok {
		if piObj, ok := engineObj["pi"].(map[string]any); ok {
			if raw, exists := piObj["model"]; exists {
				if model, ok := raw.(string); ok && strings.TrimSpace(model) != "" {
					if m, isAuto := modelpolicy.IsAuthoredAutoModelValue(model); isAuto {
						return []string{"engine", "pi", "model"}, m, true
					}
					return nil, "", false
				}
			}
		}
		if raw, exists := engineObj["model"]; exists {
			if model, ok := raw.(string); ok && strings.TrimSpace(model) != "" {
				if m, isAuto := modelpolicy.IsAuthoredAutoModelValue(model); isAuto {
					return []string{"engine", "model"}, m, true
				}
				return nil, "", false
			}
		}
	}
	if m, isAuto := modelpolicy.IsAuthoredAutoModelValue(topLevelModel); isAuto {
		return []string{"model"}, m, true
	}
	return nil, "", false
}

func DeclaresModelChoice(engineObj map[string]any) bool {
	if pi, ok := engineObj["pi"].(map[string]any); ok {
		engineObj = pi
	}
	for _, key := range []string{"model", "model-routing", "fallback-models"} {
		if _, ok := engineObj[key]; ok {
			return true
		}
	}
	if env, ok := engineObj["env"].(map[string]any); ok {
		for key := range env {
			if IsModelRoutingOverrideEnvKey(key) {
				return true
			}
		}
	}
	return false
}

func IsModelRoutingOverrideEnvKey(key string) bool {
	upperKey := strings.ToUpper(key)
	return strings.EqualFold(key, "MODEL") ||
		strings.HasSuffix(upperKey, "_MODEL") ||
		strings.HasSuffix(upperKey, "_MODEL_ID") ||
		strings.HasSuffix(upperKey, "_MODEL_NAME") ||
		strings.HasPrefix(upperKey, "GH_AW_MODEL_AGENT_") ||
		strings.HasPrefix(upperKey, "GH_AW_MODEL_DETECTION_") ||
		strings.HasPrefix(upperKey, "GH_AW_MODEL_EVALS_") ||
		strings.HasPrefix(upperKey, "GH_AW_DEFAULT_MODEL_")
}

func applyEngineModelsField(config *engine.EngineConfig, engineObj map[string]any) {
	models, ok := engineObj["models"].(map[string]any)
	if !ok {
		return
	}
	if defaultModel, ok := models["default"].(string); ok {
		config.Models.Default = defaultModel
	}
	switch supported := models["supported"].(type) {
	case []any:
		for _, entry := range supported {
			if text, ok := entry.(string); ok {
				config.Models.Supported = append(config.Models.Supported, text)
			}
		}
	case []string:
		config.Models.Supported = append(config.Models.Supported, supported...)
	}
}

// Names collects sorted unique engine names referenced by a workflow's
// frontmatter engine section (including canonical string, id, runtime.id, pi, and
// multi-engine forecast fallback entries).
func Names(frontmatter map[string]any) []string {
	seen := make(map[string]struct{})
	addName := func(raw string) {
		if name := strings.TrimSpace(raw); name != "" {
			seen[name] = struct{}{}
		}
	}
	addName(Read(frontmatter).Setting)
	var collect func(any)
	collect = func(value any) {
		switch typed := value.(type) {
		case string:
			addName(typed)
		case []any:
			for _, entry := range typed {
				collect(entry)
			}
		case map[string]any:
			for _, key := range []string{"id", "engine", "fallback", "fallbacks", "engines"} {
				if v, ok := typed[key]; ok {
					collect(v)
				}
			}
		}
	}
	collect(frontmatter["engine"])
	return slices.Sorted(maps.Keys(seen))
}
