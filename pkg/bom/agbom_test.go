package bom

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgBOMUpstreamFixture(t *testing.T) {
	data, err := os.ReadFile("acs/testdata/sample-agbom-v0.1.0.json")
	require.NoError(t, err)
	require.NoError(t, ValidateAgBOM(data))
	var document map[string]any
	require.NoError(t, json.Unmarshal(data, &document))
	expected := document["agbom_hash"]
	delete(document, "agbom_hash")
	hash, err := AgBOMDigest(document)
	require.NoError(t, err)
	require.Equal(t, expected, hash)
	document["generated_at"] = "2026-12-05T12:00:00Z"
	generated, err := ExportAgBOM(document)
	require.NoError(t, err)
	require.NoError(t, ValidateAgBOM(generated))
	require.ErrorContains(t, ValidateAgBOM([]byte(`{"agbom_version":"0.1.0","agent":{"agent_id":"test"},"components":[{"id":"s","type":"skill","name":"partial"}]}`)), "schemas")
}

func TestValidateAgBOMRejectsCycloneDX(t *testing.T) {
	require.ErrorContains(t, ValidateAgBOM([]byte(`{"bomFormat":"CycloneDX","specVersion":"1.7","metadata":{"component":{"properties":[{"name":"gh-aw:kind","value":"obom"}]}}}`)), "expected ACS AgBOM version")
}

func TestAgBOMCanonicalDocumentHash(t *testing.T) {
	const preimage = `{"agbom_version":"0.1.0","agent":{"agent_id":"test"},"components":[],"x-example":{"agbom_hash":"included","number":4.5}}`
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(preimage)))
	unordered := fmt.Sprintf(`{ "x-example": {"number":4.50, "agbom_hash":"included"},
		"components": [], "agent": {"agent_id":"test"}, "agbom_version": "0.1.0", "agbom_hash": %q }`, want)
	require.NoError(t, ValidateAgBOM([]byte(unordered)))

	var document map[string]any
	require.NoError(t, json.Unmarshal([]byte(preimage), &document))
	sealed, err := ExportAgBOM(document)
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf(`{"agbom_hash":%q,%s`, want, preimage[1:])+"\n", string(sealed))

	tampered := strings.Replace(unordered, `"included"`, `"changed"`, 1)
	require.ErrorContains(t, ValidateAgBOM([]byte(tampered)), "ACS AgBOM hash mismatch")
	ambiguous := strings.Replace(unordered, `"number":4.50`, `"number":4.50,"\u006eumber":4.50`, 1)
	require.ErrorContains(t, ValidateAgBOM([]byte(ambiguous)), "invalid canonical AgBOM JSON")
}

func TestAgBOMRAILinkMustMatchExecutionIdentity(t *testing.T) {
	record := RAIRecord{
		Version: RAIRecordVersion, Phase: "runtime_posture",
		SafeOutputs: RAISafeOutputs{
			State: RAIStateDisabled, GlobalStaging: RAISetting{State: RAIStateNotApplicable},
		},
		ThreatDetection: RAIThreatDetection{
			State: RAIStateNotApplicable, Mode: RAISetting{State: RAIStateNotApplicable},
			Reference: RAISetting{State: RAIStateNotApplicable},
		},
		Sandbox: RAISandbox{
			State: RAIStateDisabled, Selected: RAISetting{State: RAIStateDisabled},
			AgentRuntime: RAISetting{State: RAIStateDisabled}, Network: RAISetting{State: RAIStateNotApplicable},
			ToolRestrictions: RAISetting{State: RAIStateNotApplicable}, Firewall: RAISetting{State: RAIStateNotApplicable},
		},
		SBOM: &RAISBOMLink{
			State: RAIStateResolved, Ref: "urn:cdx:12345678-1234-5234-8234-123456789abc/1#gh-aw:component:lock",
			SHA256: strings.Repeat("a", 64),
		},
	}
	err := validateAgBOMRAI(map[string]any{
		"x-gh-aw": map[string]any{
			"execution": map[string]any{"sbom_ref": record.SBOM.Ref, "sbom_sha256": strings.Repeat("b", 64)},
			"rai":       record,
		},
	})
	require.ErrorContains(t, err, "must match execution identity")
}
