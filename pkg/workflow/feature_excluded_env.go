package workflow

import (
	"slices"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/excludedenv"
)

func (c *Compiler) resolveExcludedEnv(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	var mainSection any
	if frontmatter != nil {
		mainSection = frontmatter["excluded-env"]
	}
	mainCfg, err := excludedenv.Decode(mainSection)
	if err != nil {
		return err
	}
	importedCfgs, err := decodeImportedSections(importsResult, "excluded-env", excludedenv.Decode)
	if err != nil {
		return err
	}
	workflowData.Slices.ExcludedEnv = excludedenv.Resolve(mainCfg, importedCfgs)
	return nil
}

func excludedEnvNames(data *WorkflowData) []string {
	if data == nil {
		return nil
	}
	return data.Slices.ExcludedEnv.Names
}

func appendExcludedEnvNames(data *WorkflowData, names ...string) {
	if data == nil || len(names) == 0 {
		return
	}
	data.Slices.ExcludedEnv.Names = slices.Concat(data.Slices.ExcludedEnv.Names, names)
}

// inheritExcludedEnvNames copies src's explicit exclusions ahead of any
// exclusions already attached to dst (such as OTLP telemetry exclusions)
// without aliasing src's backing array.
func inheritExcludedEnvNames(dst, src *WorkflowData) {
	if dst == nil || src == nil || len(src.Slices.ExcludedEnv.Names) == 0 {
		return
	}
	dst.Slices.ExcludedEnv.Names = slices.Concat(src.Slices.ExcludedEnv.Names, dst.Slices.ExcludedEnv.Names)
}
