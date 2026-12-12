package workflow

import (
	"errors"
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

func (c *Compiler) resolveSandbox(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (sandbox.Config, error) {
	mainCfg, err := decodeSection(frontmatter, sandbox.FieldName, sandbox.Decode)
	if err != nil {
		return sandbox.Config{}, err
	}
	var importedCfgs []sandbox.Config
	if importsResult != nil {
		for _, imp := range importsResult.Frontmatters {
			section, exists := imp.Frontmatter[sandbox.FieldName]
			if !exists {
				continue
			}
			if cfg := sandbox.DecodeImport(section); cfg.Configured() {
				importedCfgs = append(importedCfgs, cfg)
			}
		}
	}
	return sandbox.Resolve(mainCfg, importedCfgs), nil
}

func resolveStrictSandbox(cfg sandbox.Config, strict bool) (sandbox.Config, error) {
	if !strict {
		return cfg, nil
	}
	if err := cfg.ValidateStrictCustomization(); err != nil {
		return cfg, err
	}
	return cfg.WithStrictAgentDefault(), nil
}

func applySandboxCacheMemoryWritePaths(workflowData *WorkflowData, cacheMemoryConfig *CacheMemoryConfig) {
	if workflowData == nil || cacheMemoryConfig == nil || len(cacheMemoryConfig.Caches) == 0 {
		return
	}
	paths := make([]string, 0, len(cacheMemoryConfig.Caches))
	for _, cache := range cacheMemoryConfig.Caches {
		paths = append(paths, cacheMemoryDirFor(cache.ID))
	}
	workflowData.Slices.Sandbox = workflowData.Slices.Sandbox.WithAllowWritePaths(paths...)
	workflowData.SandboxConfig = sandboxConfigFromSlice(workflowData.Slices.Sandbox)
}

func applySandboxRepoMemoryWritePaths(workflowData *WorkflowData, repoMemoryConfig *RepoMemoryConfig) {
	if workflowData == nil || repoMemoryConfig == nil || len(repoMemoryConfig.Memories) == 0 {
		return
	}
	paths := make([]string, 0, len(repoMemoryConfig.Memories))
	for _, memory := range repoMemoryConfig.Memories {
		if memory.Ledger != nil {
			continue
		}
		paths = append(paths, constants.TmpRepoMemoryDir+memory.ID)
	}
	if len(paths) == 0 {
		return
	}
	workflowData.Slices.Sandbox = workflowData.Slices.Sandbox.WithAllowWritePaths(paths...)
	workflowData.SandboxConfig = sandboxConfigFromSlice(workflowData.Slices.Sandbox)
}

// sandboxConfigFromSlice builds the WorkflowData.SandboxConfig compatibility
// struct from a resolved sandbox slice without sharing mutable slice/map
// storage with workflowData.Slices.Sandbox.
func sandboxConfigFromSlice(cfg sandbox.Config) *SandboxConfig {
	if !cfg.Configured() {
		return nil
	}
	cloned := cfg.Clone()
	out := &SandboxConfig{
		Type:   cloned.Type,
		Config: cloned.Config,
	}
	if a := cloned.Agent; a != nil {
		var modelFallback *TemplatableBool
		if a.ModelFallback != nil {
			v := TemplatableBool(*a.ModelFallback)
			modelFallback = &v
		}
		out.Agent = &AgentSandboxConfig{
			ID:                 a.ID,
			Type:               a.Type,
			Version:            a.Version,
			ChecksumsSHA256:    a.ChecksumsSHA256,
			EnclaveDebugPublic: a.EnclaveDebugPublic,
			HostGitHubToken:    a.HostGitHubToken,
			Platform:           a.Platform,
			Runtime:            a.Runtime,
			NVX:                a.NVX,
			AllowHostPorts:     a.AllowHostPorts,
			Disabled:           a.Disabled,
			Config:             a.Config,
			Command:            a.Command,
			Args:               a.Args,
			Env:                a.Env,
			Mounts:             a.Mounts,
			Memory:             a.Memory,
			ModelFallback:      modelFallback,
			TokenSteering:      a.TokenSteering,
			Targets:            a.Targets,
			Images:             a.Images,
			CACert:             a.CACert,
		}
	}
	if m := cloned.MCP; m != nil {
		out.MCP = &MCPGatewayRuntimeConfig{
			Container:            m.Container,
			Version:              m.Version,
			Entrypoint:           m.Entrypoint,
			Args:                 m.Args,
			EntrypointArgs:       m.EntrypointArgs,
			Env:                  m.Env,
			Port:                 m.Port,
			AgentID:              m.AgentID,
			Domain:               m.Domain,
			Mounts:               m.Mounts,
			PayloadDir:           m.PayloadDir,
			PayloadPathPrefix:    m.PayloadPathPrefix,
			PayloadSizeThreshold: m.PayloadSizeThreshold,
			TrustedBots:          m.TrustedBots,
			KeepaliveInterval:    m.KeepaliveInterval,
		}
	}
	return out
}

// sandboxSliceFromConfig adapts a compatibility *SandboxConfig into a
// sandbox.Config so existing validators can delegate directly to the slice.
func sandboxSliceFromConfig(cfg *SandboxConfig) sandbox.Config {
	if cfg == nil {
		return sandbox.Config{}
	}
	out := sandbox.Config{
		Type:   cfg.Type,
		Config: cfg.Config,
	}
	if a := cfg.Agent; a != nil {
		var modelFallback *string
		if a.ModelFallback != nil {
			s := a.ModelFallback.String()
			modelFallback = &s
		}
		out.Agent = &sandbox.AgentConfig{
			ID:                 a.ID,
			Type:               a.Type,
			Version:            a.Version,
			ChecksumsSHA256:    a.ChecksumsSHA256,
			EnclaveDebugPublic: a.EnclaveDebugPublic,
			HostGitHubToken:    a.HostGitHubToken,
			Platform:           a.Platform,
			Runtime:            a.Runtime,
			NVX:                a.NVX,
			AllowHostPorts:     slices.Clone(a.AllowHostPorts),
			Disabled:           a.Disabled,
			Config:             a.Config,
			Command:            a.Command,
			Args:               slices.Clone(a.Args),
			Env:                maps.Clone(a.Env),
			Mounts:             slices.Clone(a.Mounts),
			Memory:             a.Memory,
			ModelFallback:      modelFallback,
			TokenSteering:      a.TokenSteering,
			Targets:            a.Targets,
			Images:             maps.Clone(a.Images),
			CACert:             a.CACert,
		}
	}
	if m := cfg.MCP; m != nil {
		out.MCP = &sandbox.MCPConfig{
			Container:            m.Container,
			Version:              m.Version,
			Entrypoint:           m.Entrypoint,
			Args:                 slices.Clone(m.Args),
			EntrypointArgs:       slices.Clone(m.EntrypointArgs),
			Env:                  maps.Clone(m.Env),
			Port:                 m.Port,
			AgentID:              m.AgentID,
			Domain:               m.Domain,
			Mounts:               slices.Clone(m.Mounts),
			PayloadDir:           m.PayloadDir,
			PayloadPathPrefix:    m.PayloadPathPrefix,
			PayloadSizeThreshold: m.PayloadSizeThreshold,
			TrustedBots:          slices.Clone(m.TrustedBots),
			KeepaliveInterval:    m.KeepaliveInterval,
		}
	}
	return out
}

func wrapSandboxValidationError(err error) error {
	if err == nil {
		return nil
	}
	var ve *sandbox.ValidationError
	if errors.As(err, &ve) {
		return NewValidationError(ve.Field, ve.Value, ve.Reason, ve.Suggestion)
	}
	var ce *sandbox.ConfigError
	if errors.As(err, &ce) {
		return NewConfigurationError(ce.ConfigKey, ce.Value, ce.Reason, ce.Suggestion)
	}
	return err
}
