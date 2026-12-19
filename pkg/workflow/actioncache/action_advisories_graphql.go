package actioncache

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/workflow/ghcli"
)

// actionAdvisoryGraphQLBatchSize bounds aliases per query. GitHub charges one
// rate-limit point per 100 connections, so 100 aliases of first:100 cost 1.
const actionAdvisoryGraphQLBatchSize = 100

// actionAdvisoryGraphQLMaxRounds bounds per-package pagination rounds.
const actionAdvisoryGraphQLMaxRounds = 10

const actionAdvisoryGraphQLFragment = `fragment V on SecurityVulnerabilityConnection {
  pageInfo { hasNextPage endCursor }
  nodes {
    package { ecosystem name }
    vulnerableVersionRange
    firstPatchedVersion { identifier }
    advisory { ghsaId permalink severity withdrawnAt }
  }
}`

// ActionAdvisoryBatchFetcher returns the actions-ecosystem advisories for each
// requested package, keyed by lower-cased package name. Each advisory lists
// only the vulnerabilities of that package. On error, the map holds the
// packages that were fetched before the failure.
type ActionAdvisoryBatchFetcher func(ctx context.Context, packages []string) (map[string][]GitHubActionAdvisory, error)

type actionAdvisoryGraphQLPage struct {
	pkg, after string
}

type actionAdvisoryGraphQLResponse struct {
	Data   map[string]*actionAdvisoryGraphQLConnection `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

type actionAdvisoryGraphQLConnection struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []actionAdvisoryGraphQLNode `json:"nodes"`
}

type actionAdvisoryGraphQLNode struct {
	Package struct {
		Ecosystem string `json:"ecosystem"`
		Name      string `json:"name"`
	} `json:"package"`
	VulnerableVersionRange string `json:"vulnerableVersionRange"`
	FirstPatchedVersion    *struct {
		Identifier string `json:"identifier"`
	} `json:"firstPatchedVersion"`
	Advisory struct {
		GHSAID      string  `json:"ghsaId"`
		Permalink   string  `json:"permalink"`
		Severity    string  `json:"severity"`
		WithdrawnAt *string `json:"withdrawnAt"`
	} `json:"advisory"`
}

// fetchGitHubActionAdvisoriesBatch queries GraphQL securityVulnerabilities with
// one aliased field per package, so a whole workflow set needs one request per
// actionAdvisoryGraphQLBatchSize packages instead of one REST call per repo.
// GraphQL requires authentication; callers fall back to the REST fetcher.
func fetchGitHubActionAdvisoriesBatch(ctx context.Context, packages []string) (map[string][]GitHubActionAdvisory, error) {
	return fetchActionAdvisoriesGraphQL(ctx, packages, runActionAdvisoryGraphQL)
}

type actionAdvisoryGraphQLRunner func(ctx context.Context, body []byte) ([]byte, error)

func fetchActionAdvisoriesGraphQL(ctx context.Context, packages []string, run actionAdvisoryGraphQLRunner) (map[string][]GitHubActionAdvisory, error) {
	results := make(map[string][]GitHubActionAdvisory, len(packages))
	for start := 0; start < len(packages); start += actionAdvisoryGraphQLBatchSize {
		chunk := packages[start:min(start+actionAdvisoryGraphQLBatchSize, len(packages))]
		nodes, err := fetchActionAdvisoryGraphQLChunk(ctx, chunk, run)
		if err != nil {
			return results, err
		}
		for _, pkg := range chunk {
			results[strings.ToLower(pkg)] = groupActionAdvisoryGraphQLNodes(nodes[pkg])
		}
	}
	return results, nil
}

func fetchActionAdvisoryGraphQLChunk(ctx context.Context, chunk []string, run actionAdvisoryGraphQLRunner) (map[string][]actionAdvisoryGraphQLNode, error) {
	nodes := make(map[string][]actionAdvisoryGraphQLNode, len(chunk))
	pages := make([]actionAdvisoryGraphQLPage, 0, len(chunk))
	for _, pkg := range chunk {
		pages = append(pages, actionAdvisoryGraphQLPage{pkg: pkg})
	}
	for round := 0; len(pages) > 0; round++ {
		if round >= actionAdvisoryGraphQLMaxRounds {
			return nil, fmt.Errorf("query GitHub Security Advisories via GraphQL: pagination exceeded %d rounds", actionAdvisoryGraphQLMaxRounds)
		}
		body, err := buildActionAdvisoryGraphQLRequest(pages)
		if err != nil {
			return nil, err
		}
		output, err := run(ctx, body)
		if err != nil {
			return nil, err
		}
		var response actionAdvisoryGraphQLResponse
		if err := json.Unmarshal(output, &response); err != nil {
			return nil, fmt.Errorf("parse advisory GraphQL response: %w", err)
		}
		if len(response.Errors) > 0 {
			return nil, fmt.Errorf("query GitHub Security Advisories via GraphQL: %s", response.Errors[0].Message)
		}
		var next []actionAdvisoryGraphQLPage
		for i, page := range pages {
			connection := response.Data[fmt.Sprintf("p%d", i)]
			if connection == nil {
				return nil, fmt.Errorf("query GitHub Security Advisories via GraphQL: missing result for %s", page.pkg)
			}
			nodes[page.pkg] = append(nodes[page.pkg], connection.Nodes...)
			if cursor := connection.PageInfo.EndCursor; connection.PageInfo.HasNextPage && cursor != "" && cursor != page.after {
				next = append(next, actionAdvisoryGraphQLPage{pkg: page.pkg, after: cursor})
			}
		}
		pages = next
	}
	return nodes, nil
}

// buildActionAdvisoryGraphQLRequest passes package names as variables so
// untrusted workflow content is never interpolated into the query text.
func buildActionAdvisoryGraphQLRequest(pages []actionAdvisoryGraphQLPage) ([]byte, error) {
	var parameters, fields strings.Builder
	variables := make(map[string]any, 2*len(pages))
	for i, page := range pages {
		fmt.Fprintf(&parameters, "$p%d: String!, $a%d: String, ", i, i)
		fmt.Fprintf(&fields, "  p%d: securityVulnerabilities(ecosystem: ACTIONS, package: $p%d, first: 100, after: $a%d) { ...V }\n", i, i, i)
		variables[fmt.Sprintf("p%d", i)] = page.pkg
		if page.after != "" {
			variables[fmt.Sprintf("a%d", i)] = page.after
		} else {
			variables[fmt.Sprintf("a%d", i)] = nil
		}
	}
	query := "query(" + strings.TrimSuffix(parameters.String(), ", ") + ") {\n" + fields.String() + "}\n" + actionAdvisoryGraphQLFragment
	return json.Marshal(map[string]any{"query": query, "variables": variables})
}

// groupActionAdvisoryGraphQLNodes converts per-range vulnerability nodes into
// REST-shaped advisories, merging ranges of the same GHSA in first-seen order.
func groupActionAdvisoryGraphQLNodes(nodes []actionAdvisoryGraphQLNode) []GitHubActionAdvisory {
	advisories := make([]GitHubActionAdvisory, 0, len(nodes))
	positions := make(map[string]int)
	for _, node := range nodes {
		vulnerability := GitHubActionAdvisoryVulnerability{VulnerableVersionRange: node.VulnerableVersionRange}
		vulnerability.Package.Ecosystem = strings.ToLower(node.Package.Ecosystem)
		vulnerability.Package.Name = node.Package.Name
		if node.FirstPatchedVersion != nil {
			vulnerability.FirstPatchedVersion = node.FirstPatchedVersion.Identifier
		}
		if position, seen := positions[node.Advisory.GHSAID]; seen {
			advisories[position].Vulnerabilities = append(advisories[position].Vulnerabilities, vulnerability)
			continue
		}
		positions[node.Advisory.GHSAID] = len(advisories)
		advisories = append(advisories, GitHubActionAdvisory{
			GHSAID:          node.Advisory.GHSAID,
			Severity:        normalizeGraphQLAdvisorySeverity(node.Advisory.Severity),
			HTMLURL:         node.Advisory.Permalink,
			WithdrawnAt:     node.Advisory.WithdrawnAt,
			Vulnerabilities: []GitHubActionAdvisoryVulnerability{vulnerability},
		})
	}
	return advisories
}

// normalizeGraphQLAdvisorySeverity maps GraphQL severities (LOW, MODERATE,
// HIGH, CRITICAL) to the REST spelling (low, medium, high, critical).
func normalizeGraphQLAdvisorySeverity(severity string) string {
	severity = strings.ToLower(severity)
	if severity == "moderate" {
		return "medium"
	}
	return severity
}

func runActionAdvisoryGraphQL(ctx context.Context, body []byte) ([]byte, error) {
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := ghcli.ExecGHContext(callCtx, "api", "graphql", "--input", "-")
	ghcli.ForceGitHubComGHEnvContext(callCtx, cmd)
	cmd.Stdin = bytes.NewReader(body)
	output, err := cmd.Output()
	if err != nil {
		if ctxErr := callCtx.Err(); ctxErr != nil {
			// A killed gh process reports only "signal: killed"; keep the cause.
			err = fmt.Errorf("%w (%w)", ctxErr, err)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if stderr := bytes.TrimSpace(exitErr.Stderr); len(stderr) > 0 {
				return nil, fmt.Errorf("query GitHub Security Advisories via GraphQL: %w: %s", err, stderr)
			}
		}
		return nil, fmt.Errorf("query GitHub Security Advisories via GraphQL: %w", err)
	}
	return output, nil
}
