package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var mcpDiagnosticArgument = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

// CallMCP forwards only selected, exact allowlisted remote tools after enforcing
// argument and resource constraints locally. Remote readOnly annotations are
// advisory; operators must approve tools and provision least-privilege tokens.
func (p *Plan) CallMCP(ctx context.Context, runtime Runtime, registration, tool string, args map[string]any) (*mcp.CallToolResult, error) {
	server, err := p.authorizeMCP(runtime, registration, tool, args)
	if err != nil {
		return nil, err
	}
	client := boundedClient(runtime.Client)
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	proxy := &mcpTransport{base: transport, plan: p, runtime: runtime, server: server}
	client.Transport = proxy
	ctx, cancel := context.WithTimeout(ctx, client.Timeout)
	defer cancel()
	mcpClient := mcp.NewClient(&mcp.Implementation{Name: "gh-aw-connector", Version: "v1"}, &mcp.ClientOptions{
		MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true},
	})
	session, err := mcpClient.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: server.URL, HTTPClient: client, MaxRetries: -1,
		DisableStandaloneSSE: true, MaxEventSize: server.MaxResponseBytes,
	}, nil)
	if err != nil {
		return nil, proxy.sanitizedError("connector HTTP MCP connection failed; no credential fallback performed")
	}
	defer func() {
		if err := session.Close(); err != nil {
			log.Printf("close connector MCP session: %v", err)
		}
	}()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, proxy.sanitizedError("connector HTTP MCP tool request failed")
	}
	if result == nil {
		return nil, errors.New("connector HTTP MCP tool returned an invalid result")
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > server.MaxResponseBytes {
		return nil, errors.New("connector HTTP MCP result exceeds its byte bound")
	}
	if result.IsError {
		for name, input := range server.Tools[tool].Inputs {
			if input.Type != "array" || !mcpDiagnosticArgument.MatchString(name) {
				continue
			}
			diagnostic := "'arguments." + name + "' field for the tool call is required and must be a JSON array."
			for _, content := range result.Content {
				if text, ok := content.(*mcp.TextContent); ok && strings.Contains(text.Text, diagnostic) {
					return nil, fmt.Errorf("connector HTTP MCP upstream tool error (untrusted): argument %q is required and must be a JSON array", name)
				}
			}
		}
		return nil, errors.New("connector HTTP MCP upstream tool error; provider details withheld")
	}
	if result.NeedsInput() {
		return nil, errors.New("connector HTTP MCP tool requires unsupported interactive input")
	}
	return result, nil
}

func (p *Plan) authorizeMCP(runtime Runtime, registration, tool string, args map[string]any) (HTTPMCP, error) {
	if runtime.Phase != "agent" || !slices.Contains(p.binding.HTTPMCP, registration) {
		return HTTPMCP{}, errors.New("HTTP MCP registration is not selected or runtime phase is not agent")
	}
	server, ok := p.spec.HTTPMCP[registration]
	if !ok {
		return HTTPMCP{}, errors.New("unknown HTTP MCP registration")
	}
	constraints, ok := server.Tools[tool]
	if !ok {
		return HTTPMCP{}, errors.New("HTTP MCP tool is not in the exact allowlist")
	}
	if err := runtime.checkOrigin(server.URL); err != nil {
		return HTTPMCP{}, err
	}
	if err := validateArguments(constraints.Inputs, constraints.Resources, p.connection.Resources, args); err != nil {
		return HTTPMCP{}, err
	}
	return server, nil
}

type mcpTransport struct {
	base          http.RoundTripper
	plan          *Plan
	runtime       Runtime
	server        HTTPMCP
	failureStatus atomic.Int32
}

type mcpHTTPError struct {
	message string
	status  int
}

func (failure *mcpHTTPError) Error() string {
	return fmt.Sprintf("%s (HTTP status %d)", failure.message, failure.status)
}

func (transport *mcpTransport) sanitizedError(message string) error {
	if status := transport.failureStatus.Load(); status != 0 {
		return &mcpHTTPError{message: message, status: int(status)}
	}
	return errors.New(message)
}

func (transport *mcpTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	// No server-selected redirect, session URL or origin may receive credentials.
	if request.URL.String() != transport.server.URL {
		return nil, errors.New("HTTP MCP transport cannot change its fixed endpoint")
	}
	request = request.Clone(request.Context())
	request.Header = request.Header.Clone()
	for name, value := range transport.server.Headers {
		request.Header.Set(name, value)
	}
	if err := transport.plan.authenticate(request.Context(), transport.runtime, transport.server.Credential, request); err != nil {
		return nil, err
	}
	response, err := transport.base.RoundTrip(request)
	if err != nil {
		return nil, errors.New("HTTP MCP transport failed")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		transport.failureStatus.CompareAndSwap(0, int32(response.StatusCode))
	}
	response.Body = http.MaxBytesReader(nil, response.Body, int64(transport.server.MaxResponseBytes))
	return response, nil
}

// MCPServer exposes constrained REST read tools and real HTTP MCP proxies using
// the same MCP protocol consumed by the existing gateway. Run it behind the
// gateway using a trusted host adapter; never render remote registrations
// directly into engine config, which would bypass local argument checks.
func (p *Plan) MCPServer(runtime Runtime) (*mcp.Server, error) {
	if runtime.Phase != "agent" {
		return nil, errors.New("connector MCP server requires an agent-phase runtime")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "gh-aw-connectors", Version: "v1"}, nil)
	for _, name := range p.binding.MCP {
		tool := p.spec.MCP[name]
		schema, err := p.InputSchema("mcp", name)
		if err != nil {
			return nil, err
		}
		server.AddTool(&mcp.Tool{Name: tool.Tool, InputSchema: schema}, p.readToolHandler(runtime, name))
	}
	for _, registration := range p.binding.HTTPMCP {
		for tool, constraints := range p.spec.HTTPMCP[registration].Tools {
			name := registration + "__" + tool
			server.AddTool(&mcp.Tool{Name: name, InputSchema: inputSchema(constraints.Inputs)}, p.remoteToolHandler(runtime, registration, tool))
		}
	}
	return server, nil
}

func (p *Plan) readToolHandler(runtime Runtime, name string) mcp.ToolHandler {
	return func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := decodeToolArguments(request)
		if err != nil {
			return toolError(err), nil
		}
		result, err := p.Execute(ctx, runtime, "mcp", name, args)
		if err != nil {
			return toolError(err), nil
		}
		data, err := json.Marshal(result)
		if err != nil {
			return toolError(err), nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil
	}
}

func (p *Plan) remoteToolHandler(runtime Runtime, registration, tool string) mcp.ToolHandler {
	return func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := decodeToolArguments(request)
		if err != nil {
			return toolError(err), nil
		}
		result, err := p.CallMCP(ctx, runtime, registration, tool, args)
		if err != nil {
			return toolError(err), nil
		}
		// Treat all provider content as untrusted, including remote annotations.
		data, err := json.Marshal(map[string]any{"untrusted": true, "connector": p.spec.ID, "result": result})
		if err != nil {
			return toolError(err), nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil
	}
}

func decodeToolArguments(request *mcp.CallToolRequest) (map[string]any, error) {
	if request.Params == nil || len(request.Params.Arguments) > MaxDocumentBytes {
		return nil, errors.New("connector MCP arguments are missing or exceed the byte bound")
	}
	if len(request.Params.Arguments) == 0 {
		return map[string]any{}, nil
	}
	var args map[string]any
	if err := decodeJSON(request.Params.Arguments, &args); err != nil || args == nil {
		return nil, errors.New("connector MCP arguments must be a JSON object")
	}
	return args, nil
}

func toolError(err error) *mcp.CallToolResult {
	result := &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
	var failure *mcpHTTPError
	if errors.As(err, &failure) {
		result.StructuredContent = map[string]int{"httpStatus": failure.status}
	}
	return result
}

func inputSchema(inputs map[string]Input) map[string]any {
	properties := map[string]any{}
	required := []string{}
	for name, input := range inputs {
		properties[name] = inputProperty(input)
		if input.Required {
			required = append(required, name)
		}
	}
	slices.Sort(required)
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

func inputProperty(input Input) map[string]any {
	property := map[string]any{"type": input.Type}
	if input.Type == "array" && input.Items != nil {
		property["items"] = inputProperty(*input.Items)
		property["minItems"] = input.MinItems
		property["maxItems"] = input.MaxItems
	}
	if input.Type == "string" {
		property["maxLength"] = input.MaxLength
		if input.MinLength > 0 || input.Sanitize == "title" {
			minimum := input.MinLength
			if input.Sanitize == "title" && minimum < 20 {
				minimum = 20
			}
			property["minLength"] = minimum
		}
	}
	if len(input.Enum) != 0 {
		property["enum"] = input.Enum
	}
	if input.Pattern != "" {
		property["pattern"] = input.Pattern
	}
	if input.Minimum != nil {
		property["minimum"] = *input.Minimum
	}
	if input.Maximum != nil {
		property["maximum"] = *input.Maximum
	}
	return property
}

func validateToolNames(spec ConnectorSpec, binding Binding) error {
	names := map[string]struct{}{}
	for _, name := range binding.MCP {
		tool := spec.MCP[name].Tool
		if _, exists := names[tool]; exists {
			return fmt.Errorf("connector MCP tool name collision %q", tool)
		}
		names[tool] = struct{}{}
	}
	for _, name := range binding.HTTPMCP {
		for tool := range spec.HTTPMCP[name].Tools {
			full := name + "__" + tool
			_, exists := names[full]
			if exists || len(full) > 128 || strings.ContainsAny(full, "*?") {
				return fmt.Errorf("connector MCP tool name collision or excessive length %q", full)
			}
			names[full] = struct{}{}
		}
	}
	return nil
}
