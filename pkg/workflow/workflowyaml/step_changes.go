package workflowyaml

import (
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
)

type StepChanges struct {
	Pins      *actionpins.PinContext
	Retention bool
	Config    *repoconfig.RepoConfig
}

func CompanionChanges(config *repoconfig.RepoConfig, warnings map[string]bool, resolver actionpins.SHAResolver) StepChanges {
	if config == nil {
		return StepChanges{}
	}
	if warnings == nil {
		warnings = make(map[string]bool) //nolint:seenmapbool // Shared pin warning deduplication.
	}
	return StepChanges{Config: config, Pins: &actionpins.PinContext{
		Mappings: config.ActionPins, PrefixMappings: config.ActionPinPrefixes, Warnings: warnings, Resolver: resolver,
	}}
}

// Apply works on a private copy of the lowered fields. Nested inputs may be
// shared by several steps, including through YAML aliases.
func (c StepChanges) Apply(fields map[string]any) error {
	if run, ok := fields["run"].(string); ok && strings.Contains(run, "${{") {
		fields["run"] = RewriteShellActionCommands(run)
	}
	uses, _ := fields["uses"].(string)
	uses, _, _ = strings.Cut(uses, " #")
	with, _ := fields["with"].(map[string]any)
	if c.Retention && isRetentionUploadAction(uses, c.Config) {
		if _, present := fields["with"]; present && with == nil {
			return errors.New("artifact upload with must be an input mapping; use with: {path: report.txt}")
		}
		inputs := maps.Clone(with)
		if inputs == nil {
			inputs = make(map[string]any, 1)
		}
		fallback := "0"
		if value, ok := with["retention-days"]; ok {
			fallback = fmt.Sprint(value)
		}
		days := ArtifactRetentionDays(c.Config, fallback)
		if n, err := strconv.Atoi(days); err == nil {
			inputs["retention-days"] = n
		} else {
			inputs["retention-days"] = days
		}
		fields["with"] = inputs
		with = inputs
	}
	if script, ok := with["script"].(string); ok && strings.Contains(script, unsafeRunnerTempActionsPath) {
		inputs := maps.Clone(with)
		inputs["script"] = RunnerTempScript(script)
		fields["with"] = inputs
	}
	if c.Pins != nil {
		return actionrefs.MapStepPin(fields, c.Pins)
	}
	return nil
}
