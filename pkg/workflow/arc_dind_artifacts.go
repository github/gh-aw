package workflow

import (
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var arcDindLog = logger.New("workflow:arc_dind_artifacts")

// Keep unredacted files outside the consolidated gh-aw artifact tree.
const arcDindSafeOutputsExchangeDir = "${RUNNER_TEMP}/gh-aw-safeoutputs-exchange"

func usesArcDindSafeOutputsExchange(data *WorkflowData) bool {
	return data != nil && data.SafeOutputs != nil && isArcDindTopology(data)
}

// Copy PR transports and logs back before redaction and ingestion.
func arcDindSafeOutputsHandoff() actions.RunStep {
	step := actions.RunStep{Shell: "bash", Run: fmt.Sprintf(`shopt -s nullglob
exchange=%q
status=0
for artifact in "$exchange"/aw-?*.{patch,bundle} "$exchange"/claims/*/aw-?*.{patch,bundle}; do
  relative=${artifact#"$exchange"/}
  if [[ "$relative" == claims/* && ! "$relative" =~ ^claims/[a-f0-9]{64}/ ]]; then continue; fi
  bash %q file "$artifact" "%s/$relative" || status=1
done
bash %q file "$exchange/mcp-logs/safeoutputs/server.log" %q || status=1
rm -rf -- "$exchange" || echo '::warning::Could not remove the safe-output exchange directory'
exit "$status"
`, arcDindSafeOutputsExchangeDir, safeCopyScriptPath, constants.TmpGhAwDir, safeCopyScriptPath, constants.TmpGhAwDir+"/mcp-logs/safeoutputs/server.log")}
	step.Name = "Collect safe-output patches and bundles for ARC/DinD"
	step.If = actions.Context("always()")
	return step
}

// rewriteTmpGhAwPathsForArcDind rewrites artifact paths that use /tmp/gh-aw/ to
// use ${{ runner.temp }}/gh-aw/ instead, so all paths share a single root for the
// artifact upload. This prevents upload-artifact from computing "/" as the common
// ancestor (which happens when paths span both /tmp/gh-aw/ and the runner.temp tree),
// causing a nested directory layout that breaks downstream artifact downloads.
func rewriteTmpGhAwPathsForArcDind(paths []string) []string {
	arcDindLog.Printf("Rewriting %d artifact paths for ARC/DinD single-root layout", len(paths))
	result := make([]string, 0, len(paths))
	rewritten := 0
	for _, p := range paths {
		if p == conditionalOTLPMetricsArtifactPath {
			// Rewrite the path inside this compiler-owned expression, keeping the runtime opt-out.
			result = append(result, conditionalArcDindOTLPMetricsArtifactPath)
			rewritten++
		} else if after, ok := strings.CutPrefix(p, constants.TmpGhAwDirSlash); ok {
			// /tmp/gh-aw/foo → ${{ runner.temp }}/gh-aw/foo
			rewrittenPath := path.Join(constants.GhAwRootDir, after)
			if strings.HasSuffix(after, "/") {
				rewrittenPath += "/"
			}
			result = append(result, rewrittenPath)
			rewritten++
		} else if p == constants.TmpGhAwDir {
			result = append(result, constants.GhAwRootDir)
			rewritten++
		} else {
			result = append(result, p)
		}
	}
	arcDindLog.Printf("Rewrote %d of %d artifact paths from /tmp/gh-aw to runner.temp", rewritten, len(paths))
	return result
}
