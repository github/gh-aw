package actions

type RawStep struct{ Fields map[string]any }
type RunStep struct{ Run string }

func WithAuthorText(step RunStep) RunStep { return step }

func AuthoredStep(fields map[string]any) RawStep { return RawStep{Fields: fields} }
