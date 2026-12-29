package jobsteps

type External[T ~[]string] struct{}

func (*External[T]) Steps([]T)                                 {}
func (*External[T]) Execution([]T, func(map[string]any) error) {}
func RenderGeneratedStep()                                     {}

func Authored(map[string]any)               {}
func AuthoredSection([]map[string]any)      {}
func SourceStep(map[string]any, bool, bool) {}
func Indexed(map[string]any)                {}
