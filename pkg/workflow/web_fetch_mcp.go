package workflow

const webFetchMCPServer = "web-fetch"

// The converter installs the fallback in the agent's MCP config, never in the
// gateway's backend config. Its stdio child therefore runs inside AWF.
func usesWebFetchMCP(input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.WebFetchFallback() && data.EffectiveTools().WebFetch != nil
}

func usesWebFetchMCPForEngine(engine CapabilityProvider, input engineInput) bool {
	data := engineSettings(input)
	return data != nil && data.EffectiveTools().WebFetch != nil && engine.UsesWebFetchFallback(data)
}
