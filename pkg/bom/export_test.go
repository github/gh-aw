package bom

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func sampleInput() Input {
	return Input{
		Name: "test-workflow", Kind: "sbom", LockSHA256: LockHash([]byte("lock\n")),
		WorkflowHash: "compiler-workflow-hash", CompilerVersion: "v1.2.3",
		Entries: []Entry{
			{Type: "library", Name: "dependency", Version: "1.0", State: "declared", Kind: "npm",
				Properties: map[string]string{"source": "lock", "gh-aw:ecosystem": "npm"},
				Hashes:     map[string]string{"SHA-256": strings.Repeat("a", 64)}},
			{Type: "service", Name: "mcp", Version: "2.0", State: "observed", Kind: "mcp",
				Endpoints: []string{credentialEndpoint("example.com", "/mcp"), "https://example.com/mcp"}},
			{Type: "container", Name: "unresolved-image", State: "unresolved", Kind: "container"},
		},
		Missing: []string{"transitive dependencies", "runtime inventory"},
	}
}

func credentialEndpoint(host, path string) string {
	u := url.URL{
		Scheme: "https", Host: host, Path: path,
		User:     url.UserPassword("example-user", "example-password"),
		RawQuery: "token=secret", Fragment: "private",
	}
	return u.String()
}

func mustExport(t *testing.T, in Input) []byte {
	t.Helper()
	data, err := Export(in)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readDocument(t *testing.T, data []byte) document {
	t.Helper()
	var d document
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func hasProperty(props []property, name, value string) bool {
	return slices.Contains(props, property{Name: name, Value: value})
}

func TestExportNativeCycloneDX(t *testing.T) {
	in := sampleInput()
	in.RunID = "1234"
	in.BOMLink = "urn:cdx:12345678-1234-5234-8234-123456789abc/1"
	data := mustExport(t, in)
	if err := Validate(data); err != nil {
		t.Fatal(err)
	}
	d := readDocument(t, data)
	if d.Format != "CycloneDX" || d.SpecVersion != "1.7" || d.Version != 1 {
		t.Fatalf("unexpected format: %+v", d)
	}
	if d.Metadata.Component.Type != "application" || d.Metadata.Component.Name != in.Name {
		t.Fatal("missing root application")
	}
	if !reflect.DeepEqual(d.Metadata.Component.Hashes, []hash{{Algorithm: "SHA-256", Content: in.LockSHA256}}) {
		t.Fatal("root lock binding missing")
	}
	if !hasProperty(d.Metadata.Component.Properties, "gh-aw:workflow-hash", in.WorkflowHash) {
		t.Fatal("root workflow binding missing")
	}
	for _, p := range []property{
		{Name: "gh-aw:compiler-version", Value: in.CompilerVersion},
		{Name: "gh-aw:run-id", Value: in.RunID},
		{Name: "gh-aw:inventory-completeness", Value: "incomplete"},
		{Name: "gh-aw:missing", Value: "runtime inventory"},
	} {
		if !slices.Contains(d.Metadata.Properties, p) {
			t.Errorf("missing metadata property %+v", p)
		}
	}
	if len(d.Components) != 2 || len(d.Services) != 1 {
		t.Fatal("components/services must use native fields")
	}
	if !reflect.DeepEqual(d.Services[0].Endpoints, []string{"https://example.com"}) {
		t.Fatalf("unexpected endpoints: %v", d.Services[0].Endpoints)
	}
	for _, secret := range []string{"password", "token=", "secret", "private", "user:"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("endpoint leaked %q", secret)
		}
	}
	if len(d.ExternalReferences) != 1 || d.ExternalReferences[0].URL != in.BOMLink || d.ExternalReferences[0].Type != "bom" {
		t.Fatal("external BOM-Link missing")
	}
	if d.Serial == in.BOMLink || strings.HasPrefix(d.Metadata.Component.Ref, "urn:cdx:") {
		t.Fatal("external BOM-Link must not be used as local identity")
	}
	serial, err := SerialNumber(data)
	if err != nil {
		t.Fatal(err)
	}
	id, err := uuid.Parse(serial)
	if err != nil || id.Version() != 5 || id.Variant() != uuid.RFC4122 {
		t.Fatalf("serial is not UUID v5: %s (%v)", serial, err)
	}
	if err := CheckBinding(data, []byte("lock\n"), in.WorkflowHash); err != nil {
		t.Fatal(err)
	}
	refs := []string{d.Metadata.Component.Ref}
	for _, c := range d.Components {
		refs = append(refs, c.Ref)
		if c.Version == "" && !hasProperty(c.Properties, "gh-aw:missing", "version") {
			t.Fatal("unknown version must be explicit")
		}
	}
	refs = append(refs, d.Services[0].Ref)
	slices.Sort(refs)
	if len(d.Compositions) != 1 || d.Compositions[0].Aggregate != "incomplete" || !reflect.DeepEqual(d.Compositions[0].Assemblies, refs) {
		t.Fatal("composition must explicitly describe an incomplete inventory")
	}
	known := slices.DeleteFunc(slices.Clone(refs), func(ref string) bool { return ref == d.Metadata.Component.Ref })
	if len(d.Dependencies) != 1 || d.Dependencies[0].Ref != d.Metadata.Component.Ref || !reflect.DeepEqual(d.Dependencies[0].DependsOn, known) {
		t.Fatal("root must reference exactly the known direct inventory")
	}
}

func TestExportDeterminism(t *testing.T) {
	in := sampleInput()
	before, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	first := mustExport(t, in)
	for range 10 {
		if !bytes.Equal(first, mustExport(t, in)) {
			t.Fatal("repeated export differs")
		}
	}
	after, _ := json.Marshal(in)
	if !bytes.Equal(before, after) {
		t.Fatal("Export mutated caller input")
	}
	// Reorder and duplicate all set-valued inputs.
	slices.Reverse(in.Entries)
	in.Entries = append(in.Entries, in.Entries...)
	in.Missing = []string{"runtime inventory", "transitive dependencies", "runtime inventory"}
	for i := range in.Entries {
		if in.Entries[i].Type == "service" {
			in.Entries[i].Endpoints = []string{"https://example.com/mcp", credentialEndpoint("example.com", "/mcp")}
		}
	}
	if !bytes.Equal(first, mustExport(t, in)) {
		t.Fatal("equivalent reordered/deduplicated input differs")
	}
}

func TestExportIdentityChangesWithEvidence(t *testing.T) {
	base := mustExport(t, sampleInput())
	baseDoc := readDocument(t, base)
	tests := map[string]func(*Input){
		"lock":     func(in *Input) { in.LockSHA256 = LockHash([]byte("different")) },
		"workflow": func(in *Input) { in.WorkflowHash = "different" },
		"kind":     func(in *Input) { in.Kind = "obom" },
		"run":      func(in *Input) { in.RunID = "42" },
		"state":    func(in *Input) { in.Entries[0].State = "observed" },
		"version":  func(in *Input) { in.Entries[0].Version = "1.1" },
		"property": func(in *Input) { in.Entries[0].Properties["source"] = "different" },
		"missing":  func(in *Input) { in.Missing = append(in.Missing, "more evidence") },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			in := sampleInput()
			change(&in)
			d := readDocument(t, mustExport(t, in))
			if d.Serial == baseDoc.Serial {
				t.Fatal("different evidence must change deterministic serial")
			}
		})
	}
}

func TestExportInvalidInputs(t *testing.T) {
	tests := map[string]func(*Input){
		"kind":                func(in *Input) { in.Kind = "asbom" },
		"name":                func(in *Input) { in.Name = "  " },
		"lock empty":          func(in *Input) { in.LockSHA256 = "" },
		"lock invalid":        func(in *Input) { in.LockSHA256 = strings.Repeat("z", 64) },
		"lock length":         func(in *Input) { in.LockSHA256 = "abcd" },
		"state":               func(in *Input) { in.Entries[0].State = "inferred" },
		"state empty":         func(in *Input) { in.Entries[0].State = "" },
		"component type":      func(in *Input) { in.Entries[0].Type = "action" },
		"entry name":          func(in *Input) { in.Entries[0].Name = "" },
		"hash algorithm":      func(in *Input) { in.Entries[0].Hashes = map[string]string{"SHA-999": strings.Repeat("a", 64)} },
		"hash content":        func(in *Input) { in.Entries[0].Hashes["SHA-256"] = "not-hex" },
		"nonservice endpoint": func(in *Input) { in.Entries[0].Endpoints = []string{"https://example.com"} },
		"empty missing":       func(in *Input) { in.Missing = []string{""} },
		"reserved property":   func(in *Input) { in.Entries[0].Properties["state"] = "observed" },
		"empty property":      func(in *Input) { in.Entries[0].Properties[""] = "value" },
		"link https":          func(in *Input) { in.BOMLink = "https://example.com" },
		"link invalid uuid":   func(in *Input) { in.BOMLink = "urn:cdx:bad/1" },
		"link zero version":   func(in *Input) { in.BOMLink = "urn:cdx:12345678-1234-5234-8234-123456789abc/0" },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			in := sampleInput()
			change(&in)
			if _, err := Export(in); err == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
}

func TestEndpoints(t *testing.T) {
	for _, raw := range []string{
		"file:///secret", "ftp://example.com", "javascript:alert(1)",
		"//example.com", "/relative", "https:///missing-host", "https://example.com/%zz",
		"https://example.com/\npassword", "data:text/plain,password",
	} {
		t.Run(raw, func(t *testing.T) {
			in := sampleInput()
			in.Entries[1].Endpoints = []string{raw}
			_, err := Export(in)
			if err == nil {
				t.Fatal("unsafe endpoint accepted")
			}
			if strings.Contains(err.Error(), raw) || strings.Contains(err.Error(), "password") {
				t.Fatal("endpoint leaked in error")
			}
		})
	}
	for _, test := range []struct{ raw, origin string }{
		{credentialEndpoint("example.com", "/secret-token"), "https://example.com"},
		{"https://example.com/api/secret-token?", "https://example.com"},
		{credentialEndpoint("[::1]:443", "/secret-token"), "https://[::1]:443"},
		{"http://example.com:8080/secret%2Ftoken", "http://example.com:8080"},
	} {
		in := sampleInput()
		in.Entries[1].Endpoints = []string{test.raw}
		got := readDocument(t, mustExport(t, in)).Services[0].Endpoints[0]
		if got != test.origin {
			t.Fatalf("unsafe endpoint exported: %s", got)
		}
	}
}

func TestMissingInventory(t *testing.T) {
	for _, kind := range []string{"sbom", "obom"} {
		data := mustExport(t, Input{Name: "unknown", Kind: kind, LockSHA256: LockHash(nil)})
		d := readDocument(t, data)
		for _, missing := range []string{"inventory", "workflow-hash"} {
			if !hasProperty(d.Metadata.Properties, "gh-aw:missing", missing) {
				t.Errorf("missing explicit unknown %s", missing)
			}
		}
		if d.Compositions[0].Aggregate != "incomplete" {
			t.Fatal("empty inventory cannot be complete")
		}
		if err := CheckBinding(data, nil, ""); (err != nil) != (kind == "obom") {
			t.Fatalf("binding should accept only SBOM: %v", err)
		}
	}
}

func TestOBOMUnknownLock(t *testing.T) {
	in := Input{Name: "runtime", Kind: "obom", Missing: []string{"immutable lock provenance unavailable"}}
	data := mustExport(t, in)
	d := readDocument(t, data)
	if len(d.Metadata.Component.Hashes) != 0 || !hasProperty(d.Metadata.Properties, "gh-aw:missing", "lock-sha256") {
		t.Fatal("unknown lock must be explicit, not a fabricated hash")
	}
	if err := CheckBinding(data, nil, ""); err == nil {
		t.Fatal("an unbound OBOM cannot pass SBOM binding")
	}
	in.Missing = nil
	if _, err := Export(in); err == nil {
		t.Fatal("unbound OBOM requires a missing provenance explanation")
	}
	in.Kind = "sbom"
	in.Missing = []string{"unknown"}
	if _, err := Export(in); err == nil {
		t.Fatal("SBOM must have a lock binding")
	}
}

func TestServiceHashes(t *testing.T) {
	in := sampleInput()
	in.Entries[1].Hashes = map[string]string{"SHA-256": strings.Repeat("A", 64)}
	d := readDocument(t, mustExport(t, in))
	if !hasProperty(d.Services[0].Properties, "gh-aw:hash:SHA-256", strings.Repeat("a", 64)) {
		t.Fatal("service hash was lost")
	}
	in.Entries[1].Hashes = map[string]string{"unknown": "invalid"}
	if _, err := Export(in); err == nil {
		t.Fatal("invalid service hash accepted")
	}
}

func TestLockHash(t *testing.T) {
	if got := LockHash([]byte("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("unexpected SHA-256: %s", got)
	}
	if LockHash([]byte("abc")) == LockHash([]byte("abc\n")) {
		t.Fatal("hash must bind exact bytes")
	}
	in := sampleInput()
	in.LockSHA256 = strings.ToUpper(in.LockSHA256)
	if !bytes.Equal(mustExport(t, sampleInput()), mustExport(t, in)) {
		t.Fatal("hash case must not change identity")
	}
}

func TestExportConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := Export(sampleInput()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestContentRefMarshalError(t *testing.T) {
	ref, err := contentRef("component", make(chan string))
	if err == nil || ref != "" {
		t.Fatal("marshal failure must return an error without a reference")
	}
	var unsupported *json.UnsupportedTypeError
	if !errors.As(err, &unsupported) {
		t.Fatalf("marshal error must be preserved: %v", err)
	}
}
