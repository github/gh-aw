package model

type Workflow struct {
	Labels []string
	Name   string
	Tools  map[string]int
}
