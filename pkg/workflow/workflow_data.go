package workflow

import "github.com/github/gh-aw/pkg/workflow/model"

type (
	WorkflowMetadata = model.WorkflowMetadata
	WorkflowDocument = model.WorkflowDocument
	WorkflowEnv      = model.WorkflowEnv
	PromptConfig     = model.PromptConfig
)

// WorkflowData is the resolved workflow. A compile uses the receiving compiler's
// runtime adapters and never backfills metadata on the caller's model.
type WorkflowData = model.Workflow

type stepList = model.StepList

type EngineDefinitions = model.EngineDefinitions
