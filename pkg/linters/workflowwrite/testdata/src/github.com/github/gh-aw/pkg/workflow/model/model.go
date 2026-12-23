package model

import "github.com/github/gh-aw/pkg/workflow/model/permission"

type Tools struct{ Bash *string }

func (w *Workflow) EffectiveTools() *Tools { return w.ToolsConfig }

type Workflow struct {
	Permissions *permission.Permissions
	ToolsConfig *Tools
	Jobs        map[string]any
	PreSteps    []map[string]any
	Trigger     struct{ YAML string }
	Labels      []string
	Name        string
	Tools       map[string]int
}
