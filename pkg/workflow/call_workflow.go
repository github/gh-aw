package workflow

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var callWorkflowLog = logger.New("workflow:call_workflow")

type CallWorkflowConfig = model.CallWorkflowConfig
