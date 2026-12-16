package cli

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/github/gh-aw/pkg/connectors"
	"github.com/github/gh-aw/pkg/nodejs"
)

type connectorDevelopmentPrepared struct {
	Arguments        map[string]any                `json:"arguments"`
	Intent           *connectors.SafeOutputRequest `json:"intent,omitempty"`
	ContentFormatted bool                          `json:"contentFormatted"`
}

//go:embed connector_development_node.cjs
var connectorDevelopmentSources embed.FS

type connectorDevelopmentNodeRequest struct {
	Runtime       string         `json:"runtime"`
	Plan          string         `json:"plan"`
	Capability    string         `json:"capability"`
	Name          string         `json:"name"`
	Arguments     map[string]any `json:"arguments"`
	FormatContent bool           `json:"formatContent"`
}

var prepareDevelopmentConnector = nodejs.Bind[connectorDevelopmentNodeRequest, json.RawMessage](
	nodejs.Embedded(connectorDevelopmentSources, ".").Module("connector_development_node.cjs"),
	"prepare",
)

// Only an explicitly trusted runtime path is loaded as code. No connector
// declaration, input, or credential is interpolated into the Node program.
func validateDevelopmentConnectorNode(ctx context.Context, path, encoded, capability, name string, args map[string]any, formatContent bool) (*connectorDevelopmentPrepared, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, errors.New("resolve --node-runtime path")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("--node-runtime must name a trusted local connector_runtime.cjs regular file")
	}
	if formatContent {
		info, err := os.Stat(filepath.Join(filepath.Dir(path), "connector_content.cjs"))
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("annotated safe-output publication requires the matching sibling connector_content.cjs; supply --node-runtime from a complete trusted matching runtime directory, not an isolated copied runtime file")
		}
	}
	request := connectorDevelopmentNodeRequest{
		Runtime:       path,
		Plan:          encoded,
		Capability:    capability,
		Name:          name,
		Arguments:     args,
		FormatContent: formatContent,
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rt := nodejs.New(nodejs.Options{Env: []string{}})
	defer rt.Close()
	raw, err := nodejs.Call(ctx, rt, prepareDevelopmentConnector, request)
	if err != nil || len(raw) > 2*connectors.MaxDocumentBytes+4096 {
		if formatContent {
			return nil, errors.New("shared Node connector publication conformance failed; sanitized titles must contain at least 20 Unicode code points and satisfy their declared bounds, and body bounds must fit the generated footer; ensure Node.js is installed and --node-runtime names a complete matching trusted runtime directory including connector_regex.cjs, connector_content.cjs and its dependencies; no credentials or provider requests were used")
		}
		return nil, errors.New("shared Node connector conformance failed; ensure Node.js is installed and --node-runtime names the matching trusted connector_runtime.cjs with its connector_regex.cjs sibling; no credentials or provider requests were used")
	}
	return decodeDevelopmentConnectorPreparation(raw, capability, formatContent)
}

func decodeDevelopmentConnectorPreparation(output []byte, capability string, formatContent bool) (*connectorDevelopmentPrepared, error) {
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	var prepared *connectorDevelopmentPrepared
	if err := decoder.Decode(&prepared); err != nil || prepared == nil {
		return nil, errors.New("shared Node connector conformance must return bounded JSON-only prepared arguments, without diagnostics or content on stdout")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("shared Node connector conformance returned extra output instead of one prepared JSON object")
	}
	if prepared.Arguments == nil || prepared.ContentFormatted != formatContent ||
		(capability == "safe-output" && prepared.Intent == nil) {
		return nil, errors.New("shared Node connector conformance did not return the required prepared arguments and staged intent")
	}
	return prepared, nil
}
