package safeoutputs

import (
	"strings"
	"sync"

	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var (
	sortedSafeOutputFieldNamesOnce sync.Once
	sortedSafeOutputFieldNames     []string
)

func SortedFieldNames() []string {
	sortedSafeOutputFieldNamesOnce.Do(func() {
		sortedSafeOutputFieldNames = sliceutil.SortedKeys(safeOutputFieldMapping)
	})
	return sortedSafeOutputFieldNames
}

// extractBaseSafeOutputConfig returns the embedded BaseSafeOutputConfig of the
// non-nil safe-output config at SafeOutputsConfig.<fieldName>, or nil if the
// field is unset or the struct does not embed BaseSafeOutputConfig.
func BaseForField(config *model.SafeOutputsConfig, fieldName string) *model.BaseSafeOutputConfig {
	if binding := typedSafeOutputFields[fieldName]; binding != nil {
		return binding.base(config)
	}
	return nil
}

// ToolDisplayKey converts a snake_case MCP tool name into the hyphenated YAML
// frontmatter key (e.g. "create_pull_request" -> "create-pull-request").
func ToolDisplayKey(toolName string) string {
	return strings.ReplaceAll(toolName, "_", "-")
}
