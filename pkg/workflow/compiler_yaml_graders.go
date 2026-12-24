package workflow

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/graders"
)

const graderPayloadChunkSize = 2 * 1024

type graderManifestEntry struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Source      string         `json:"source"`
	Enabled     bool           `json:"enabled"`
	Unit        string         `json:"unit,omitempty"`
	Direction   string         `json:"direction,omitempty"`
	Threshold   *float64       `json:"threshold,omitempty"`
	Max         *float64       `json:"max,omitempty"`
	Min         *float64       `json:"min,omitempty"`
	Config      map[string]any `json:"config,omitempty"`
	Script      string         `json:"script,omitempty"`
}

type graderManifest struct {
	Version       int                   `json:"version"`
	Graders       []graderManifestEntry `json:"graders"`
	CustomGraders []string              `json:"customGraders,omitempty"`
}

func buildGraderManifest(cfg *GradersConfig, custom bool) *graderManifest {
	manifest := &graderManifest{Version: 2, Graders: []graderManifestEntry{}}
	if cfg == nil {
		return manifest
	}
	if !custom {
		manifest.CustomGraders = cfg.CustomGraderIDs()
	}
	ids := make([]string, 0, len(cfg.Graders))
	for id := range cfg.Graders {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		g := cfg.Graders[id]
		if (g.Script != "") != custom {
			continue
		}
		if custom && g.Enabled != nil && !*g.Enabled {
			continue
		}
		meta := graders.BuiltinMetaByID(id)
		if !g.Explicit && slices.Contains(DefaultGraderIDs, id) && meta != nil &&
			(g.Enabled == nil || *g.Enabled) && g.Name == meta.Name &&
			g.Description == meta.Description && g.Unit == meta.Unit && g.Direction == meta.Direction &&
			equalGraderNumber(g.Threshold, meta.Threshold) && equalGraderNumber(g.Min, meta.Min) &&
			equalGraderNumber(g.Max, meta.Max) && len(g.Config) == 0 {
			continue
		}
		source := "builtin"
		if custom {
			source = "inline"
			if id == "operational-value" {
				source = "operational-value"
			}
		}
		manifest.Graders = append(manifest.Graders, graderManifestEntry{
			ID: id, Name: g.Name, Description: g.Description, Source: source, Script: g.Script,
			Enabled: g.Enabled == nil || *g.Enabled, Unit: g.Unit, Direction: g.Direction,
			Threshold: g.Threshold, Max: g.Max, Min: g.Min, Config: g.Config,
		})
	}
	return manifest
}

func equalGraderNumber(a, b *float64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func escapeGraderJSON(payload []byte) string {
	return strings.ReplaceAll(string(payload), "$", `\u0024`)
}

func graderChunks(payload string, variable string, emit func(string, string)) {
	runes := []rune(payload)
	index := 0
	for len(runes) > 0 {
		size := min(len(runes), graderPayloadChunkSize)
		emit(variable+"_"+strconv.Itoa(index), string(runes[:size]))
		runes = runes[size:]
		index++
	}
	emit(variable+"_CHUNKS", strconv.Itoa(index))
}

func writeGraderEnvironment(yaml *strings.Builder, variable string, payload []byte) {
	graderChunks(escapeGraderJSON(payload), variable, func(key, value string) {
		yaml.WriteString("          " + key + ": '" + strings.ReplaceAll(value, "'", "''") + "'\n")
	})
}

// Grader options travel as data to conclusion's session collection step.
func graderEnvironment(cfg *GradersConfig) (string, error) {
	return graderEnvironmentForJob(cfg, false)
}

func graderPayload(cfg *GradersConfig, custom bool) ([]byte, error) {
	if err := graders.LoadErr(); err != nil {
		return nil, err
	}
	return json.Marshal(buildGraderManifest(cfg, custom))
}

func graderEnvironmentForJob(cfg *GradersConfig, custom bool) (string, error) {
	payload, err := graderPayload(cfg, custom)
	if err != nil {
		return "", err
	}
	var yaml strings.Builder
	prefix := "GH_AW_GRADER_MANIFEST"
	if custom {
		prefix = "GH_AW_CUSTOM_GRADER_MANIFEST"
	}
	writeGraderEnvironment(&yaml, prefix, payload)
	return yaml.String(), nil
}
