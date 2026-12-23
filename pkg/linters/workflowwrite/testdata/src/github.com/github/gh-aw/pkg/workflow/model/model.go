package model

type Workflow struct {
	Trigger struct{ YAML string }
	Labels  []string
	Name    string
	Tools   map[string]int
}
