package agentrun

import (
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

// Rendering variants are independent values, never edits to a shared run.
func (r EngineRun) WithModel(model string) *EngineRun {
	r.model = model
	return &r
}

// WithVersion selects an installation version for a configured engine.
func (r EngineRun) WithVersion(version string) *EngineRun {
	r.engineConfig = new(*r.engineConfig)
	r.engineConfig.Version = version
	return &r
}

// WithoutRouting constructs the fallback for a runtime-guarded routing config.
func (r EngineRun) WithoutRouting() *EngineRun {
	r.engineConfig = new(*r.engineConfig)
	r.engineConfig.ModelRouting = nil
	return &r
}

func (r EngineRun) ForSubagent() *EngineRun {
	if r.engineConfig != nil {
		r.engineConfig = new(*r.engineConfig)
		r.engineConfig.Config = ""
		r.engineConfig.Args = nil
		r.engineConfig.Durable = nil
	}
	return &r
}

func (r EngineRun) WithGatewaySandbox(cfg sandbox.Config) *EngineRun {
	if r.phase == "agent" {
		r.sandbox.MCP = sandbox.Config{MCP: cfg.MCP}.Clone().MCP
	}
	return &r
}

func (r EngineRun) WithInstallNode(version string) *EngineRun {
	r.runtimes.Merged = map[string]runtimes.Entry{"node": {Version: version}}
	return &r
}
