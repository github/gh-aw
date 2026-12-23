package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func connectorMap(parent map[string]any, key string) map[string]any {
	value, ok := parent[key].(map[string]any)
	if !ok {
		value = map[string]any{}
		parent[key] = value
	}
	return value
}

func connectorEnv(plan *connectors.Plan, config *WorkflowConnector) (map[string]any, error) {
	encoded, err := plan.EncodeJSON()
	if err != nil {
		return nil, err
	}
	env := map[string]any{"GH_AW_CONNECTOR_PLAN": encoded}
	for _, secret := range plan.Secrets() {
		if config.AzureRoute(secret) != nil {
			env[connectorAzureSocketPrefix+secret] = path.Join(connectorAzureMount(secret), "token.sock")
			continue
		}
		env["GH_AW_CONNECTOR_SECRET_"+secret] = connectorSecretExpression(config, secret)
	}
	return env, nil
}

func connectorAgentAdapter(config *WorkflowConnector) (map[string]any, error) {
	env, err := connectorEnv(config.Agent, config)
	if err != nil {
		return nil, err
	}
	mounts := []string{constants.DefaultGhAwMount}
	for _, secret := range config.Agent.Secrets() {
		if config.AzureRoute(secret) != nil {
			mounts = append(mounts, "${{ "+connectorAzureDirectory(secret)+" }}:"+connectorAzureMount(secret)+":ro")
		}
	}
	return map[string]any{
		"type": "stdio", "container": constants.DefaultNodeAlpineLTSImage,
		"entrypoint": "node", "entrypointArgs": []string{constants.GhAwRootDirShell + "/actions/connector_runtime.cjs", "serve"},
		"mounts": mounts, "env": env, "allowed": config.Agent.ToolNames(),
	}, nil
}

func (c *resolver) expandWorkflowConnectors(frontmatter map[string]any, configs map[string]*WorkflowConnector) error {
	// Consume only connector grammar. Authored source remains in SourceDocument
	// and frontmatter lines; downstream built-in processing sees native configs.
	delete(frontmatter, "connectors")
	for _, alias := range sliceutil.SortedKeys(configs) {
		config := configs[alias]
		if config.Agent != nil {
			tools := connectorMap(frontmatter, "mcp-servers")
			name := alias
			if _, exists := tools[name]; exists {
				return fmt.Errorf("mcp-servers.%s conflicts with generated connector MCP server", name)
			}
			adapter, err := connectorAgentAdapter(config)
			if err != nil {
				return err
			}
			tools[name] = adapter
		}
		if config.SafeOutputs != nil {
			if err := c.expandConnectorSafeOutputs(frontmatter, alias, config); err != nil {
				return err
			}
		}
	}
	return nil
}

func connectorSafeOutputName(alias, operation string) string {
	return alias + "-" + operation
}

func connectorEnvPrefix(alias string) string {
	return "GH_AW_CONNECTOR_" + strconv.Itoa(len(alias)) + "_" + strings.ToUpper(strings.ReplaceAll(alias, "-", "_")) + "_"
}

func connectorCredentialEnvPrefix(alias string) string {
	return connectorEnvPrefix(alias) + "SECRET_"
}

func (c *resolver) expandConnectorSafeOutputs(frontmatter map[string]any, alias string, config *WorkflowConnector) error {
	safeOutputs := connectorMap(frontmatter, "safe-outputs")
	scripts := connectorMap(safeOutputs, "scripts")
	env := connectorMap(safeOutputs, "env")
	planEnvName := connectorEnvPrefix(alias) + "PLAN"
	if _, exists := env[planEnvName]; exists {
		return fmt.Errorf("safe-outputs.env.%s conflicts with a compiler-owned connector plan", planEnvName)
	}
	prefix := connectorCredentialEnvPrefix(alias)
	for _, secret := range config.SafeOutputs.Secrets() {
		name := prefix + secret
		if _, exists := env[name]; exists {
			return fmt.Errorf("safe-outputs.env.%s conflicts with a connector credential", name)
		}
		liveCondition, enabled, err := connectorCredentialLiveCondition(config, secret, connectorStagedValue(safeOutputs["staged"]), c.dryRun || c.trialMode || c.forceStaged)
		if err != nil {
			return err
		}
		if !enabled {
			continue
		}
		env[name] = connectorSecretExpression(config, secret)
		if liveCondition != "" {
			env[name] = "${{ " + liveCondition + " && (" +
				conditions.StripExpressionWrapper(connectorSecretExpression(config, secret)) + ") || '' }}"
		}
	}
	encoded, err := config.SafeOutputs.EncodeJSON()
	if err != nil {
		return err
	}
	var planJSON bytes.Buffer
	if err := json.Compact(&planJSON, []byte(encoded)); err != nil {
		return fmt.Errorf("serialize connector plan environment: %w", err)
	}
	config.SafeOutputPlan = planJSON.String()
	operationSecrets, err := connectorOperationSecrets(config.SafeOutputs)
	if err != nil {
		return err
	}
	for _, operation := range config.SafeOutputs.SafeOutputNames() {
		name := connectorSafeOutputName(alias, operation)
		if len(name) > 128 {
			return fmt.Errorf("connector effect tool name %q exceeds 128 bytes; use a shorter service alias", name)
		}
		if _, exists := scripts[name]; exists {
			return fmt.Errorf("safe-outputs.scripts.%s conflicts with a connector effect", name)
		}
		inputs, err := config.SafeOutputs.Inputs("safe-output", operation)
		if err != nil {
			return err
		}
		scripts[name] = map[string]any{
			"description": fmt.Sprintf("Request %s/%s; validated and executed outside the agent credential boundary.", alias, operation),
			"inputs":      connectorSafeOutputInputs(inputs),
			"script":      connectorSafeOutputScript(planEnvName, operation, prefix, operationSecrets[operation], c.dryRun || c.trialMode || c.forceStaged, config.SafeOutputs.UsesStagedFile(operation), config),
		}
	}
	return nil
}

func (c *resolver) attachConnectorInputSchemas(data *WorkflowData) error {
	for alias, config := range data.Connectors.Resolved {
		if config.SafeOutputs == nil {
			continue
		}
		for _, operation := range config.SafeOutputs.SafeOutputNames() {
			name := connectorSafeOutputName(alias, operation)
			if data.SafeOutputs == nil || data.SafeOutputs.Scripts[name] == nil {
				return fmt.Errorf("connector effect %q was lost during safe-output configuration merging", name)
			}
			schema, err := config.SafeOutputs.InputSchema("safe-output", operation)
			if err != nil {
				return err
			}
			data.SafeOutputs.Scripts[name].ConnectorInputSchema = schema
			data.SafeOutputs.Scripts[name].ConnectorDryRun = c.dryRun
			options := config.OperationOptions(operation)
			data.SafeOutputs.Scripts[name].Max = options.Max
			data.SafeOutputs.Scripts[name].ConnectorOptions = &options
			contentConfig := map[string]any{}
			if data.SafeOutputs.Footer != nil {
				contentConfig["footer"] = *data.SafeOutputs.Footer
			}
			if data.SafeOutputs.BodyFooter != "" {
				contentConfig["body_footer"] = data.SafeOutputs.BodyFooter
			}
			encodedConfig, err := json.Marshal(contentConfig)
			if err != nil {
				return fmt.Errorf("encode connector content configuration: %w", err)
			}
			// Emit the trusted defaults as a JSON object literal (a JS expression).
			// json.Marshal escapes <, >, &, U+2028 and U+2029, so the literal is
			// safe to embed. Avoid base64 decode chains, which static scanners
			// (runner-guard RGS-018) flag as obfuscated payload execution.
			data.SafeOutputs.Scripts[name].Script = "const connectorContentDefaults = " + string(encodedConfig) + ";\n" +
				data.SafeOutputs.Scripts[name].Script
		}
		// Imports may contribute the final global staged value after expansion.
		// Narrow existing compiler-owned env entries again after that merge.
		for _, secret := range config.SafeOutputs.Secrets() {
			name := connectorCredentialEnvPrefix(alias) + secret
			if _, exists := data.SafeOutputs.Env[name]; !exists {
				continue
			}
			live, enabled, err := connectorCredentialLiveCondition(config, secret, data.SafeOutputs.Staged, false)
			if err != nil {
				return err
			}
			if !enabled {
				delete(data.SafeOutputs.Env, name)
			} else if live != "" {
				data.SafeOutputs.Env[name] = "${{ " + live + " && (" + conditions.StripExpressionWrapper(connectorSecretExpression(config, secret)) + ") || '' }}"
			}
		}
	}
	if data.SafeOutputs != nil && data.SafeOutputs.ReportIncomplete != nil && data.SafeOutputs.ReportIncomplete.Implicit {
		value := safeoutputs.DefaultReportIncompleteCreateIssue(data.SafeOutputs)
		data.SafeOutputs.ReportIncomplete.CreateIssue = &value
	}
	return nil
}

func connectorSafeOutputInputs(inputs map[string]connectors.Input) map[string]any {
	result := map[string]any{}
	for name, input := range inputs {
		inputType := input.Type
		if inputType == "integer" {
			inputType = "number"
		}
		field := map[string]any{"type": inputType, "required": input.Required}
		if input.MaxLength > 0 {
			field["max-length"] = input.MaxLength
		}
		if len(input.Enum) > 0 {
			options := make([]any, 0, len(input.Enum))
			for _, value := range input.Enum {
				options = append(options, value)
			}
			field["type"], field["options"] = "choice", options
		}
		result[name] = field
	}
	return result
}

func connectorSafeOutputScript(planEnvName, operation, prefix string, secrets []string, staged, binary bool, config *WorkflowConnector) string {
	var script strings.Builder
	script.WriteString("const { spawnSync } = require('node:child_process');\n")
	script.WriteString("const { join } = require('node:path');\n")
	script.WriteString("const { isStagedMode } = require('./safe_output_helpers.cjs');\n")
	script.WriteString("const { connectorEffectBindings } = require('./connector_effect_bindings.cjs');\n")
	script.WriteString("const { decodePlan } = require('./connector_runtime.cjs');\n")
	script.WriteString("const { formatConnectorArguments } = require('./connector_content.cjs');\n")
	fmt.Fprintf(&script, "const staged = %t || isStagedMode(typeof config === 'undefined' ? undefined : config);\n", staged) //nolint:fprintferrorunchecked // strings.Builder cannot fail.
	script.WriteString("const input = Object.fromEntries(Object.entries(item).filter(([key]) => !['type', 'output_id', 'depends-on', 'depends_on'].includes(key)));\n")
	fmt.Fprintf(&script, "const plan = process.env[%q];\n", planEnvName)                                                                   //nolint:fprintferrorunchecked // strings.Builder cannot fail.
	fmt.Fprintf(&script, "if (!plan) throw new Error('Compiler-owned connector plan environment variable %s is missing');\n", planEnvName) //nolint:fprintferrorunchecked // strings.Builder cannot fail.
	script.WriteString("const env = { GH_AW_CONNECTOR_PLAN: plan };\n")
	script.WriteString("const contentConfig = { ...(typeof connectorContentDefaults === 'undefined' ? {} : connectorContentDefaults), ...(typeof config === 'undefined' ? {} : config) };\n")
	if binary {
		script.WriteString("if (!staged) env.GH_AW_CONNECTOR_FILE_ROOT = join(process.env.RUNNER_TEMP, 'gh-aw', 'safeoutputs', 'upload-artifacts');\n")
	}
	fmt.Fprintf(&script, "const args = formatConnectorArguments(decodePlan(env.GH_AW_CONNECTOR_PLAN), %q, input, { config: contentConfig });\n", operation) //nolint:fprintferrorunchecked // strings.Builder cannot fail.
	script.WriteString("const bindings = staged ? null : connectorEffectBindings(temporaryIdMap, env.GH_AW_CONNECTOR_PLAN);\n")
	script.WriteString("if (!staged) Object.assign(env, bindings.env);\n")
	for _, secret := range secrets {
		childPrefix := "GH_AW_CONNECTOR_SECRET_"
		if config != nil && config.AzureRoute(secret) != nil {
			childPrefix = connectorAzureSocketPrefix
		}
		fmt.Fprintf(&script, "if (!staged) env[%q] = process.env[%q];\n", childPrefix+secret, prefix+secret) //nolint:fprintferrorunchecked // strings.Builder cannot fail.
	}
	fmt.Fprintf(&script, "const result = spawnSync(process.execPath, [join(process.env.RUNNER_TEMP, 'gh-aw', 'actions', 'connector_runtime.cjs'), 'invoke', 'safe-output', %q, staged ? '--stage' : '--allow-writes'], { input: JSON.stringify(args), encoding: 'utf8', env, timeout: 25000, maxBuffer: 2097152 });\n", operation) //nolint:fprintferrorunchecked // strings.Builder cannot fail.
	script.WriteString("if (result.error || result.status !== 0) throw new Error('Connector effect failed; no retry performed: ' + (result.error?.message || result.stderr));\n")
	script.WriteString("const output = JSON.parse(result.stdout);\n")
	script.WriteString("if (!staged) bindings.record(output);\n")
	script.WriteString("return output;\n")
	return script.String()
}

func (c *compilation) generateAgentConnectorSteps(result *agentResult, yaml *strings.Builder, data *WorkflowData, routes connectorRoutes) error {
	if err := validateConnectorContextInputs(data); err != nil {
		return err
	}
	result.addGenerated(yaml, c.connectorGitHubAppSteps(data, "agent", routes))
	yaml.WriteString(strings.Join(c.connectorIdentitySteps(data, "agent", routes), ""))
	return nil
}

// Preserve validation of legacy context selections without fetching their data.
func validateConnectorContextInputs(data *WorkflowData) error {
	for _, alias := range sliceutil.SortedKeys(data.Connectors.Resolved) {
		config := data.Connectors.Resolved[alias]
		if config.Context == nil {
			continue
		}
		for _, name := range sliceutil.SortedKeys(config.ContextArgs) {
			args, err := json.Marshal(config.ContextArgs[name])
			if err != nil {
				return err
			}
			if strings.Contains(string(args), "${{") {
				return errors.New("connector context inputs must be literal values, not Actions expressions")
			}
		}
	}
	return nil
}
