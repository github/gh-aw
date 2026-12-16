package workflow

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/workflow/aw"
)

func deepCopyAny(v any) any { return aw.CloneYAMLValue(v) }

// deepCopyEngineDefinition returns a fully independent copy of src. All reference
// types (pointers, slices, maps) are recursively copied so that neither the caller
// nor the cache can corrupt the other's state through shared references.
func deepCopyEngineDefinition(src EngineDefinition) EngineDefinition {
	dst := src
	dst.Models.Supported = slices.Clone(src.Models.Supported)
	dst.Auth = slices.Clone(src.Auth)
	dst.Options = maps.Clone(src.Options)
	for key, value := range src.Options {
		dst.Options[key] = deepCopyAny(value)
	}
	if src.MCP != nil {
		dst.MCP = new(*src.MCP)
	}
	if src.Provider.Auth != nil {
		dst.Provider.Auth = new(*src.Provider.Auth)
	}
	if src.Provider.Request != nil {
		dst.Provider.Request = new(*src.Provider.Request)
		dst.Provider.Request.Query = maps.Clone(src.Provider.Request.Query)
		dst.Provider.Request.BodyInject = maps.Clone(src.Provider.Request.BodyInject)
	}
	if src.Behaviors != nil {
		dst.Behaviors = new(deepCopyEngineBehaviorDefinition(*src.Behaviors))
	}
	return dst
}

func deepCopyEngineBehaviorDefinition(src EngineBehaviorDefinition) EngineBehaviorDefinition {
	dst := src
	dst.SupportedEnvVarKeys = slices.Clone(src.SupportedEnvVarKeys)
	dst.OutputFiles = slices.Clone(src.OutputFiles)
	dst.Execution = cloneEngineExecution(src.Execution)
	if src.Plugins != nil {
		dst.Plugins = new(*src.Plugins)
		dst.Plugins.InstallArgs = slices.Clone(src.Plugins.InstallArgs)
	}
	if src.Installation != nil {
		dst.Installation = new(cloneEngineInstallation(*src.Installation))
	}
	if src.Durable != nil {
		durable := *src.Durable
		durable.Files = slices.Clone(src.Durable.Files)
		durable.Execution = cloneEngineExecution(src.Durable.Execution)
		durable.Installation = slices.Clone(src.Durable.Installation)
		for i, install := range durable.Installation {
			durable.Installation[i] = cloneEngineInstallation(install)
		}
		dst.Durable = &durable
	}
	if src.Manifest != nil {
		dst.Manifest = new(*src.Manifest)
		dst.Manifest.Files = slices.Clone(src.Manifest.Files)
		dst.Manifest.PathPrefixes = slices.Clone(src.Manifest.PathPrefixes)
	}
	if src.Network != nil {
		dst.Network = new(*src.Network)
		dst.Network.Defaults = slices.Clone(src.Network.Defaults)
		dst.Network.ProviderDomains = maps.Clone(src.Network.ProviderDomains)
	}
	if src.ConfigFile != nil {
		dst.ConfigFile = new(*src.ConfigFile)
	}
	if src.MCP != nil {
		dst.MCP = new(*src.MCP)
	}
	return dst
}

func cloneEngineInstallation(install EngineInstallationDefinition) EngineInstallationDefinition {
	install.Requirements = slices.Clone(install.Requirements)
	install.ExcludeDependencies = slices.Clone(install.ExcludeDependencies)
	//nolint:staticcheck // Preserve legacy metadata for diagnostics without sharing its pointer.
	if install.Cooldown != nil {
		install.Cooldown = new(*install.Cooldown)
	}
	return install
}

func cloneEngineExecution(src *EngineExecutionDefinition) *EngineExecutionDefinition {
	if src == nil {
		return nil
	}
	dst := *src
	dst.Args = slices.Clone(src.Args)
	dst.Env = maps.Clone(src.Env)
	return &dst
}
