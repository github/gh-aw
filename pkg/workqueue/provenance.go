package workqueue

import (
	"net/url"
	"regexp"
	"strings"
)

// Execution provenance of published Issues and comments (execution_provenance.cjs,
// generate_footer.cjs): the trusted `gh-aw-agentic-workflow` marker and the
// `gh-aw-execution` JSON marker that replace any reserved marker in a report.

var (
	provenanceRepository   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	provenanceNumeric      = regexp.MustCompile(`^[1-9]\d*$`)
	provenanceModel        = regexp.MustCompile(`^[A-Za-z0-9._/:@-]{1,128}$`)
	provenanceFieldStart   = regexp.MustCompile(`^[a-zA-Z0-9_-]+: `)
	provenanceRoutingState = map[string]bool{"selected": true, "pending": true, "failed": true, "rejected": true, "unavailable": true}
	provenanceEfforts      = map[string]bool{"none": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true, "off": true}
)

// provenanceReserved and provenanceGrouping are the reserved marker names
// stripExecutionProvenance removes (the latter with grouping markers).
var (
	provenanceReserved          = regexp.MustCompile(`(?i)<!--[-!\s]*gh-aw-(?:execution|agentic-workflow)\s*:`)
	provenanceGrouping          = regexp.MustCompile(`(?i)<!--[-!\s]*gh-aw-(?:execution|agentic-workflow|workflow-id|workflow-call-id|tracker-id|close-key|comment-type)\s*:`)
	provenanceUnclosedReserved  = regexp.MustCompile(`(?i)(<!--[-!\s]*)gh-aw-((?:execution|agentic-workflow)\s*:)`)
	provenanceUnclosedGrouping  = regexp.MustCompile(`(?i)(<!--[-!\s]*)gh-aw-((?:execution|agentic-workflow|workflow-id|workflow-call-id|tracker-id|close-key|comment-type)\s*:)`)
	provenanceReservedMarkerSet = []string{"gh-aw-agentic-workflow", "gh-aw-execution"}
)

// stripExecutionProvenance removes reserved execution markers (with grouping,
// also the automation grouping markers) from raw text; an unclosed reserved
// comment is defused. The result is trimmed at the end.
func stripExecutionProvenance(body string, grouping bool) string {
	reserved, unclosed := provenanceReserved, provenanceUnclosedReserved
	if grouping {
		reserved, unclosed = provenanceGrouping, provenanceUnclosedGrouping
	}
	var result strings.Builder
	position := 0
	for position < len(body) {
		start := strings.Index(body[position:], "<!--")
		if start < 0 {
			result.WriteString(body[position:])
			break
		}
		start += position
		result.WriteString(body[position:start])
		depth, end := 0, start
		for end < len(body) {
			switch {
			case strings.HasPrefix(body[end:], "<!--"):
				depth++
				end += 4
			case depth > 0 && strings.HasPrefix(body[end:], "--!>"):
				depth--
				end += 4
			case depth > 0 && strings.HasPrefix(body[end:], "-->"):
				depth--
				end += 3
			default:
				end++
			}
			if depth == 0 {
				break
			}
		}
		comment := body[start:end]
		if depth > 0 {
			if reserved.MatchString(comment) {
				comment = unclosed.ReplaceAllString(comment, "${1}gh-aw&#45;${2}")
			}
			result.WriteString(comment)
			break
		}
		if !reserved.MatchString(comment) {
			result.WriteString(comment)
		}
		position = end
	}
	return strings.TrimRightFunc(result.String(), jsWhitespace)
}

// validModelIdentifier is validateModelIdentifier: a marker-safe model name, else "".
func validModelIdentifier(value string) string {
	if provenanceModel.MatchString(value) {
		return value
	}
	return ""
}

// agenticWorkflowMetadata is getAgenticWorkflowMetadata: the marker fields in
// order name, tracker, engine, version, model, effort/routed, id, workflow_id, run.
func agenticWorkflowMetadata(workflowName, runURL string, getenv func(string) string) []reportField {
	fields := []reportField{{Key: "gh-aw-agentic-workflow", Value: workflowName}}
	add := func(key, value string) {
		if value != "" {
			fields = append(fields, reportField{Key: key, Value: value})
		}
	}
	add("gh-aw-tracker-id", getenv("GH_AW_TRACKER_ID"))
	add("engine", getenv("GH_AW_ENGINE_ID"))
	add("version", getenv("GH_AW_ENGINE_VERSION"))
	configured := validModelIdentifier(getenv("GH_AW_ENGINE_MODEL"))
	routing := getenv("GH_AW_MODEL_ROUTING_STATUS")
	if !provenanceRoutingState[routing] {
		add("model", configured)
	} else {
		model := ""
		if routing == "selected" {
			model = configured
			if primary := validModelIdentifier(getenv("GH_AW_PRIMARY_MODEL")); model == "" {
				model = primary
			}
		}
		if model == "" {
			requested := getenv("GH_AW_INFO_MODEL")
			if requested == "" {
				requested = getenv("GH_AW_ENGINE_MODEL")
			}
			model = validModelIdentifier(strings.Split(requested, "?")[0])
		}
		add("model", model)
		if routing == "selected" {
			if effort := getenv("GH_AW_ENGINE_MODEL_EFFORT"); provenanceEfforts[effort] {
				add("effort", effort)
			}
			add("routed", "true")
		} else {
			add("routed", routing)
		}
	}
	add("id", getenv("GITHUB_RUN_ID"))
	add("workflow_id", getenv("GH_AW_WORKFLOW_ID"))
	return append(fields, reportField{Key: "run", Value: runURL})
}

// executionProvenanceBlocks are the parsed provenance markers of
// appendExecutionProvenance("", workflowName): the agentic-workflow marker and
// the gh-aw-execution metadata. Missing or malformed run context fails.
func executionProvenanceBlocks(workflowName string, getenv func(string) string) ([]*reportNode, error) {
	required := func(name string) (string, error) {
		value := getenv(name)
		if value == "" || reportTrim(value) != value {
			return "", reportError("Missing or invalid safe-output execution provenance: " + name)
		}
		return value, nil
	}
	numeric := func(name string) (string, error) {
		value, err := required(name)
		if err == nil && !provenanceNumeric.MatchString(value) {
			err = reportError("Invalid safe-output execution provenance: " + name + " must be a positive integer")
		}
		return value, err
	}
	repository, err := required("GITHUB_REPOSITORY")
	if err != nil {
		return nil, err
	}
	if !provenanceRepository.MatchString(repository) {
		return nil, reportError("Invalid safe-output execution provenance: GITHUB_REPOSITORY must be owner/repo")
	}
	serverURL := getenv("GITHUB_SERVER_URL")
	if serverURL == "" {
		serverURL = "https://github.com"
	}
	server, err := url.Parse(serverURL)
	if err != nil || !strings.EqualFold(server.Scheme, "https") || server.Host == "" || server.User != nil || (server.Path != "" && server.Path != "/") || server.RawQuery != "" || server.ForceQuery || server.Fragment != "" {
		return nil, reportError("Invalid safe-output execution provenance: GITHUB_SERVER_URL must be an HTTPS origin")
	}
	host := strings.ToLower(server.Host)
	if port := server.Port(); port == "443" {
		host = strings.ToLower(server.Hostname())
	}
	values := map[string]string{}
	for _, check := range []struct {
		name    string
		numeric bool
	}{{"GITHUB_RUN_ID", true}, {"GITHUB_REPOSITORY_ID", true}, {"GH_AW_WORKFLOW_ID", false}, {"GITHUB_RUN_ATTEMPT", true}, {"GITHUB_JOB", false}, {"GH_AW_JOB_CHECK_RUN_ID", true}} {
		read := required
		if check.numeric {
			read = numeric
		}
		if values[check.name], err = read(check.name); err != nil {
			return nil, err
		}
	}
	runURL := "https://" + host + "/" + repository + "/actions/runs/" + values["GITHUB_RUN_ID"]
	metadata := reportData{
		{"version", 1},
		{"repo_id", values["GITHUB_REPOSITORY_ID"]},
		{"repository", repository},
		{"aw_workflow_id", values["GH_AW_WORKFLOW_ID"]},
		{"run_id", values["GITHUB_RUN_ID"]},
		{"run_attempt", values["GITHUB_RUN_ATTEMPT"]},
		{"run_url", runURL},
		{"publishing_job", reportData{{"key", values["GITHUB_JOB"]}, {"check_run_id", values["GH_AW_JOB_CHECK_RUN_ID"]}}},
	}
	// The marker is generated as one comment line and parsed back: its value runs
	// to the first ", <key>: " field separator.
	parts := agenticWorkflowMetadata(workflowName, runURL, getenv)
	var line strings.Builder
	for index, part := range parts {
		if index > 0 {
			line.WriteString(", ")
		}
		line.WriteString(part.Key + ": " + part.Value)
	}
	marker := &reportNode{Type: "xml_marker", Name: "gh-aw-agentic-workflow", hasValue: true, Tainted: reportProvenance(false)}
	segments := provenanceSplitFields(strings.TrimPrefix(line.String(), "gh-aw-agentic-workflow: "))
	marker.Value = segments[0]
	marker.Fields = []reportField{}
	for _, segment := range segments[1:] {
		key, value, _ := strings.Cut(segment, ": ")
		marker.Fields = append(marker.Fields, reportField{Key: key, Value: value})
	}
	return []*reportNode{marker, {Type: "json_marker", Name: "gh-aw-execution", Data: metadata, Tainted: reportProvenance(false)}}, nil
}

// provenanceSplitFields splits a marker value on /,\s+(?=[a-zA-Z0-9_-]+: )/.
func provenanceSplitFields(value string) []string {
	parts := []string{}
	last := 0
	for index := 0; index < len(value); index++ {
		if value[index] != ',' {
			continue
		}
		spaces := index + 1
		for spaces < len(value) && strings.ContainsRune(" \t\n\v\f\r", rune(value[spaces])) {
			spaces++
		}
		if spaces == index+1 || !provenanceFieldStart.MatchString(value[spaces:]) {
			continue
		}
		parts = append(parts, value[last:index])
		last = spaces
		index = spaces - 1
	}
	return append(parts, value[last:])
}

// provenanceStripMarkers removes reserved metadata markers, recursing into quotes,
// details and lists.
func provenanceStripMarkers(nodes []*reportNode) []*reportNode {
	result := []*reportNode{}
	for _, node := range nodes {
		if (node.Type == "xml_marker" || node.Type == "json_marker") && (node.Name == provenanceReservedMarkerSet[0] || node.Name == provenanceReservedMarkerSet[1]) {
			continue
		}
		copied := *node
		switch node.Type {
		case "quote", "details":
			copied.Children = provenanceStripMarkers(node.Children)
		case "list":
			copied.Items = make([][]*reportNode, len(node.Items))
			for index, item := range node.Items {
				copied.Items[index] = provenanceStripMarkers(item)
			}
		}
		result = append(result, &copied)
	}
	return result
}

// appendReportProvenance is appendReportExecutionProvenance: reserved markers
// replaced by this run's trusted provenance.
func appendReportProvenance(document report, workflowName string, getenv func(string) string) (report, error) {
	provenance, err := executionProvenanceBlocks(workflowName, getenv)
	if err != nil {
		return report{}, err
	}
	return report{Title: document.Title, Children: append(provenanceStripMarkers(document.Children), provenance...)}, nil
}
