package model

type Provider interface{ Install(*Workflow) }

type Workflow struct {
	Tools string
	Name  string
}

func tools(w *Workflow) string { return w.Tools } // want "pass Tools"
func both(w *Workflow) string  { return w.Tools + w.Name }
