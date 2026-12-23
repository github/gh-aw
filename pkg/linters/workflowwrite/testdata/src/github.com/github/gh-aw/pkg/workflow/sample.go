package workflow // want "remove 1 stale workflowwrite exception.*removed.go"

import "github.com/github/gh-aw/pkg/workflow/model"

type WorkflowData = model.Workflow

func change(w WorkflowData) {
	w.Name = "changed" // want "return a result"
	p := &w
	//nolint:workflowwrite
	p.Name = "" // want "return a result"
	c := *p
	func() { c.Name = w.Name }() // want "return a result"
	*p = c                       // want "return a result"
	c.Tools["a"]++               // want "return a result"
	delete(w.Tools, "b")         // want "return a result"
	other := struct{ Name string }{}
	other.Name = w.Name
}

func duplicate(w *WorkflowData) {
	w.Name = ""
	w.Name = "" // want "return a result"
}

func assembleWorkflow(w *WorkflowData)       { w.Name = "created" }
func bindWorkflow(w *WorkflowData)           { w.Name = "bound" }
func applyResolutionResults(w *WorkflowData) { w.Name = "resolved" }
