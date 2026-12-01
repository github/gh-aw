package parser

// EngineModelSelection is the build-time metadata in a repository engine definition
// and its generated JSON representation. It is not a workflow override.
type EngineModelSelection struct {
	Endpoints             []string          `yaml:"endpoints" json:"endpoints"`
	AllowEndpointOverride bool              `yaml:"allow-endpoint-override" json:"allow_endpoint_override"`
	CandidateModels       []string          `yaml:"candidate-models" json:"candidate_models,omitempty"`
	SupportedEfforts      []string          `yaml:"supported-efforts" json:"supported_efforts"`
	EffortMinVersions     map[string]string `yaml:"effort-min-versions" json:"effort_min_versions,omitempty"`
	EffortMap             map[string]string `yaml:"effort-map" json:"effort_map,omitempty"`
	SelectorProviders     []string          `yaml:"selector-providers" json:"selector_providers,omitempty"`
}
