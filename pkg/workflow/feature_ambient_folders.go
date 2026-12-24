package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actions"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/ambientfolders"
)

var ambientFoldersLog = logger.New("workflow:ambient_folders")

func resolveAmbientFolders(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (ambientfolders.Config, error) {
	resolved, err := resolveImportedSection(
		frontmatter,
		importsResult,
		"ambient-folders",
		ambientfolders.Decode,
		ambientfolders.Resolve,
	)
	if err != nil {
		return ambientfolders.Config{}, err
	}
	ambientFoldersLog.Printf("Resolved %d ambient folders", len(resolved.Folders))
	return resolved, nil
}

func ambientFolders(data *WorkflowData) []string {
	if data == nil {
		return nil
	}
	return data.AmbientFolders.Folders
}

func hasAmbientFolders(data *WorkflowData) bool {
	return len(ambientFolders(data)) > 0
}

func stageAmbientFoldersStep(folders []string) actions.RunStep {
	step := actions.RunStep{Run: `mkdir -p /tmp/gh-aw/ambient-folders
for folder in $GH_AW_AMBIENT_FOLDERS; do
  src="$GITHUB_WORKSPACE/$folder"
  dst="/tmp/gh-aw/ambient-folders/$folder"
  if [ -e "$src" ]; then
    mkdir -p "$(dirname "$dst")"
    rm -rf "$dst"
    cp -a "$src" "$dst"
  fi
done
`}
	step.Name = constants.ActivationStageAmbientFoldersStepName
	step.SetEnv("GH_AW_AMBIENT_FOLDERS", actions.Literal(strings.Join(folders, " ")))
	return step
}

func restoreAmbientFoldersStep(folders []string) []actions.Step {
	if len(folders) == 0 {
		return nil
	}
	step := actions.RunStep{Run: `for folder in $GH_AW_AMBIENT_FOLDERS; do
  src="/tmp/gh-aw/ambient-folders/$folder"
  dst="$GITHUB_WORKSPACE/$folder"
  if [ -e "$src" ]; then
    mkdir -p "$(dirname "$dst")"
    rm -rf "$dst"
    cp -a "$src" "$dst"
  fi
done
`}
	step.Name = "Restore ambient folders from activation artifact"
	step.SetEnv("GH_AW_AMBIENT_FOLDERS", actions.Literal(strings.Join(folders, " ")))
	return []actions.Step{step}
}
