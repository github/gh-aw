package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeOutputsConfigLog = logger.New("workflow:safe_outputs_config")

// Safe-outputs configuration is split across focused files:
//   - safe_outputs_config_types.go: shared types and module logger
//   - safe_outputs_config_extraction.go: frontmatter-to-config extraction
//   - safe_outputs_config_global.go: shared global field parsing helpers
//   - safe_outputs_config_base.go: common per-handler base parsing helpers
//   - safe_outputs_config_runtime.go: runtime handler-manager serialization
//
// Keeping these boundaries explicit makes the large safe-outputs surface easier
// to navigate without changing any of the public workflow configuration API.

// ========================================
// Safe Output Configuration Types
// ========================================

type (
	BaseSafeOutputConfig     = model.BaseSafeOutputConfig
	SafeOutputsConfig        = model.SafeOutputsConfig
	SafeOutputMessagesConfig = model.SafeOutputMessagesConfig
	MentionsConfig           = model.MentionsConfig
)
