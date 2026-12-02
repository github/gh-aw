package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/bom"
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow"
)

const auditOBOMName = "run.obom.cdx.json"
const auditSBOMName = "workflow.sbom.cdx.json"

var auditBOMSHA = regexp.MustCompile(`^(?:[a-fA-F0-9]{40}|[a-fA-F0-9]{64})$`)
var auditBOMWorkflowRef = regexp.MustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)/(\.github/workflows/[A-Za-z0-9_.-]+\.ya?ml)@(.+)$`)
var auditBOMHTTPDiagnostic = regexp.MustCompile(`(?m)^gh: [^\r\n]*\(HTTP ([1-5][0-9]{2})\)\r?$`)

type auditBOMFetch func(context.Context, string) ([]byte, error)

func exportAuditBOM(ctx context.Context, cfg auditRunConfig) error {
	if cfg.jobID > 0 || cfg.stepNumber > 0 || cfg.group {
		return nil
	}
	fetch := func(ctx context.Context, endpoint string) ([]byte, error) {
		args := []string{"api", "--hostname", cfg.hostname, endpoint}
		// Contents requests must return the original bytes, not a reserialized document.
		if strings.Contains(endpoint, "/contents/") {
			args = append(args, "-H", "Accept: application/vnd.github.raw+json")
		}
		output, err := workflow.RunGHContext(ctx, "Retrieving historical workflow inventory...", args...)
		return auditBOMFetchResult(output, err)
	}
	if err := exportAuditBOMWithFetch(ctx, cfg, fetch); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, console.FormatInfoMessage("CycloneDX operational BOM: "+filepath.Join(cfg.outputDir, auditOBOMName)))
	return nil
}

func exportAuditBOMWithFetch(ctx context.Context, cfg auditRunConfig, fetch auditBOMFetch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	input := bom.Input{Name: fmt.Sprintf("workflow-run-%d", cfg.runID), Kind: "obom", RunID: strconv.FormatInt(cfg.runID, 10)}
	info, entries, missing := readAuditBOMEvidence(cfg.outputDir, cfg.runID)
	input.Entries, input.Missing = entries, missing
	if err := bindAuditSBOM(ctx, cfg, info, &input, fetch); err != nil {
		// API diagnostics may contain URLs or credentials. Publish only a fixed reason.
		input.Missing = append(input.Missing, "historical SBOM unavailable: "+auditBOMFailureReason(err))
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	for i := range input.Entries {
		if input.Entries[i].State == "observed" {
			if input.Entries[i].Properties == nil {
				input.Entries[i].Properties = make(map[string]string)
			}
			input.Entries[i].Properties["evidence-integrity"] = "unverified"
			input.Entries[i].Properties["evidence-semantics"] = "recorded observation; not authenticated or cryptographically attested"
		}
	}
	data, err := bom.Export(input)
	if err != nil {
		return fmt.Errorf("export operational BOM: %w", err)
	}
	if err := bom.Validate(data); err != nil {
		return fmt.Errorf("validate operational BOM: %w", err)
	}
	if err := os.MkdirAll(cfg.outputDir, constants.DirPermOwnerOnly); err != nil {
		return err
	}
	return writeSessionFileAtomically(filepath.Join(cfg.outputDir, auditOBOMName), data)
}

var errAuditBOMProvenance = errors.New("immutable execution provenance unavailable")
var errAuditBOMHistorical = errors.New("historical inventory retrieval failed")
var errAuditBOMAccess = errors.New("historical inventory access denied")

type auditBOMHTTPError struct {
	status int
	cause  error
}

func (e *auditBOMHTTPError) Error() string       { return "historical inventory HTTP request failed" }
func (e *auditBOMHTTPError) HTTPStatusCode() int { return e.status }
func (e *auditBOMHTTPError) Unwrap() error       { return e.cause }

// gh process errors carry no status accessor. Convert only gh's structured
// HTTP diagnostic on stderr at this boundary, never an
// arbitrary error message or response body, into a typed status.
func auditBOMFetchResult(output []byte, err error) ([]byte, error) {
	if err == nil {
		return output, nil
	}
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) {
		return nil, err
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return nil, err
	}
	matches := auditBOMHTTPDiagnostic.FindAllSubmatch(exitErr.Stderr, -1)
	if len(matches) > 0 {
		code, parseErr := strconv.Atoi(string(matches[len(matches)-1][1]))
		if parseErr == nil {
			return nil, &auditBOMHTTPError{status: code, cause: err}
		}
	}
	return nil, err
}

func auditBOMFailureReason(err error) string {
	if errors.Is(err, errAuditBOMProvenance) {
		return errAuditBOMProvenance.Error()
	}
	if errors.Is(err, errAuditBOMAccess) {
		return errAuditBOMAccess.Error()
	}
	return "retrieval or validation failed (including unavailable access)"
}

func auditBOMFetchFailure(err error) error {
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) && (status.HTTPStatusCode() == 401 || status.HTTPStatusCode() == 403) {
		return errAuditBOMAccess
	}
	return errAuditBOMHistorical
}

// Only an executing workflow's immutable identity may select content. In
// particular, the run's head_sha is not the workflow revision for PR targets.
func auditBOMExecution(info map[string]any, provenance []byte, runID int64) (repository, path, sha string, err error) {
	ref := strings.TrimSpace(auditBOMString(info, "workflow_ref", "workflowRef"))
	if ref == "" {
		ref = strings.TrimSpace(auditBOMString(info, "workflow_id", "workflowId"))
	}
	match := auditBOMWorkflowRef.FindStringSubmatch(ref)
	if match == nil {
		return "", "", "", errAuditBOMProvenance
	}
	repository, path = match[1], match[2]
	sha = strings.TrimSpace(auditBOMString(info, "workflow_sha", "workflowSha"))
	if !auditBOMSHA.MatchString(sha) {
		sha = ""
	}
	if auditBOMSHA.MatchString(match[3]) {
		if sha != "" && !strings.EqualFold(sha, match[3]) {
			return "", "", "", errAuditBOMProvenance
		}
		sha = match[3]
	}
	var run struct {
		ID         int64  `json:"id"`
		Path       string `json:"path"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		Referenced []struct {
			Path string `json:"path"`
			SHA  string `json:"sha"`
			Ref  string `json:"ref"`
		} `json:"referenced_workflows"`
	}
	if json.Unmarshal(provenance, &run) != nil || run.ID != runID {
		return "", "", "", errAuditBOMProvenance
	}
	var referencedSHA string
	for _, execution := range run.Referenced {
		if execution.Path == ref && auditBOMSHA.MatchString(execution.SHA) {
			if (sha != "" && !strings.EqualFold(sha, execution.SHA)) ||
				(referencedSHA != "" && !strings.EqualFold(referencedSHA, execution.SHA)) {
				return "", "", "", errAuditBOMProvenance
			}
			referencedSHA = execution.SHA
		}
	}
	if referencedSHA != "" {
		return repository, path, referencedSHA, nil
	}
	// A top-level execution's recorded workflow SHA is usable only when its
	// repository and path agree with the API-cached run, never an arbitrary
	// repository nominated by an artifact. Reusable executions require the
	// API's referenced_workflows receipt above.
	if run.Repository.FullName != repository || strings.SplitN(run.Path, "@", 2)[0] != path {
		return "", "", "", errAuditBOMProvenance
	}
	if sha == "" {
		return "", "", "", errAuditBOMProvenance
	}
	return repository, path, sha, nil
}

func auditBOMInfoMatchesExecution(info map[string]any, repository, path, sha string) bool {
	refKeys := []string{"workflow_ref", "workflowRef"}
	if auditBOMString(info, refKeys...) == "" {
		refKeys = []string{"workflow_id", "workflowId"}
	}
	for _, key := range refKeys {
		ref := strings.TrimSpace(auditBOMString(info, key))
		if ref == "" {
			continue
		}
		match := auditBOMWorkflowRef.FindStringSubmatch(ref)
		if match == nil || strings.TrimSpace(match[1]) != repository || strings.TrimSpace(match[2]) != path {
			return false
		}
		if auditBOMSHA.MatchString(match[3]) && !strings.EqualFold(strings.TrimSpace(match[3]), sha) {
			return false
		}
	}
	if candidatePath := strings.TrimSpace(auditBOMString(info, "path")); candidatePath != "" && candidatePath != path {
		return false
	}
	for _, key := range []string{"workflow_sha", "workflowSha"} {
		candidateSHA := strings.TrimSpace(auditBOMString(info, key))
		if candidateSHA != "" && (!auditBOMSHA.MatchString(candidateSHA) || !strings.EqualFold(candidateSHA, sha)) {
			return false
		}
	}
	return true
}

func bindAuditSBOM(ctx context.Context, cfg auditRunConfig, info map[string]any, input *bom.Input, fetch auditBOMFetch) error {
	// Never leave a prior successful companion listed beside a new incomplete
	// export whose provenance or authorization no longer validates.
	if err := os.Remove(filepath.Join(cfg.outputDir, auditSBOMName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	provenance, _ := readAuditBOMFile(filepath.Join(cfg.outputDir, runAPIResponseFileName))
	repository, path, sha, err := auditBOMExecution(info, provenance, cfg.runID)
	if err != nil {
		// Do not attempt to resolve a mutable branch/tag to its current SHA.
		return err
	}
	if !auditBOMInfoMatchesExecution(info, repository, path, sha) {
		return errAuditBOMProvenance
	}
	if !strings.HasSuffix(path, ".lock.yml") {
		return errAuditBOMProvenance
	}
	source := "runner-reported workflow SHA; not independent cryptographic attestation"
	var receipt struct {
		Referenced []struct {
			Path string `json:"path"`
			SHA  string `json:"sha"`
		} `json:"referenced_workflows"`
	}
	if json.Unmarshal(provenance, &receipt) == nil {
		ref := strings.TrimSpace(auditBOMString(info, "workflow_ref", "workflowRef", "workflow_id", "workflowId"))
		for _, execution := range receipt.Referenced {
			if execution.Path == ref && strings.EqualFold(execution.SHA, sha) {
				source = "GitHub Actions API referenced_workflows receipt; not cryptographic attestation"
			}
		}
	}
	input.Entries = append(input.Entries, bom.Entry{
		Type: "application", Name: "workflow-execution-provenance", State: "observed", Kind: "execution-provenance",
		Properties: map[string]string{"source": source, "repository": repository, "workflow-path": path, "workflow-sha": sha},
	})
	lockEndpoint := "repos/" + repository + "/contents/" + path + "?ref=" + url.QueryEscape(sha)
	lock, err := fetch(ctx, lockEndpoint)
	if err != nil {
		return auditBOMFetchFailure(err)
	}
	input.LockSHA256 = bom.LockHash(lock)
	input.WorkflowHash = workflow.SBOMWorkflowHash(lock)
	input.CompilerVersion = auditBOMIdentifierValue(info, "cliVersion", "cli_version")
	sbomPath := strings.TrimSuffix(path, ".yml") + ".cdx.json"
	sbomData, fetchErr := fetch(ctx, "repos/"+repository+"/contents/"+sbomPath+"?ref="+url.QueryEscape(sha))
	if fetchErr != nil {
		// Missing companions can be regenerated; authorization failures must
		// stop without another request or alternate credential path.
		var status interface{ HTTPStatusCode() int }
		if !errors.As(fetchErr, &status) || status.HTTPStatusCode() != 404 {
			return auditBOMFetchFailure(fetchErr)
		}
	}
	if fetchErr != nil || bom.CheckBinding(sbomData, lock, input.WorkflowHash) != nil {
		sbomData, err = workflow.ExportSBOM(lock, filepath.Base(path))
		if err != nil {
			return errAuditBOMHistorical
		}
	}
	if err := bom.CheckBinding(sbomData, lock, input.WorkflowHash); err != nil {
		return errAuditBOMHistorical
	}
	serial, err := bom.SerialNumber(sbomData)
	if err != nil {
		return errAuditBOMHistorical
	}
	var document struct {
		Version  int `json:"version"`
		Metadata struct {
			Component struct {
				Ref string `json:"bom-ref"`
			} `json:"component"`
		} `json:"metadata"`
	}
	if json.Unmarshal(sbomData, &document) != nil || document.Version < 1 || document.Metadata.Component.Ref == "" {
		return errAuditBOMHistorical
	}
	input.BOMLink = fmt.Sprintf("urn:cdx:%s/%d#%s", strings.TrimPrefix(serial, "urn:uuid:"), document.Version, document.Metadata.Component.Ref)
	if err := writeSessionFileAtomically(filepath.Join(cfg.outputDir, auditSBOMName), sbomData); err != nil {
		return err
	}
	return nil
}
