package bom

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/google/uuid"
)

var exportLog = logger.New("bom:export")

// Input describes a workflow inventory. LockSHA256 is the SHA-256 of the exact
// lock bytes.
// WorkflowHash is an opaque compiler hash, not a second lock digest.
// BOMLink, when set, is an external urn:cdx: BOM-Link, never this BOM's identity.
type Input struct {
	Name, Kind, LockSHA256, WorkflowHash, CompilerVersion, RunID, BOMLink string
	Entries                                                               []Entry
	Missing                                                               []string
	RAI                                                                   *RAIRecord
}

// Entry records supplied evidence. Type is a CycloneDX component type or
// "service"; State must be declared, observed, or unresolved. Kind is the
// gh-aw inventory category. Properties are namespaced under gh-aw.
// Service hashes use properties because CycloneDX services have no hashes field.
// Endpoints are supported only on services and must be absolute HTTP(S) URLs;
// only their origins (scheme and host) are retained.
type Entry struct {
	Type, Name, Version, State, Kind string
	Properties                       map[string]string
	Hashes                           map[string]string
	Endpoints                        []string
}

type property struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type hash struct {
	Algorithm string `json:"alg"`
	Content   string `json:"content"`
}

type component struct {
	Type       string     `json:"type"`
	Ref        string     `json:"bom-ref"`
	Name       string     `json:"name"`
	Version    string     `json:"version,omitempty"`
	Hashes     []hash     `json:"hashes,omitempty"`
	Properties []property `json:"properties,omitempty"`
}

type service struct {
	Ref        string     `json:"bom-ref"`
	Name       string     `json:"name"`
	Version    string     `json:"version,omitempty"`
	Endpoints  []string   `json:"endpoints,omitempty"`
	Properties []property `json:"properties,omitempty"`
}

type externalReference struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type composition struct {
	Aggregate    string   `json:"aggregate"`
	Assemblies   []string `json:"assemblies"`
	Dependencies []string `json:"dependencies"`
}

type dependency struct {
	Ref       string   `json:"ref"`
	DependsOn []string `json:"dependsOn"`
}

type metadata struct {
	Component  component  `json:"component"`
	Properties []property `json:"properties"`
}

type document struct {
	Schema             string              `json:"$schema"`
	Format             string              `json:"bomFormat"`
	SpecVersion        string              `json:"specVersion"`
	Serial             string              `json:"serialNumber,omitempty"`
	Version            int                 `json:"version"`
	Metadata           metadata            `json:"metadata"`
	Components         []component         `json:"components,omitempty"`
	Services           []service           `json:"services,omitempty"`
	Compositions       []composition       `json:"compositions"`
	Dependencies       []dependency        `json:"dependencies"`
	ExternalReferences []externalReference `json:"externalReferences,omitempty"`
}

var bomLinkPattern = regexp.MustCompile(`^urn:cdx:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/[1-9][0-9]*(#.+)?$`)

// Export returns schema-validated CycloneDX 1.7 JSON. Equivalent inputs produce
// identical bytes regardless of entry, map, endpoint, or missing-item ordering.
// All compositions remain incomplete: an empty Missing list is not proof of
// complete inventory. No timestamp, random identifier, or inferred version is added.
func Export(in Input) ([]byte, error) {
	// Log only counts and flags: names, endpoints, and property values may be sensitive.
	exportLog.Printf("Exporting BOM: entries=%d, missing=%d, has_lock_sha=%t, has_workflow_hash=%t",
		len(in.Entries), len(in.Missing), in.LockSHA256 != "", in.WorkflowHash != "")
	if in.Kind != "sbom" {
		return nil, errors.New("CycloneDX export requires Kind: \"sbom\"; use AgBOM for observed inventory")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, errors.New("BOM name must not be empty")
	}
	lockHash, err := normalizeSHA256(in.LockSHA256)
	if err != nil {
		return nil, err
	}
	if in.BOMLink != "" && !bomLinkPattern.MatchString(in.BOMLink) {
		return nil, errors.New("external BOM link must be a CycloneDX BOM-Link; for example, urn:cdx:12345678-1234-5234-8234-123456789abc/1")
	}
	rootProperties := []property{{Name: "gh-aw:kind", Value: in.Kind}}
	if in.WorkflowHash != "" {
		rootProperties = append(rootProperties, property{Name: "gh-aw:workflow-hash", Value: in.WorkflowHash})
	}
	d := document{
		Schema: "http://cyclonedx.org/schema/bom-1.7.schema.json",
		Format: "CycloneDX", SpecVersion: "1.7", Version: 1,
		Metadata: metadata{
			Component: component{
				Type: "application", Name: in.Name,
				Properties: sortedProperties(rootProperties),
			},
			Properties: []property{{Name: "gh-aw:inventory-completeness", Value: "incomplete"}},
		},
	}
	d.Metadata.Component.Hashes = []hash{{Algorithm: "SHA-256", Content: lockHash}}
	rootRef, err := contentRef("root", d.Metadata.Component)
	if err != nil {
		return nil, err
	}
	d.Metadata.Component.Ref = rootRef
	for _, p := range []property{
		{Name: "gh-aw:compiler-version", Value: in.CompilerVersion},
		{Name: "gh-aw:run-id", Value: in.RunID},
	} {
		if p.Value != "" {
			d.Metadata.Properties = append(d.Metadata.Properties, p)
		}
	}
	if in.RAI != nil {
		if err := in.RAI.Validate(); err != nil {
			return nil, fmt.Errorf("invalid RAI record: %w", err)
		}
		if in.RAI.Phase != "compile_assessment" {
			return nil, errors.New("CycloneDX SBOM RAI record must have phase compile_assessment")
		}
		raiJSON, err := json.Marshal(in.RAI)
		if err != nil {
			return nil, fmt.Errorf("marshal RAI record: %w", err)
		}
		d.Metadata.Properties = append(d.Metadata.Properties, property{Name: RAIPropertyName, Value: string(raiJSON)})
	}
	missing := slices.Clone(in.Missing)
	if len(in.Entries) == 0 {
		missing = append(missing, "inventory")
	}
	if in.WorkflowHash == "" {
		missing = append(missing, "workflow-hash")
	}
	for _, item := range sortedUnique(missing) {
		if strings.TrimSpace(item) == "" {
			return nil, errors.New("missing inventory descriptions must not be empty")
		}
		d.Metadata.Properties = append(d.Metadata.Properties, property{Name: "gh-aw:missing", Value: item})
	}
	d.Metadata.Properties = sortedProperties(d.Metadata.Properties)
	refs := []string{d.Metadata.Component.Ref}
	seen := make(map[string]bool)
	for i, entry := range in.Entries {
		c, s, err := exportEntry(entry)
		if err != nil {
			return nil, fmt.Errorf("BOM entry %d: %w", i, err)
		}
		ref := c.Ref
		if entry.Type == "service" {
			ref = s.Ref
		}
		if seen[ref] {
			exportLog.Printf("Skipping duplicate BOM entry %d", i)
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
		if entry.Type == "service" {
			d.Services = append(d.Services, s)
		} else {
			d.Components = append(d.Components, c)
		}
	}
	slices.SortFunc(d.Components, func(a, b component) int { return strings.Compare(a.Ref, b.Ref) })
	slices.SortFunc(d.Services, func(a, b service) int { return strings.Compare(a.Ref, b.Ref) })
	d.Dependencies = []dependency{{Ref: d.Metadata.Component.Ref, DependsOn: sortedUnique(refs[1:])}}
	d.Compositions = []composition{{
		Aggregate: "incomplete", Assemblies: sortedUnique(refs),
		Dependencies: []string{d.Metadata.Component.Ref},
	}}
	if in.BOMLink != "" {
		d.ExternalReferences = []externalReference{{Type: "bom", URL: in.BOMLink}}
	}
	canonical, err := json.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("marshal BOM identity: %w", err)
	}
	d.Serial = uuid.NewSHA1(uuid.NameSpaceURL, canonical).URN()
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal BOM: %w", err)
	}
	data = append(data, '\n')
	if err := Validate(data); err != nil {
		return nil, err
	}
	exportLog.Printf("Exported BOM: components=%d, services=%d, bytes=%d", len(d.Components), len(d.Services), len(data))
	return data, nil
}

func exportEntry(e Entry) (component, service, error) {
	if strings.TrimSpace(e.Name) == "" {
		return component{}, service{}, errors.New("name must not be empty")
	}
	if e.State != "declared" && e.State != "observed" && e.State != "unresolved" {
		return component{}, service{}, errors.New("state must be declared, observed, or unresolved; for example, State: \"declared\"")
	}
	props := []property{{Name: "gh-aw:state", Value: e.State}}
	if e.Kind != "" {
		props = append(props, property{Name: "gh-aw:kind", Value: e.Kind})
	}
	if e.Version == "" {
		props = append(props, property{Name: "gh-aw:missing", Value: "version"})
	}
	for key, value := range e.Properties {
		if strings.TrimSpace(key) == "" {
			return component{}, service{}, errors.New("property name must not be empty")
		}
		if !strings.HasPrefix(key, "gh-aw:") {
			key = "gh-aw:" + key
		}
		if key == "gh-aw:state" || key == "gh-aw:kind" || key == "gh-aw:missing" || strings.HasPrefix(key, "gh-aw:hash:") {
			return component{}, service{}, errors.New("entry property uses a reserved gh-aw name")
		}
		props = append(props, property{Name: key, Value: value})
	}
	hashes := make([]hash, 0, len(e.Hashes))
	for algorithm, value := range e.Hashes {
		hashes = append(hashes, hash{Algorithm: algorithm, Content: strings.ToLower(value)})
	}
	slices.SortFunc(hashes, func(a, b hash) int { return strings.Compare(a.Algorithm, b.Algorithm) })
	if e.Type == "service" {
		for _, h := range hashes {
			// Validate against the same official hash definition used for components.
			if err := validateHash(h); err != nil {
				return component{}, service{}, err
			}
			props = append(props, property{Name: "gh-aw:hash:" + h.Algorithm, Value: h.Content})
		}
		endpoints := make([]string, 0, len(e.Endpoints))
		for _, endpoint := range e.Endpoints {
			clean, err := sanitizeEndpoint(endpoint)
			if err != nil {
				return component{}, service{}, err
			}
			endpoints = append(endpoints, clean)
		}
		s := service{Name: e.Name, Version: e.Version, Properties: sortedProperties(props), Endpoints: sortedUnique(endpoints)}
		ref, err := contentRef("service", s)
		if err != nil {
			return component{}, service{}, err
		}
		s.Ref = ref
		return component{}, s, nil
	}
	if len(e.Endpoints) != 0 {
		return component{}, service{}, errors.New("endpoints require entry type service; set Type: \"service\"")
	}
	c := component{Type: e.Type, Name: e.Name, Version: e.Version, Properties: sortedProperties(props), Hashes: hashes}
	ref, err := contentRef("component", c)
	if err != nil {
		return component{}, service{}, err
	}
	c.Ref = ref
	return c, service{}, nil
}

func sanitizeEndpoint(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		// Do not return the URL or parse error: either may contain credentials.
		return "", errors.New("service endpoint must be an absolute HTTP(S) URL; for example, https://service.invalid/mcp")
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String(), nil
}

func contentRef(kind string, value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("marshal BOM %s reference: %w", kind, err)
	}
	return "gh-aw:" + kind + ":" + LockHash(data), nil
}

func sortedUnique(values []string) []string {
	result := slices.Clone(values)
	slices.Sort(result)
	return slices.Compact(result)
}

func sortedProperties(props []property) []property {
	slices.SortFunc(props, func(a, b property) int {
		if n := strings.Compare(a.Name, b.Name); n != 0 {
			return n
		}
		return strings.Compare(a.Value, b.Value)
	})
	return slices.Compact(props)
}

// LockHash returns the lowercase SHA-256 digest of the exact supplied bytes.
func LockHash(lock []byte) string {
	sum := sha256.Sum256(lock)
	return hex.EncodeToString(sum[:])
}

func normalizeSHA256(value string) (string, error) {
	decoded, err := hex.DecodeString(value)
	if err != nil || len(decoded) != sha256.Size {
		return "", errors.New("lock SHA-256 must contain exactly 64 hexadecimal characters")
	}
	return strings.ToLower(value), nil
}
