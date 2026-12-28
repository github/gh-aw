package workflow

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var piSubagentToolNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_*-]+$`)

func validatePiSubagents(run *EngineRun) error {
	if run == nil || run.EngineConfig() == nil || run.ResolvedRuntime() == nil || run.ResolvedRuntime().GetID() != "pi" {
		return nil
	}
	provider := piConfiguredProvider(run)
	seen := make(map[string]struct{})
	agents := run.SubAgents()
	for _, agent := range agents {
		parsed, err := parser.ExtractFrontmatterFromContent(agent.Content)
		if err != nil {
			return fmt.Errorf("pi sub-agent %q has invalid frontmatter: %w", agent.Name, err)
		}
		name := agent.Name
		if value, ok := parsed.Frontmatter["name"]; ok {
			explicitName, valid := value.(string)
			if !valid || explicitName != name {
				return fmt.Errorf("pi sub-agent %q name must match its ## agent: heading marker", name)
			}
		}
		if _, duplicate := seen[name]; duplicate {
			return fmt.Errorf("pi sub-agent %q is defined more than once across workflow imports", name)
		}
		seen[name] = struct{}{}
		description, ok := parsed.Frontmatter["description"].(string)
		if !ok || strings.TrimSpace(description) == "" {
			return fmt.Errorf("pi sub-agent %q requires a non-empty description in its frontmatter", name)
		}
		if value, ok := parsed.Frontmatter["model"]; ok {
			if err := validatePiSubagentModel(name, value, provider); err != nil {
				return err
			}
		}
		if err := validatePiSubagentTools(name, parsed.Frontmatter["tools"]); err != nil {
			return err
		}
	}
	driver := run.EngineConfig().Driver
	if (len(agents) > 0 || run.EngineConfig().ChildSessions) && driver != "" &&
		driver != "pi_agent_core_driver.cjs" && driver != "pi_rpc_driver.cjs" {
		return fmt.Errorf("pi child sessions require the built-in CLI, SDK, or RPC driver; custom driver %q does not load managed delegation", driver)
	}
	if len(agents) > 0 || run.EngineConfig().ChildSessions {
		if _, err := piSubagentToolArgs(run.EngineConfig().Args); err != nil {
			return err
		}
	}
	return nil
}

func validatePiSubagentModel(name string, value any, provider string) error {
	model, valid := value.(string)
	if !valid || strings.TrimSpace(model) == "" {
		return fmt.Errorf("pi sub-agent %q model must be a non-empty string", name)
	}
	if conditions.ContainsExpression(model) || strings.ContainsAny(model, "*[]") {
		return fmt.Errorf("pi sub-agent %q model must be a literal model or alias, not a glob or expression", name)
	}
	if isReservedRouterModelName(model) {
		_, err := routerModelMode(fmt.Sprintf("pi sub-agent %q model", name), strings.TrimSpace(model))
		return err
	}
	identifier, err := ParseModelIdentifier(model)
	if err != nil {
		return fmt.Errorf("pi sub-agent %q has invalid model %q: %w", name, model, err)
	}
	if identifier.Provider != "" && piSubagentProvider(identifier.Provider) != piSubagentProvider(provider) {
		return fmt.Errorf("pi sub-agent %q model %q must use the parent's provider %q", name, model, provider)
	}
	for key, value := range identifier.Params {
		if key != "effort" {
			return fmt.Errorf("pi sub-agent %q model supports only the effort parameter", name)
		}
		switch value {
		case "none", "minimal", "low", "medium", "high", "xhigh", "max":
		default:
			return fmt.Errorf("pi sub-agent %q has unsupported thinking effort %q; valid values are none, minimal, low, medium, high, xhigh, max", name, value)
		}
	}
	return nil
}

func validatePiSubagentTools(name string, value any) error {
	if value == nil {
		return nil
	}
	var tools []any
	switch typed := value.(type) {
	case string:
		for tool := range strings.SplitSeq(typed, ",") {
			tools = append(tools, strings.TrimSpace(tool))
		}
	case []any:
		tools = typed
	default:
		return fmt.Errorf("pi sub-agent %q tools must be a list of tool names, got %T", name, value)
	}
	for i, tool := range tools {
		if toolName, ok := tool.(string); !ok || !piSubagentToolNamePattern.MatchString(toolName) {
			return fmt.Errorf("pi sub-agent %q tools must be a list of tool names; entry %d is invalid: %v", name, i+1, tool)
		}
	}
	return nil
}

func piSubagentProvider(provider string) string {
	switch provider {
	case "github", "github-copilot", "copilot":
		return "copilot"
	case "codex", "openai":
		return "openai"
	case "gemini", "google":
		return "google"
	default:
		return provider
	}
}
