//go:build !integration

package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/nodejs"
	"github.com/github/gh-aw/pkg/nodejs/nodejstest"
	"github.com/stretchr/testify/require"
)

func TestRuntimeModelMetadataArtifactRoundTrip(t *testing.T) {
	if _, err := nodejs.Executable(); err != nil {
		t.Skip("node is required for the runtime metadata transport regression")
	}
	scripts, err := filepath.Abs(filepath.Join("..", "..", "actions", "setup", "js"))
	require.NoError(t, err)
	for _, test := range []struct{ status, model string }{
		{"observed", "gemini-3.8-flash"},
		{"substituted", "claude-sonnet-5"},
		{"unavailable", ""},
	} {
		t.Run(test.status, func(t *testing.T) {
			root := t.TempDir()
			// Exercise the real runner writer, artifact copy, conclusion collector,
			// session projection, and Go reader without invoking GitHub APIs.
			command := nodejstest.Command(t, nodejstest.Fixture(t, "runtime_model_attribution_runtime_model_metadata_artifact_round_trip.cjs"), scripts, root, test.status, test.model)
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s", output)
			conclusion := filepath.Join(root, "conclusion")
			info := loadAwInfoForEngineConfig(conclusion)
			require.NotNil(t, info)
			require.Equal(t, test.status, info.ModelSelection.Status)
			require.Equal(t, test.model, info.Model)
			cachePath := filepath.Join(root, "logs.jsonl")
			require.NoError(t, newCachedLogsJSONLWriter(cachePath).AppendAudit(ProcessedRun{
				Run: WorkflowRun{DatabaseID: 42, LogsPath: conclusion},
			}))
			cachedJSON, err := os.ReadFile(cachePath)
			require.NoError(t, err)
			var record cachedLogsJSONLRecord
			require.NoError(t, json.Unmarshal(cachedJSON, &record))
			require.Equal(t, test.model, record.Run.Model)
			require.Equal(t, test.model, record.Run.AwInfo.Model)
			require.Equal(t, test.status, record.Run.AwInfo.ModelSelection.Status)
			result := resolveEffectiveModelAttribution(conclusion, &AwInfo{Model: "configured-snapshot"}, nil, nil)
			require.Equal(t, test.model, result.Model)
			require.Equal(t, "gemini-3.8-flash", result.RequestedModel)
			require.NoError(t, os.RemoveAll(filepath.Join(conclusion, "runtime")))
			require.NoError(t, os.Remove(filepath.Join(conclusion, "aw_info.json")))
			// Usage-only downloads retain selection status and intentionally empty models.
			session, found, err := readSessionModelRouting(conclusion)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, test.status, session.awInfo().ModelSelection.Status)
			merged := mergeSessionModelRoutingAwInfo(conclusion, &AwInfo{Model: "configured-snapshot"})
			require.Equal(t, test.model, merged.Model)
			require.Equal(t, test.status, merged.ModelSelection.Status)
		})
	}
}

func TestUntrustedAgentModelSelectionDoesNotEstablishAttribution(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "agent"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "agent/aw_info.json"),
		[]byte(`{"engine_id":"copilot","model":"forged","model_selection":{"status":"observed","effective_model":"forged"}}`), 0600))
	info := loadAwInfoForEngineConfig(root)
	require.NotNil(t, info)
	require.Nil(t, info.ModelSelection)
	require.Empty(t, info.Model)
}

func TestRuntimeWorkflowInfoProvenance(t *testing.T) {
	for _, test := range []struct {
		name, component, phase, path string
		trusted                      bool
	}{
		{"runner", "workflow", "agent", "runtime/aw_info.json", true},
		{"agent component", "agent", "agent", "runtime/aw_info.json", false},
		{"wrong phase", "workflow", "detection", "runtime/aw_info.json", false},
		{"agent path", "workflow", "agent", "agent/aw_info.json", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			record := fmt.Sprintf(`{"type":"workflow.info","data":{"model":"","modelSelection":{"status":"unavailable","effectiveModel":""}},"provenance":{"component":%q,"phase":%q,"path":%q}}`+"\n",
				test.component, test.phase, test.path)
			require.NoError(t, os.WriteFile(filepath.Join(root, "aw_session.jsonl"), []byte(record), 0600))
			_, found, err := readSessionModelRouting(root)
			require.NoError(t, err)
			require.Equal(t, test.trusted, found)
		})
	}
}
