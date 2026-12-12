package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/ambientfolders"
)

var ambientFoldersLog = logger.New("workflow:ambient_folders")

func (c *Compiler) resolveAmbientFolders(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	var mainSection any
	if frontmatter != nil {
		mainSection = frontmatter["ambient-folders"]
	}
	mainCfg, err := ambientfolders.Decode(mainSection)
	if err != nil {
		return err
	}
	importedCfgs, err := decodeImportedSections(importsResult, "ambient-folders", ambientfolders.Decode)
	if err != nil {
		return err
	}
	resolved, err := ambientfolders.Resolve(mainCfg, importedCfgs)
	if err != nil {
		return err
	}
	workflowData.Slices.AmbientFolders = resolved
	ambientFoldersLog.Printf("Resolved %d ambient folders", len(resolved.Folders))
	return nil
}

func ambientFolders(data *WorkflowData) []string {
	if data == nil {
		return nil
	}
	return data.Slices.AmbientFolders.Folders
}

func hasAmbientFolders(data *WorkflowData) bool {
	return len(ambientFolders(data)) > 0
}

func generateStageAmbientFoldersStep(data *WorkflowData) []string {
	foldersList := ambientFolders(data)
	if len(foldersList) == 0 {
		return nil
	}
	folders := strings.Join(foldersList, " ")
	return []string{
		"      - name: " + constants.ActivationStageAmbientFoldersStepName + "\n",
		"        env:\n",
		fmt.Sprintf("          GH_AW_AMBIENT_FOLDERS: \"%s\"\n", folders),
		"        run: |\n",
		"          mkdir -p /tmp/gh-aw/ambient-folders\n",
		"          for folder in $GH_AW_AMBIENT_FOLDERS; do\n",
		"            src=\"$GITHUB_WORKSPACE/$folder\"\n",
		"            dst=\"/tmp/gh-aw/ambient-folders/$folder\"\n",
		"            if [ -e \"$src\" ]; then\n",
		"              mkdir -p \"$(dirname \"$dst\")\"\n",
		"              rm -rf \"$dst\"\n",
		"              cp -a \"$src\" \"$dst\"\n",
		"            fi\n",
		"          done\n",
	}
}

func generateRestoreAmbientFoldersStep(yaml *strings.Builder, data *WorkflowData) {
	for _, line := range restoreAmbientFoldersSteps(data) {
		yaml.WriteString(line)
		yaml.WriteByte('\n')
	}
}

func restoreAmbientFoldersSteps(data *WorkflowData) GitHubActionStep {
	foldersList := ambientFolders(data)
	if len(foldersList) == 0 {
		return nil
	}
	return GitHubActionStep{
		"      - name: Restore ambient folders from activation artifact",
		"        env:",
		fmt.Sprintf("          GH_AW_AMBIENT_FOLDERS: \"%s\"", strings.Join(foldersList, " ")),
		"        run: |",
		"          for folder in $GH_AW_AMBIENT_FOLDERS; do",
		"            src=\"/tmp/gh-aw/ambient-folders/$folder\"",
		"            dst=\"$GITHUB_WORKSPACE/$folder\"",
		"            if [ -e \"$src\" ]; then",
		"              mkdir -p \"$(dirname \"$dst\")\"",
		"              rm -rf \"$dst\"",
		"              cp -a \"$src\" \"$dst\"",
		"            fi",
		"          done",
	}
}
