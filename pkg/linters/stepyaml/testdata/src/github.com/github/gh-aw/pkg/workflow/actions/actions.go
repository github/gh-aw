package actions

type RawStep struct{ Fields map[string]any }
type RunStep struct{ Run string }

func AuthoredStep(fields map[string]any) RawStep { return RawStep{Fields: fields} }
