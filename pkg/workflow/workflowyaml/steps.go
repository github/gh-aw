package workflowyaml

import (
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

func SharedSteps(steps ...actions.Step) string {
	var b strings.Builder
	for _, step := range steps {
		writeSharedStep(&b, step)
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// EngineStep keeps the public engine API's line-oriented representation.
func EngineStep(step actions.Step) []string {
	return strings.Split(strings.TrimSuffix(SharedSteps(step), "\n"), "\n")
}

func WriteConditionalActionsCheckoutStep(b *strings.Builder, actionMode actionrefs.ActionMode, resolver actionpins.SHAResolver) {
	if actionMode != actionrefs.ActionModeDev && actionMode != actionrefs.ActionModeScript {
		return
	}
	WriteActionsFolderCheckoutStep(b, resolver)
}

func WriteActionsFolderCheckoutStep(b *strings.Builder, resolver actionpins.SHAResolver) {
	writeSharedStep(b, ActionsFolderCheckoutStep(resolver))
	b.WriteByte('\n')
}

func ActionsFolderCheckoutStep(resolver actionpins.SHAResolver) actions.ActionStep {
	step := actions.ActionStep{Uses: actionrefs.CachedPin("actions/checkout", resolver)}
	step.Name = "Checkout actions folder"
	step.SetWith("sparse-checkout", actions.Literal("actions\n"))
	step.SetWith("clean", actions.Boolean(false))
	step.SetWith("persist-credentials", actions.Boolean(false))
	return step
}

func WriteRepositoryCheckoutStep(b *strings.Builder, resolver actionpins.SHAResolver) {
	writeSharedStep(b, RepositoryCheckoutStep(resolver))
	b.WriteByte('\n')
}

func RepositoryCheckoutStep(resolver actionpins.SHAResolver) actions.ActionStep {
	step := actions.ActionStep{Uses: actionrefs.CachedPin("actions/checkout", resolver)}
	step.Name = "Checkout repository"
	step.SetWith("persist-credentials", actions.Boolean(false))
	return step
}

func WriteSetupScriptsStep(b *strings.Builder, setupActionRef string) {
	writeSharedStep(b, SetupScriptsStep(setupActionRef))
	b.WriteByte('\n')
}

func SetupScriptsStep(setupActionRef string) actions.ActionStep {
	step := actions.ActionStep{Uses: setupActionRef}
	step.Name = "Setup Scripts"
	step.SetWith("destination", actions.Literal("${{ runner.temp }}/gh-aw/actions"))
	return step
}

func writeSharedStep(b *strings.Builder, step actions.Step) {
	fields, err := actions.LowerStep(step, "", &actions.Workflow{})
	if err != nil {
		panic("BUG: invalid shared workflow step: " + err.Error())
	}
	text, err := actions.RenderStep(step, fields)
	if err != nil {
		panic("BUG: cannot render shared workflow step: " + err.Error())
	}
	b.WriteString(text)
}

func ScatterSeed(identifier, repoSlug string, actionMode actionrefs.ActionMode) string {
	if actionMode.IsDev() {
		// Dev mode: use a fixed prefix that does not depend on git remote detection.
		return "dev/" + identifier
	}
	// Release/action/script mode: incorporate repo slug for per-repo scattering.
	if repoSlug != "" {
		return repoSlug + "/" + identifier //nolint:manualpathconcat // Repository slugs are not filesystem paths.
	}
	return identifier
}
func NotForkCondition() conditions.ConditionNode {
	return &conditions.NotNode{
		Child: conditions.BuildPropertyAccess("github.event.repository.fork"),
	}
}
