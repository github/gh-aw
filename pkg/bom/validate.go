package bom

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

var validateLog = logger.New("bom:validate")

//go:embed schema/*.json
var schemas embed.FS

type schemaBundle struct {
	bom  *jsonschema.Schema
	hash *jsonschema.Schema
}

type offlineLoader struct{}

func (offlineLoader) Load(string) (any, error) {
	return nil, errors.New("schema is not embedded; external schema loading is disabled")
}

var compiledSchemas = sync.OnceValues(func() (*schemaBundle, error) {
	validateLog.Print("Compiling embedded CycloneDX 1.7 schemas (first use, will be cached)")
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	compiler.UseLoader(offlineLoader{})
	// All transitive references are registered locally. No network loader is used.
	for _, name := range []string{"bom-1.7.schema.json", "spdx.schema.json", "jsf-0.82.schema.json", "cryptography-defs.schema.json"} {
		data, err := schemas.ReadFile("schema/" + name)
		if err != nil {
			return nil, err
		}
		var resource any
		if err := json.Unmarshal(data, &resource); err != nil {
			return nil, err
		}
		if err := compiler.AddResource("http://cyclonedx.org/schema/"+name, resource); err != nil {
			return nil, err
		}
	}
	schema, err := compiler.Compile("http://cyclonedx.org/schema/bom-1.7.schema.json")
	if err != nil {
		return nil, err
	}
	hashSchema, err := compiler.Compile("http://cyclonedx.org/schema/bom-1.7.schema.json#/definitions/hash")
	return &schemaBundle{bom: schema, hash: hashSchema}, err
})

// Validate checks a complete document against the embedded, unmodified official
// CycloneDX 1.7 JSON schema and its referenced schemas, without network access.
// Schema validity does not establish inventory completeness or authenticity.
func Validate(data []byte) error {
	validateLog.Printf("Validating BOM document: bytes=%d", len(data))
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return errors.New("BOM must contain a single valid JSON document")
	}
	object, ok := value.(map[string]any)
	if !ok {
		return errors.New("BOM root must be a JSON object")
	}
	schemas, err := compiledSchemas()
	if err != nil {
		return fmt.Errorf("compile embedded CycloneDX schema: %w", err)
	}
	if err := schemas.bom.Validate(value); err != nil {
		// Validation errors may include supplied values, including endpoint secrets,
		// so the error detail is intentionally not logged either.
		validateLog.Print("BOM failed CycloneDX 1.7 schema validation")
		return errors.New("BOM does not conform to the official CycloneDX 1.7 schema; see https://cyclonedx.org/docs/1.7/json/")
	}
	// The official schema declares specVersion as a string, not an enum.
	// Pin the API's promised version in addition to validating the full schema.
	if object["specVersion"] != "1.7" {
		return errors.New("BOM specVersion must be 1.7")
	}
	return nil
}

func validateHash(h hash) error {
	schemas, err := compiledSchemas()
	if err != nil {
		return fmt.Errorf("compile embedded CycloneDX hash schema: %w", err)
	}
	if err := schemas.hash.Validate(map[string]any{"alg": h.Algorithm, "content": h.Content}); err != nil {
		return errors.New("hash must use an official CycloneDX algorithm and hexadecimal digest")
	}
	return nil
}

// SerialNumber returns a validated document's UUID URN. CycloneDX permits
// documents without serial numbers; this accessor requires one.
func SerialNumber(data []byte) (string, error) {
	if err := Validate(data); err != nil {
		return "", err
	}
	var d document
	if err := json.Unmarshal(data, &d); err != nil {
		return "", errors.New("cannot read BOM serial number")
	}
	id, err := uuid.Parse(d.Serial)
	if err != nil || d.Serial != id.URN() {
		return "", errors.New("BOM serial number must be a canonical UUID URN")
	}
	return d.Serial, nil
}

// CheckBinding verifies an SBOM's root component lock digest and workflow-hash
// property. This detects stale/differently bound BOMs, not malicious tampering:
// neither the document nor its deterministic serial is a signature.
func CheckBinding(data, lock []byte, workflowHash string) error {
	validateLog.Printf("Checking BOM binding: bom_bytes=%d, lock_bytes=%d, has_workflow_hash=%t", len(data), len(lock), workflowHash != "")
	if err := Validate(data); err != nil {
		return err
	}
	var d document
	if err := json.Unmarshal(data, &d); err != nil {
		return errors.New("cannot read BOM binding")
	}
	kinds := 0
	for _, p := range d.Metadata.Component.Properties {
		if p.Name == "gh-aw:kind" {
			kinds++
			if p.Value != "sbom" {
				return errors.New("BOM binding requires an SBOM, not an OBOM")
			}
		}
	}
	if kinds != 1 {
		return errors.New("BOM root must declare exactly one sbom kind")
	}
	found := 0
	for _, h := range d.Metadata.Component.Hashes {
		if h.Algorithm == "SHA-256" {
			found++
			normalized, err := normalizeSHA256(h.Content)
			if err != nil || normalized != LockHash(lock) {
				return errors.New("BOM lock SHA-256 does not match the supplied lock bytes")
			}
		}
	}
	if found != 1 {
		return errors.New("BOM root must contain exactly one lock SHA-256 hash")
	}
	found = 0
	for _, p := range d.Metadata.Component.Properties {
		if p.Name == "gh-aw:workflow-hash" {
			found++
			if p.Value != workflowHash {
				return errors.New("BOM workflow hash does not match")
			}
		}
	}
	if found > 1 || (found == 0 && workflowHash != "") {
		return errors.New("BOM root must contain exactly one matching workflow-hash property")
	}
	return nil
}
