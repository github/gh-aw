package model

import "github.com/github/gh-aw/pkg/workflow/model/engine"

type (
	CopilotSDKNPMProjectPin   = engine.CopilotSDKNPMProjectPin
	EngineConfig              = engine.EngineConfig
	InlineEngineDriver        = engine.InlineEngineDriver
	EngineAuthConfig          = engine.EngineAuthConfig
	DurableConfig             = engine.DurableConfig
	LLMProvider               = engine.LLMProvider
	CopilotModelRoutingConfig = engine.CopilotModelRoutingConfig
	AuthStrategy              = engine.AuthStrategy
	AuthDefinition            = engine.AuthDefinition
	RequestShape              = engine.RequestShape
	ModelSelection            = engine.ModelSelection
)

const (
	AuthStrategyAPIKey           = engine.AuthStrategyAPIKey
	AuthStrategyOAuthClientCreds = engine.AuthStrategyOAuthClientCreds
	AuthStrategyBearer           = engine.AuthStrategyBearer
)
