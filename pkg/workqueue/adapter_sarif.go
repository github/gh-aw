//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	nativeRevisionPattern = regexp.MustCompile(`^[a-f0-9]{40}(?:[a-f0-9]{24})?$`)
	trustedRefPattern     = regexp.MustCompile(`^refs/(?:heads|tags)/[A-Za-z0-9._/-]+$`)
	sarifForbiddenPath    = regexp.MustCompile(`[\\\x00-\x1f\x7f]`)
)

// configString is a string config value, or "" when absent or falsy.
func configString(config object, key string) string {
	value, _ := config[key].(string)
	return value
}

// configNumber is Number(config[key] || fallback) as a safe integer (ok=false otherwise).
func configNumber(config object, key string, fallback int64) (int64, bool) {
	value := config[key]
	if !jsTruthy(value, true) {
		return fallback, true
	}
	if text, ok := value.(string); ok {
		return jsSafeIntegerFromString(text)
	}
	return jsSafeInteger(value)
}

// gzipBase64 is zlib.gzipSync(bytes).toString("base64").
func gzipBase64(data []byte) (string, error) {
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(data); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buffer.Bytes()), nil
}

// stringifyCompact is JSON.stringify of a Go value with ordered struct fields.
func stringifyCompact(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// sarifFinding is one SARIF result in JSON.stringify member order.
type sarifFinding struct {
	RuleID    string          `json:"ruleId"`
	Message   sarifText       `json:"message"`
	Level     string          `json:"level"`
	Locations []sarifLocation `json:"locations"`
}

type sarifText struct {
	Text string `json:"text"`
}

type sarifLocation struct {
	PhysicalLocation struct {
		ArtifactLocation struct {
			URI string `json:"uri"`
		} `json:"artifactLocation"`
		Region struct {
			StartLine   int64 `json:"startLine"`
			StartColumn int64 `json:"startColumn"`
		} `json:"region"`
	} `json:"physicalLocation"`
}

type sarifReport struct {
	Version string     `json:"version"`
	Schema  string     `json:"$schema"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool struct {
		Driver struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"driver"`
	} `json:"tool"`
	AutomationDetails struct {
		ID string `json:"id"`
	} `json:"automationDetails"`
	Results []sarifFinding `json:"results"`
}

// safeRelativePath is a repository-relative path without traversal.
func safeRelativePath(value any) bool {
	text, ok := value.(string)
	return ok && text != "" && len(text) <= 256 && !strings.HasPrefix(text, "/") && !sarifForbiddenPath.MatchString(text) &&
		!slices.ContainsFunc(strings.Split(text, "/"), func(part string) bool { return part == "" || part == "." || part == ".." })
}

// positiveSafeInteger reports a JavaScript safe integer >= 1.
func positiveSafeInteger(value any) (int64, bool) {
	if _, ok := value.(json.Number); !ok {
		if _, ok := value.(int64); !ok {
			return 0, false
		}
	}
	number, ok := jsSafeInteger(value)
	return number, ok && number >= 1
}

// executeSARIF uploads one code scanning finding as a Claim-namespaced SARIF.
func (x *claimExecution) executeSARIF(ctx context.Context, config object, message object, staged bool) (object, error) {
	handle := x.identity.ClaimHandle
	repository := configString(config, "target-repo")
	if repository == "" {
		repository = x.rt.Getenv("GITHUB_REPOSITORY")
	}
	if !adapterRepository.MatchString(repository) {
		return nil, plainError("Queue code scanning requires its trusted repository destination")
	}
	owner, repo := splitRepository(repository)
	ref, hasRef := config["target-ref"].(string)
	revision := x.rt.Getenv("GITHUB_SHA")
	driver := configString(config, "driver")
	if driver == "" {
		driver = "GitHub Agentic Workflows Security Scanner"
	}
	prefix := "gh-aw/claims/" + claimNamespace(x.identity)
	maximum, maximumOK := configNumber(config, "max", 128)
	if !hasRef || !nativeRevisionPattern.MatchString(revision) || !trustedRefPattern.MatchString(ref) {
		return nil, plainError("Queue code scanning requires a trusted ref and immutable native revision")
	}
	if value, ok := message["repo"]; ok && value != repository {
		return nil, plainError("Queue code scanning explicit repository conflicts with its trusted adapter")
	}
	message, err := x.assertAuthorized(ctx, withField(message, "repo", repository), !staged)
	if err != nil {
		return nil, err
	}
	if staged {
		return adapterStagedResult(handle), nil
	}
	if !maximumOK || maximum < 1 || x.effectOrdinal() > maximum {
		return nil, plainError("Queue code scanning exceeds the trusted per-Claim limit")
	}
	line, lineOK := positiveSafeInteger(message["line"])
	severity, _ := message["severity"].(string)
	text, _ := message["message"].(string)
	column, columnOK := int64(1), true
	if value, ok := message["column"]; ok {
		column, columnOK = positiveSafeInteger(value)
	}
	if !safeRelativePath(message["file"]) || !lineOK || !slices.Contains([]string{"error", "warning", "info", "note"}, severity) || text == "" || utf16Length(text) > 2048 || !columnOK {
		return nil, plainError("Queue code scanning finding is malformed")
	}
	file, _ := message["file"].(string)
	target, err := canonicalResourceTarget(x.rt.Env, object{"repository": repository, "ref": ref, "path": file})
	if err != nil {
		return nil, err
	}
	resolved, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/commits/"+encodeURIComponent(ref))
	if err != nil {
		return nil, err
	}
	if resolved["sha"] != revision {
		return nil, plainError("Trusted code scanning ref differs from the immutable worker revision")
	}
	workflow := configString(config, "workflow_filename")
	if workflow == "" {
		workflow = "workflow"
	}
	suffix, _ := message["ruleIdSuffix"].(string)
	if !jsTruthy(message["ruleIdSuffix"], true) {
		suffix = "security-finding"
	}
	level := severity
	if level == "info" {
		level = "note"
	}
	finding := sarifFinding{RuleID: workflow + "-" + suffix, Message: sarifText{Text: text}, Level: level, Locations: []sarifLocation{{}}}
	finding.Locations[0].PhysicalLocation.ArtifactLocation.URI = file
	finding.Locations[0].PhysicalLocation.Region.StartLine = line
	finding.Locations[0].PhysicalLocation.Region.StartColumn = column
	run := sarifRun{Results: []sarifFinding{finding}}
	run.Tool.Driver.Name, run.Tool.Driver.Version = driver, "1.0.0"
	run.AutomationDetails.ID = prefix + "/" + strconv.FormatInt(x.effectOrdinal(), 10)
	report, err := stringifyCompact(sarifReport{Version: "2.1.0", Schema: "https://json.schemastore.org/sarif-2.1.0.json", Runs: []sarifRun{run}})
	if err != nil {
		return nil, err
	}
	authority, err := resolveRepositoryTarget(ctx, x.rt.Env, x.client, target)
	if err != nil {
		return nil, err
	}
	encoded, err := gzipBase64(report)
	if err != nil {
		return nil, err
	}
	var upload object
	err = x.withResourceEffects(ctx, []object{authority}, []string{"rest.codeScanning.uploadSarif"}, func() error {
		var err error
		upload, err = x.restCall(ctx, []string{"rest", "codeScanning", "uploadSarif"}, http.MethodPost, "/repos/{owner}/{repo}/code-scanning/sarifs", object{"owner": owner, "repo": repo, "commit_sha": revision, "ref": ref, "sarif": encoded, "tool_name": driver, "validate": true})
		return err
	})
	if err != nil {
		return nil, err
	}
	id, _ := upload["id"].(string)
	if id == "" {
		return nil, plainError("Queue code scanning has no exact service receipt")
	}
	status, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/code-scanning/sarifs/"+encodeURIComponent(id))
	if err != nil {
		return nil, err
	}
	errorsList, _ := status["errors"].([]any)
	if status["processing_status"] == "pending" {
		x.mark("sarif", object{"status": "unverified"}, nil)
	} else if status["processing_status"] != "complete" || len(errorsList) > 0 {
		return nil, plainError("Queue code scanning SARIF " + id + " failed processing")
	}
	return object{"success": true, "sarif_id": id, "repo": repository, "ref": ref, "commit_sha": revision}, nil
}
