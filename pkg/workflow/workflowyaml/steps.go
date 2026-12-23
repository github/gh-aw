package workflowyaml

import (
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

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
	b.WriteByte('\n')
}

func SharedSteps(steps ...actions.Step) string {
	var b strings.Builder
	for _, step := range steps {
		writeSharedStep(&b, step)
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
	b.WriteString(`      - name: Checkout actions folder
        uses: ` + actionrefs.CachedPin("actions/checkout", resolver) + `
        with:
          sparse-checkout: |
            actions
          clean: false
          persist-credentials: false

`)
}

func WriteRepositoryCheckoutStep(b *strings.Builder, resolver actionpins.SHAResolver) {
	b.WriteString(`      - name: Checkout repository
        uses: ` + actionrefs.CachedPin("actions/checkout", resolver) + `
        with:
          persist-credentials: false

`)
}

func WriteSetupScriptsStep(b *strings.Builder, setupActionRef string) {
	b.WriteString(`      - name: Setup Scripts
        uses: ` + setupActionRef + `
        with:
          destination: ${{ runner.temp }}/gh-aw/actions

`)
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
