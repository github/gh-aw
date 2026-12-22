package workflowyaml

import (
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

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
