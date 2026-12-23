package workflow // want "remove 1 stale workflowwrite exception.*removed.go"

import "github.com/github/gh-aw/pkg/workflow/model"

type WorkflowData = model.Workflow

func nested(w *WorkflowData) {
	job, ok := w.Jobs["build"].(map[string]any)
	if ok {
		delete(job, "tools") // want "return a result"
	}
	for _, step := range w.PreSteps {
		delete(step, "run") // want "return a result"
	}
	labels := w.Labels[:0]
	labels = append(labels, "changed") // want "return a result"
	w.Permissions.Set("write")         // want "return a result"
	w.EffectiveTools().Bash = nil      // want "return a result"
	tools := w.EffectiveTools()
	tools.Bash = nil // want "return a result"
}

func update(t *struct{ YAML string }) { t.YAML = "" }

func shared(w *WorkflowData, fallback bool) {
	p := &w.Name
	if fallback {
		p = new(string)
	}
	*p = ""            // want "return a result"
	update(&w.Trigger) // want "return a result"
	m := w.Tools
	clear(m) // want "return a result"
	labels := w.Labels
	_ = append(w.Labels, "new") // want "return a result"
	_ = append(labels, "new")   // want "return a result"
	_ = append([]string(nil), labels...)
	_ = append(labels[:0], "new") // want "return a result"
}

func set(p *string)         { *p = "new" }
func read(p *string) string { return *p }

func indirect(w *WorkflowData) {
	p := &w.Name
	*p = ""      // want "return a result"
	set(&w.Name) // want "return a result"
	set(p)       // want "return a result"
	_ = read(&w.Name)
	v := struct{ *WorkflowData }{w}
	v.Name = ""                     // want "return a result"
	_ = append(w.Labels[:0], "new") // want "return a result"
}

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
