package bom

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

var agbomLog = logger.New("bom:agbom")

const ACSAgBOMVersion = "0.1.0"

const acsSchemaBase = "https://genai-security-project.github.io/agent-control-standard/schema/v0.1.0/"

//go:embed acs/agbom/*.json acs/provenance.json
var acsSchemas embed.FS

var compiledACSAgBOM = sync.OnceValues(func() (*jsonschema.Schema, error) {
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	compiler.UseLoader(offlineLoader{})
	for _, name := range []string{"agbom/document.json", "agbom/component.json", "provenance.json"} {
		data, err := acsSchemas.ReadFile("acs/" + name)
		if err != nil {
			return nil, err
		}
		var resource any
		if err := json.Unmarshal(data, &resource); err != nil {
			return nil, err
		}
		if err := compiler.AddResource(acsSchemaBase+name, resource); err != nil {
			return nil, err
		}
	}
	return compiler.Compile(acsSchemaBase + "agbom/document.json")
})

// AgBOMDigest returns the SHA-256 of an RFC 8785 canonical JSON object.
func AgBOMDigest(object any) (string, error) {
	data, err := json.Marshal(object)
	if err != nil {
		return "", err
	}
	canonical, err := canonicalizeJSON(data)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:]), nil
}

// ExportAgBOM seals a native ACS document, including its extensions. The
// caller supplies a graph in stable order; ACS canonicalization preserves arrays.
func ExportAgBOM(document map[string]any) ([]byte, error) {
	agbomLog.Printf("Exporting AgBOM: top_level_fields=%d", len(document))
	if _, exists := document["agbom_hash"]; exists {
		agbomLog.Print("Rejecting AgBOM export: agbom_hash already supplied")
		return nil, errors.New("AgBOM hash must not be supplied to the exporter")
	}
	if err := validateAgBOMRAI(document); err != nil {
		return nil, err
	}
	digest, err := AgBOMDigest(document)
	if err != nil {
		return nil, err
	}

	sealed := make(map[string]any, len(document)+1)
	maps.Copy(sealed, document)
	sealed["agbom_hash"] = digest
	data, err := json.Marshal(sealed)
	if err != nil {
		return nil, err
	}
	canonical, err := canonicalizeJSON(data)
	if err != nil {
		return nil, err
	}
	if err := ValidateAgBOM(canonical); err != nil {
		return nil, err
	}
	return append(canonical, '\n'), nil
}

func validateAgBOMRAI(document map[string]any) error {
	extension, ok := document["x-gh-aw"].(map[string]any)
	if !ok {
		return nil
	}
	raw, exists := extension["rai"]
	if !exists {
		return nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("marshal AgBOM RAI record: %w", err)
	}
	var record RAIRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return fmt.Errorf("decode AgBOM RAI record: %w", err)
	}
	if err := record.Validate(); err != nil {
		return fmt.Errorf("invalid AgBOM RAI record: %w", err)
	}
	if record.Phase != "runtime_posture" {
		return errors.New("AgBOM RAI record must have phase runtime_posture")
	}
	if record.SBOM.State == RAIStateResolved {
		execution, ok := extension["execution"].(map[string]any)
		if !ok {
			return errors.New("resolved AgBOM RAI SBOM link requires execution identity")
		}
		ref, refOK := execution["sbom_ref"].(string)
		digest, digestOK := execution["sbom_sha256"].(string)
		if !refOK || !digestOK || record.SBOM.Ref != ref || !strings.EqualFold(record.SBOM.SHA256, digest) {
			return errors.New("AgBOM RAI SBOM link must match execution identity")
		}
	}
	return nil
}

// ValidateAgBOM checks the pinned ACS schemas and, if present, the ACS hash.
func ValidateAgBOM(data []byte) error {
	agbomLog.Printf("Validating AgBOM: %d bytes", len(data))
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil || document["agbom_version"] != ACSAgBOMVersion {
		agbomLog.Printf("AgBOM version check failed: expected=%s", ACSAgBOMVersion)
		return errors.New("expected ACS AgBOM version " + ACSAgBOMVersion)
	}
	schema, err := compiledACSAgBOM()
	if err != nil {
		return fmt.Errorf("compile embedded ACS schema: %w", err)
	}
	if err := schema.Validate(document); err != nil {
		return errors.New("OBOM does not conform to the pinned ACS AgBOM schemas")
	}
	if err := validateAgBOMRAI(document); err != nil {
		return err
	}
	if expected, ok := document["agbom_hash"].(string); ok {
		// Canonicalize the original JSON first so ambiguous duplicate keys are rejected.
		if _, err := canonicalizeJSON(data); err != nil {
			return errors.New("invalid canonical AgBOM JSON")
		}
		delete(document, "agbom_hash")
		actual, err := AgBOMDigest(document)
		if err != nil || actual != expected {
			agbomLog.Print("AgBOM hash mismatch")
			return errors.New("ACS AgBOM hash mismatch")
		}
	}
	return nil
}
