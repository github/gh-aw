//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/base64"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

var (
	trustedRefPattern = regexp.MustCompile(`^refs/(?:heads|tags)/[A-Za-z0-9._/-]+$`)
)

// configString is a string config value, or "" when absent or falsy.
func configString(config object, key string) string {
	value, _ := config[key].(string)
	return value
}

// configNumber is config[key] as a safe integer (a JSON number or a decimal
// string), or fallback when it is absent, null, 0 or "".
func configNumber(config object, key string, fallback int64) (int64, bool) {
	switch value := config[key].(type) {
	case nil:
		return fallback, true
	case string:
		if value == "" {
			return fallback, true
		}
		return protocol.ParseSafeInteger(value)
	}
	number, ok := protocol.MemberInt(config, key)
	if ok && number == 0 {
		return fallback, true
	}
	return number, ok
}

// uploadReport writes report, gzip-encoded as zlib.gzipSync(report).toString("base64"),
// with upload as the one native operation on the resolved authority of target.
func (x *claimExecution) uploadReport(ctx context.Context, target object, report []byte, operation string, upload func(encoded string) (object, error)) (object, error) {
	authority, err := resolveRepositoryTarget(ctx, x.rt.Env, x.client, target)
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(report); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(buffer.Bytes())
	var data object
	err = x.withResourceEffects(ctx, []object{authority}, []string{operation}, func() error {
		var err error
		data, err = upload(encoded)
		return err
	})
	return data, err
}

// sarifFinding is one SARIF result, members in SARIF document order.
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
	return ok && text != "" && len(text) <= 256 && !strings.HasPrefix(text, "/") && !forbiddenPathPattern.MatchString(text) &&
		!slices.ContainsFunc(strings.Split(text, "/"), func(part string) bool { return part == "" || part == "." || part == ".." })
}

// positiveSafeInteger reports a safe integer >= 1.
func positiveSafeInteger(value any) (int64, bool) {
	number, ok := protocol.SafeInteger(value)
	return number, ok && number >= 1
}

// executeSARIF uploads one code scanning finding as a Claim-namespaced SARIF.
func (x *claimExecution) executeSARIF(ctx context.Context, effect claimEffectRequest, staged bool) (object, error) {
	config, message := effect.Config, effect.Message
	repository := cmp.Or(configString(config, "target-repo"), x.rt.Getenv("GITHUB_REPOSITORY"))
	if !adapterRepository.MatchString(repository) {
		return nil, protocol.PlainError("Queue code scanning requires its trusted repository destination")
	}
	owner, repo := splitRepository(repository)
	ref, hasRef := config["target-ref"].(string)
	revision := x.rt.Getenv("GITHUB_SHA")
	driver := cmp.Or(configString(config, "driver"), "GitHub Agentic Workflows Security Scanner")
	prefix := "gh-aw/claims/" + claimNamespace(x.identity)
	maximum, maximumOK := configNumber(config, "max", 128)
	if !hasRef || !GitRevisionPattern.MatchString(revision) || !trustedRefPattern.MatchString(ref) {
		return nil, protocol.PlainError("Queue code scanning requires a trusted ref and immutable native revision")
	}
	message, preview, err := x.authorizeEffect(ctx, message, repository, "Queue code scanning explicit repository conflicts with its trusted adapter", staged)
	if preview != nil || err != nil {
		return preview, err
	}
	if !maximumOK || maximum < 1 || x.effectOrdinal() > maximum {
		return nil, protocol.PlainError("Queue code scanning exceeds the trusted per-Claim limit")
	}
	line, lineOK := positiveSafeInteger(message["line"])
	severity, _ := message["severity"].(string)
	text, _ := message["message"].(string)
	column, columnOK := int64(1), true
	if value, ok := message["column"]; ok {
		column, columnOK = positiveSafeInteger(value)
	}
	if !safeRelativePath(message["file"]) || !lineOK || !slices.Contains([]string{"error", "warning", "info", "note"}, severity) || text == "" || utf16Length(text) > 2048 || !columnOK {
		return nil, protocol.PlainError("Queue code scanning finding is malformed")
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
		return nil, protocol.PlainError("Trusted code scanning ref differs from the immutable worker revision")
	}
	workflow := cmp.Or(configString(config, "workflow_filename"), "workflow")
	suffix := protocol.MemberString(message, "ruleIdSuffix")
	suffix = cmp.Or(suffix, "security-finding")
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
	report, err := protocol.MarshalJSON(sarifReport{Version: "2.1.0", Schema: "https://json.schemastore.org/sarif-2.1.0.json", Runs: []sarifRun{run}})
	if err != nil {
		return nil, err
	}
	upload, err := x.uploadReport(ctx, target, report, "rest.codeScanning.uploadSarif", func(encoded string) (object, error) {
		return x.restCall(ctx, []string{"rest", "codeScanning", "uploadSarif"}, http.MethodPost, "/repos/{owner}/{repo}/code-scanning/sarifs", object{"owner": owner, "repo": repo, "commit_sha": revision, "ref": ref, "sarif": encoded, "tool_name": driver, "validate": true})
	})
	if err != nil {
		return nil, err
	}
	id, _ := upload["id"].(string)
	if id == "" {
		return nil, protocol.PlainError("Queue code scanning has no exact service receipt")
	}
	status, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/code-scanning/sarifs/"+encodeURIComponent(id))
	if err != nil {
		return nil, err
	}
	errorsList, _ := status["errors"].([]any)
	if status["processing_status"] == "pending" {
		x.mark("sarif", object{"status": "unverified"}, nil)
	} else if status["processing_status"] != "complete" || len(errorsList) > 0 {
		return nil, protocol.PlainError("Queue code scanning SARIF " + id + " failed processing")
	}
	return object{"success": true, "sarif_id": id, "repo": repository, "ref": ref, "commit_sha": revision}, nil
}
