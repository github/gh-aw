package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
)

func collectMemoryValidationScripts(data *WorkflowData) []lockmanifest.MemoryValidationScript {
	var scripts []lockmanifest.MemoryValidationScript
	add := func(kind, id string, validation *MemoryValidationConfig) {
		if validation == nil || (validation.Script == "" && len(validation.JSONSchemas) == 0) {
			return
		}
		entry := lockmanifest.MemoryValidationScript{
			Memory: kind + ":" + id,
		}
		if validation.Script != "" {
			hash := sha256.Sum256([]byte(validation.Script))
			entry.SHA256 = hex.EncodeToString(hash[:])
		}
		if len(validation.JSONSchemas) > 0 {
			encoded, _ := json.Marshal(validation.JSONSchemas) //nolint:jsonmarshalignoredeerror // parsed schemas contain JSON-compatible values
			hash := sha256.Sum256(encoded)
			entry.JSONSchemasSHA256 = hex.EncodeToString(hash[:])
		}
		scripts = append(scripts, entry)
	}
	if data.EffectiveTools().Memory.Repo != nil {
		for _, memory := range data.EffectiveTools().Memory.Repo.Memories {
			add("repo-memory", memory.ID, memory.Validation)
		}
	}
	if data.EffectiveTools().Memory.Cache != nil {
		for _, cache := range data.EffectiveTools().Memory.Cache.Caches {
			add("cache-memory", cache.ID, cache.Validation)
		}
	}
	if data.EffectiveTools().Memory.Drive != nil {
		for _, drive := range data.EffectiveTools().Memory.Drive.Drives {
			add("drive-memory", drive.ID, drive.Validation)
		}
	}
	slices.SortFunc(scripts, func(a, b lockmanifest.MemoryValidationScript) int {
		return strings.Compare(a.Memory, b.Memory)
	})
	return scripts
}
