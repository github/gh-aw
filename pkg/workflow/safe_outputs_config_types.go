package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeOutputsConfigLog = logger.New("workflow:safe_outputs_config")

type (
	BaseSafeOutputConfig     = model.BaseSafeOutputConfig
	SafeOutputsConfig        = model.SafeOutputsConfig
	SafeOutputMessagesConfig = model.SafeOutputMessagesConfig
	MentionsConfig           = model.MentionsConfig
)
