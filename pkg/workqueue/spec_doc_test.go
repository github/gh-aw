package workqueue

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The work queue documentation must describe the v6 protocol this package implements:
// specification tables are checked against the engine's closed field, request, reason and
// role tables and its limits.

const (
	specDocRoot          = "../.."
	specDeploymentPath   = "docs/src/content/docs/patterns/workqueue-ops.md"
	specReferencePath    = "docs/src/content/docs/reference/work-queue.md"
	specificationPath    = "docs/src/content/docs/specs/work-queue-specification.md"
	specInstructionsPath = ".github/aw/work-queue.md"
)

var (
	specQueueDocs = []string{specDeploymentPath, specReferencePath, specificationPath, specInstructionsPath}
	// specRemovedV3 matches retired v3 concepts that current docs must not describe.
	specRemovedV3     = regexp.MustCompile(`(?i)policy epoch|policy_epoch|PoolInstall|DeliveryEvidence|DeliveryFailure|delivery barrier|keep_open|expires_at|retry_not_before|admission_paused|grants_paused|logical_limit|native_limit|class_weights|accounting_weights|backoff_seconds|work_queue_explain|sync-issues|transactions\.tsp|activation_pending|recovery_required|installed Policy`)
	specBackticked    = regexp.MustCompile("`([^`]+)`")
	specMarkdownLink  = regexp.MustCompile(`\[[^\]\n]*\]\(([^)\s]+)\)`)
	specInstructLink  = regexp.MustCompile(`\[[^\]\n]*\]\(([^)#]+)(?:#[^)]*)?\)`)
	specHeading       = regexp.MustCompile(`(?m)^#{1,6} (.+)$`)
	specSlugDrop      = regexp.MustCompile(`[^\p{L}\p{N}_\s-]`)
	specWhitespace    = regexp.MustCompile(`\s`)
	specFrontmatter   = regexp.MustCompile(`(?s)^---\n(.*?)\n---`)
	specRepositoryURL = regexp.MustCompile(`^https://github\.com/github/gh-aw/(?:blob|tree)/main/(.+)$`)
	specURLScheme     = regexp.MustCompile(`^[a-z]+:`)
)

func readSpecFile(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(specDocRoot, file))
	require.NoError(t, err)
	return string(data)
}

// specTableRow returns the cells of the Markdown table row whose first cell is name in backticks.
func specTableRow(t *testing.T, source, name string) []string {
	t.Helper()
	for row := range strings.SplitSeq(source, "\n") {
		if strings.HasPrefix(row, "| `"+name+"` |") {
			cells := strings.Split(row, "|")
			return cells[1 : len(cells)-1]
		}
	}
	require.Failf(t, "missing table row", "table row for %s", name)
	return nil
}

func specBackticks(cell string) []string {
	values := []string{}
	for _, match := range specBackticked.FindAllStringSubmatch(cell, -1) {
		values = append(values, match[1])
	}
	return values
}

func specSorted(values []string) []string {
	return slices.Sorted(slices.Values(values))
}

func specStaleLines(source string) []string {
	stale := []string{}
	for line := range strings.SplitSeq(source, "\n") {
		if specRemovedV3.MatchString(line) {
			stale = append(stale, line)
		}
	}
	return stale
}

func TestSpecDoc(t *testing.T) {
	t.Run("documents the current work-queue tool in the generated frontmatter reference", func(t *testing.T) {
		source := readSpecFile(t, "docs/src/content/docs/reference/frontmatter-full.md")
		start := strings.Index(source, "  # Read the version-"+strconv.Itoa(protocol.Version)+" activation snapshot")
		require.Greater(t, start, -1)
		end := strings.Index(source[start:], "  # Cache memory MCP configuration")
		require.Greater(t, end, -1)
		queue := source[start : start+end]
		assert.Regexp(t, `(?m)^  work-queue:\s*$`, queue)
		assert.Contains(t, queue, "work-queue: null")
		assert.Contains(t, queue, "worker: true")
		assert.NotRegexp(t, `\bstorage:`, queue)
		assert.NotRegexp(t, `(?i)version-3|installed`, queue)
	})

	t.Run("keeps the specification tables in sync with the v6 replay contract", func(t *testing.T) {
		spec := readSpecFile(t, specificationPath)
		require.Equal(t, 6, protocol.Version)
		assert.Contains(t, spec, `{"version":6,`)

		for kind, strategy := range protocol.OperationKindTable {
			fields := strategy.Shape
			cells := specTableRow(t, spec, kind)
			assert.Equal(t, specSorted(fields.Required), specSorted(specBackticks(cells[1])), "%s required fields", kind)
			assert.Equal(t, specSorted(fields.Optional), specSorted(specBackticks(cells[2])), "%s optional fields", kind)
		}
		for _, removed := range []string{"Policy", "PoolInstall", "Deployment", "Control", "Result", "DeliveryFailure"} {
			assert.NotContains(t, protocol.OperationKindTable, removed)
		}

		for kind, request := range protocol.RequestKindTable {
			cells := specTableRow(t, spec, kind)
			assert.Equal(t, specSorted(request.Operations), specSorted(specBackticks(cells[2])), "%s operations", kind)
			assert.Subset(t, specBackticks(cells[1]), request.Parameters, "%s parameters", kind)
		}

		reasonStart, reasonEnd := strings.Index(spec, "### 6.2 Reasons"), strings.Index(spec, "### 6.3 Roles")
		require.True(t, reasonStart > -1 && reasonEnd > reasonStart)
		reasonSection := spec[reasonStart:reasonEnd]
		for kind, allowed := range map[string][]string{"ClaimCancellation": protocol.ClaimCancellationReasons, "WorkCancellation": protocol.WorkCancellationReasons, "Release": protocol.ReleaseReasons} {
			assert.Equal(t, specSorted(allowed), specSorted(specBackticks(specTableRow(t, reasonSection, kind)[1])), "%s reasons", kind)
		}

		roleEnd := strings.Index(spec, "## 7. Projection")
		require.Greater(t, roleEnd, reasonEnd)
		roleSection := spec[reasonEnd:roleEnd]
		for kind, strategy := range protocol.OperationKindTable {
			kindRoles := strategy.Roles
			var row string
			for line := range strings.SplitSeq(roleSection, "\n") {
				if strings.HasPrefix(line, "| ") && slices.Contains(specBackticks(strings.Split(line, "|")[1]), kind) {
					row = line
					break
				}
			}
			require.NotEmpty(t, row, "role row for %s", kind)
			documented := []string{}
			for _, value := range specBackticks(strings.Split(row, "|")[2]) {
				if slices.Contains(protocol.Roles, value) {
					documented = append(documented, value)
				}
			}
			assert.Equal(t, specSorted(kindRoles), specSorted(documented), "%s roles", kind)
		}

		for name, value := range map[string]int{
			"PAYLOAD_BYTES": protocol.PayloadBytes, "OPERATIONS_PER_COMMIT": protocol.OperationsPerCommit, "GRAPH_NODES": protocol.GraphNodes, "PREDECESSORS": protocol.Predecessors,
			"ASSIGNMENT_BYTES": protocol.AssignmentBytes, "EFFECTS_BYTES": protocol.EffectsBytes, "LEDGER_BYTES": protocol.LedgerBytes, "CHECKPOINT_AFTER_LINES": protocol.CheckpointAfterLines, "MAX_PENDING_WORK": protocol.MaxPendingWork,
		} {
			assert.Equal(t, strconv.Itoa(value), strings.TrimSpace(specTableRow(t, spec, name)[1]), name)
		}
	})

	t.Run("describes only the v6 one-clock protocol", func(t *testing.T) {
		for _, file := range specQueueDocs {
			assert.Empty(t, specStaleLines(readSpecFile(t, file)), file)
		}
		assert.Contains(t, readSpecFile(t, specReferencePath), "Git-backed")
		assert.Contains(t, readSpecFile(t, specificationPath), "One clock.")
	})

	t.Run("separates published docs and specifications from bounded agent instructions", func(t *testing.T) {
		for _, file := range []string{specDeploymentPath, specReferencePath, specificationPath} {
			frontmatter := specFrontmatter.FindStringSubmatch(readSpecFile(t, file))
			require.NotNil(t, frontmatter, file)
			assert.Regexp(t, `(?m)^title: [^\n]+$`, frontmatter[1], file)
			assert.Regexp(t, `(?m)^description: [^\n]+$`, frontmatter[1], file)
		}
		assert.FileExists(t, filepath.Join(specDocRoot, "specs/work-queue/WorkQueueV6.tla"))
		assert.NoFileExists(t, filepath.Join(specDocRoot, "specs/work-queue/transactions.tsp"))

		instructions := readSpecFile(t, specInstructionsPath)
		assert.LessOrEqual(t, len(strings.Fields(instructions)), 800)
		assert.NotContains(t, instructions, "```json")
		root, err := filepath.Abs(specDocRoot)
		require.NoError(t, err)
		linked := []string{}
		for _, match := range specInstructLink.FindAllStringSubmatch(instructions, -1) {
			linked = append(linked, filepath.Join(root, filepath.Dir(specInstructionsPath), match[1]))
		}
		for _, file := range []string{specDeploymentPath, specReferencePath, specificationPath} {
			assert.Contains(t, linked, filepath.Join(root, file))
		}
		for _, invariant := range []string{
			"issue-backed WorkQueueOps", "Absent branches are empty", "reject malformed/unsupported logs", "max_claims", "max_dispatches",
			"Standalone seeding is unsupported", "Repository access rules are GitHub's responsibility", "`max_attempts`", "One clock",
		} {
			assert.Contains(t, instructions, invariant)
		}
	})

	t.Run("routes queue tasks through both installed and checked-in dispatchers", func(t *testing.T) {
		for _, file := range []string{".github/skills/agentic-workflows/SKILL.md", "pkg/cli/data/agentic_workflows_skill.md"} {
			dispatcher := readSpecFile(t, file)
			assert.Contains(t, dispatcher, "Design, deploy, inspect or recover a Git-backed work queue: `.github/aw/work-queue.md`", file)
			assert.Contains(t, dispatcher, "also load `.github/aw/work-queue.md` after the primary prompt", file)
		}
		var fallback []string
		require.NoError(t, json.Unmarshal([]byte(readSpecFile(t, "pkg/cli/data/agentic_workflows_fallback_aw_files.json")), &fallback))
		assert.Contains(t, fallback, "work-queue.md")
		assert.Contains(t, readSpecFile(t, ".github/aw/patterns.md"), "### Git-backed Work Queue")
		automation := readSpecFile(t, ".github/aw/safe-outputs-automation.md")
		assert.Contains(t, automation, "use `work_queue_dispatch_next`")
		assert.NotContains(t, automation, "pass `work_queue: {work_id: \"<id>\"}`")
	})

	t.Run("treats genuine factory queue absence as an empty backlog", func(t *testing.T) {
		dispatcher := readSpecFile(t, ".github/workflows/eslint-factory-dispatcher.md")
		assert.Contains(t, dispatcher, `work-queue work_queue_read '{"pool":"eslint-factory","limit":32}'`)
		assert.Contains(t, dispatcher, "Treat it as an empty backlog; the first trusted producer submission")
		assert.Contains(t, dispatcher, "shared/work-queue-staged-plan.md")
		assert.Contains(t, readSpecFile(t, ".github/workflows/shared/work-queue-staged-plan.md"), "Trusted processing verifies the exact batch")
		assert.Contains(t, dispatcher, "Even an empty snapshot can be stale.")
		assert.Contains(t, dispatcher, "Do not call ordinary `dispatch_workflow`")
		factory := readSpecFile(t, "docs/src/content/docs/gallery/linter-factory.md")
		assert.Contains(t, factory, "gh aw work-queue --repo OWNER/REPO stats --json")
		assert.Empty(t, specStaleLines(factory))
	})

	t.Run("resolves queue documentation links after relocation", func(t *testing.T) {
		root, err := filepath.Abs(specDocRoot)
		require.NoError(t, err)
		files := append(slices.Clone(specQueueDocs), "specs/work-queue/README.md", "docs/src/content/docs/gallery/daily-report-portfolio.md", "docs/src/content/docs/gallery/linter-factory.md")
		for _, file := range files {
			for _, match := range specMarkdownLink.FindAllStringSubmatch(readSpecFile(t, file), -1) {
				link := match[1]
				destination, anchor, _ := strings.Cut(link, "#")
				var target string
				if repository := specRepositoryURL.FindStringSubmatch(destination); repository != nil {
					target = filepath.Join(root, repository[1])
				} else if page, ok := strings.CutPrefix(destination, "/gh-aw/"); ok {
					target = filepath.Join(root, "docs/src/content/docs", page)
				} else if specURLScheme.MatchString(destination) || strings.HasPrefix(destination, "/") {
					continue
				} else if destination != "" {
					target = filepath.Join(root, filepath.Dir(file), destination)
				} else {
					target = filepath.Join(root, file)
				}
				if strings.HasSuffix(destination, "/") {
					for _, candidate := range []string{target + ".md", target + ".mdx", filepath.Join(target, "index.md"), filepath.Join(target, "index.mdx")} {
						if _, err := os.Stat(candidate); err == nil {
							target = candidate
							break
						}
					}
				}
				_, err := os.Stat(target)
				require.NoError(t, err, "%s: %s", file, link)
				if anchor != "" && strings.HasSuffix(target, ".md") {
					data, err := os.ReadFile(target)
					require.NoError(t, err)
					headings := []string{}
					for _, heading := range specHeading.FindAllStringSubmatch(string(data), -1) {
						headings = append(headings, specWhitespace.ReplaceAllString(specSlugDrop.ReplaceAllString(strings.ToLower(heading[1]), ""), "-"))
					}
					assert.Contains(t, headings, anchor, "%s: %s", file, link)
				}
			}
		}
	})
}
