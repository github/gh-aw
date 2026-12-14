package workflow

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
)

func cloneRuntime(base *Runtime) *Runtime {
	if base == nil {
		return nil
	}

	customRuntime := *base
	customRuntime.Commands = slices.Clone(base.Commands)
	customRuntime.ManifestFiles = slices.Clone(base.ManifestFiles)
	customRuntime.ExtraWithFields = maps.Clone(base.ExtraWithFields)
	return &customRuntime
}

func cloneRuntimeWithActionOverrides(base *Runtime, actionRepo, actionVersion string) *Runtime {
	customRuntime := cloneRuntime(base)
	if customRuntime == nil {
		return nil
	}
	if actionRepo != "" {
		customRuntime.ActionRepo = actionRepo
	}
	if actionVersion != "" {
		customRuntime.ActionVersion = actionVersion
		customRuntime.actionVersionExplicit = true
	}

	return customRuntime
}

func applyRuntimeOverrides(entries map[string]runtimes.Entry, requirements map[string]*RuntimeRequirement) {
	for id, entry := range entries {
		req, exists := requirements[id]
		if !exists {
			runtime := findRuntimeByID(id)
			if runtime == nil {
				runtimeSetupLog.Printf("Skipping unknown runtime %s", id)
				continue
			}
			req = &RuntimeRequirement{Runtime: runtime, Cooldown: true}
			requirements[id] = req
		}
		if entry.Version != "" {
			req.Version = entry.Version
		}
		if entry.If != "" {
			req.IfCondition = entry.If
		}
		if entry.Cooldown != nil {
			req.Cooldown = *entry.Cooldown
		}
		if entry.ActionRepo != "" || entry.ActionVersion != "" {
			req.Runtime = cloneRuntimeWithActionOverrides(req.Runtime, entry.ActionRepo, entry.ActionVersion)
		}
	}
}
