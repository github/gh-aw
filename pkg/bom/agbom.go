package bom

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync"

	"github.com/cyberphone/json-canonicalization/go/src/webpki.org/jsoncanonicalizer"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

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
	canonical, err := jsoncanonicalizer.Transform(data)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:]), nil
}

// ExportAgBOM seals a native ACS document, including its extensions. The
// caller supplies a graph in stable order; ACS canonicalization preserves arrays.
func ExportAgBOM(document map[string]any) ([]byte, error) {
	if _, exists := document["agbom_hash"]; exists {
		return nil, errors.New("AgBOM hash must not be supplied to the exporter")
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
	canonical, err := jsoncanonicalizer.Transform(data)
	if err != nil {
		return nil, err
	}
	if err := ValidateAgBOM(canonical); err != nil {
		return nil, err
	}
	return append(canonical, '\n'), nil
}

// ValidateAgBOM checks the pinned ACS schemas and, if present, the ACS hash.
func ValidateAgBOM(data []byte) error {
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil || document["agbom_version"] != ACSAgBOMVersion {
		return errors.New("expected ACS AgBOM version " + ACSAgBOMVersion)
	}
	schema, err := compiledACSAgBOM()
	if err != nil {
		return fmt.Errorf("compile embedded ACS schema: %w", err)
	}
	if err := schema.Validate(document); err != nil {
		return errors.New("OBOM does not conform to the pinned ACS AgBOM schemas")
	}
	if expected, ok := document["agbom_hash"].(string); ok {
		// Canonicalize the original JSON first so ambiguous duplicate keys are rejected.
		if _, err := jsoncanonicalizer.Transform(data); err != nil {
			return errors.New("invalid canonical AgBOM JSON")
		}
		delete(document, "agbom_hash")
		actual, err := AgBOMDigest(document)
		if err != nil || actual != expected {
			return errors.New("ACS AgBOM hash mismatch")
		}
	}
	return nil
}

// ValidateObserved accepts new ACS and historical CycloneDX OBOM artifacts.
func ValidateObserved(data []byte) error {
	var format struct {
		BOMFormat string `json:"bomFormat"`
		Metadata  struct {
			Component struct {
				Properties []property `json:"properties"`
			} `json:"component"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(data, &format); err != nil {
		return errors.New("invalid OBOM JSON")
	}
	if format.BOMFormat != "CycloneDX" {
		return ValidateAgBOM(data)
	}
	for _, p := range format.Metadata.Component.Properties {
		if p.Name == "gh-aw:kind" && p.Value == "obom" {
			return Validate(data)
		}
	}
	return errors.New("CycloneDX document is not a historical gh-aw OBOM")
}
