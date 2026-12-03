//go:build !integration

package lint

import (
	"context"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnpinnedPackageExec(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	for _, tc := range []struct {
		name, script, shell string
		want                int
	}{
		{"npx without version", "npx -y cowsay hello", "", 1},
		{"npx latest", "npx --yes cowsay@latest", "", 1},
		{"npx range", "npx @scope/tool@^1.2.0", "", 1},
		{"npx package flag", "npx -p cowsay@1.0.0 -p lolcatjs cowsay hi", "", 1},
		{"npm exec", "npm exec -- cowsay", "", 1},
		{"sudo npx", "sudo -E npx cowsay", "", 1},
		{"npx github shorthand", "npx owner/repo", "", 1},
		{"uvx", "uvx ruff check .", "", 1},
		{"uvx latest", "uvx ruff@latest check", "", 1},
		{"uvx from range", "uvx --from 'ruff>=0.4' ruff check", "", 1},
		{"uv tool run with", "uv tool run --with plugin ruff==0.4.1 check", "", 1},
		{"pipx run", "pipx run black .", "", 1},
		{"go install latest", "go install golang.org/x/tools/cmd/deadcode@latest", "", 1},
		{"go run branch", "go run -tags ci example.com/tool@main ./...", "", 1},
		{"pip install", "pip install pandas matplotlib", "", 2},
		{"pip range", "pip3 install 'requests>=2'", "", 1},
		{"python module pip", "python3 -m pip install --user httpx", "", 1},
		{"uv pip install", "uv pip install --system httpx", "", 1},
		{"npm global", "npm install -g @openai/codex", "", 1},
		{"npm local package", "npm i --save-dev typescript@~5.4.0", "", 1},
		{"bare npm install", "npm install", "", 1},
		{"pinned npx", "npx -y @scope/tool@1.2.3 --flag", "", 0},
		{"pinned prerelease", "npx -y tool@1.2.3-beta.1", "", 0},
		{"npx no install", "npx --no eslint .", "", 0},
		{"npx git commit", "npx github:owner/repo#" + sha, "", 0},
		{"npx after npm ci", "npm ci\nnpx eslint .", "", 0},
		{"npx latest after npm ci", "npm ci\nnpx eslint@latest .", "", 1},
		{"npx local path", "npx ./bin/tool.js", "", 0},
		{"pinned uvx", "uvx ruff@0.4.1 check && uvx --from ruff==0.4.1 ruff", "", 0},
		{"pinned pipx", "pipx run --spec black==24.3.0 black .", "", 0},
		{"pinned go install", "go install golang.org/x/tools/gopls@v0.15.3", "", 0},
		{"go pseudo version", "go install example.com/tool@v0.0.0-20240101000000-abcdefabcdef", "", 0},
		{"go commit", "go install example.com/tool@" + sha, "", 0},
		{"go module install", "go install ./cmd/tool && go run ./cmd/gen && go install golang.org/x/tools/cmd/stringer", "", 0},
		{"go run program args", "go run ./cmd/tool example.com/tool@latest", "", 0},
		{"pinned pip", "pip install 'pandas==2.2.1' 'httpx[http2]==0.27.0; python_version > \"3.8\"'", "", 0},
		{"pip requirements", "pip install -r requirements.txt -e . ./dist/pkg.whl", "", 0},
		{"pip require hashes", "pip install --require-hashes pandas", "", 0},
		{"pip constraints", "pip install -c constraints.txt pandas", "", 0},
		{"pip self upgrade", "python -m pip install --upgrade pip", "", 0},
		{"npm ci", "npm ci && npm run build", "", 0},
		{"pinned npm install", "npm install -g @openai/codex@0.172.0", "", 0},
		{"dynamic version", `npx --yes "@scope/pkg@${VERSION:-0.11.0}"`, "", 0},
		{"expression version", "npx --yes cowsay@${{ inputs.version }}", "", 0},
		{"quoted text", `echo "npx -y cowsay"`, "", 0},
		{"comment", "# npx -y cowsay", "", 0},
		{"pwsh", "npx -y cowsay", "pwsh", 0},
		{"invalid syntax", "if", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"run": tc.script}
			if tc.shell != "" {
				fields["shell"] = tc.shell
			}
			workflow := &actions.Workflow{Jobs: []*actions.Job{{
				ID: "check", RunsOn: "ubuntu-latest",
				Steps: []actions.Step{actions.RawStep{Fields: fields}},
			}}}
			diagnostics := integrityTestRun(t, UnpinnedPackageExecRule(), Input{Workflow: workflow})
			require.Len(t, diagnostics, tc.want, "%v", diagnostics)
			for _, diagnostic := range diagnostics {
				assert.Equal(t, "jobs.check.steps[0].run", diagnostic.Path)
				assert.Equal(t, ActionsAST, diagnostic.Source)
				assert.Contains(t, diagnostic.Message, "unreviewed code")
			}
		})
	}
}

func TestUnpinnedPackageExecMessage(t *testing.T) {
	workflow := &actions.Workflow{Jobs: []*actions.Job{{
		ID: "check", RunsOn: "ubuntu-latest",
		Steps: []actions.Step{actions.RawStep{Fields: map[string]any{"run": "echo start\nnpx -y cowsay@latest"}}},
	}}}
	diagnostics := integrityTestRun(t, UnpinnedPackageExecRule(), Input{Workflow: workflow})
	require.Len(t, diagnostics, 1)
	assert.Equal(t, 2, diagnostics[0].Line)
	assert.Equal(t, `npx runs "cowsay@latest" with mutable version "latest" so each run can execute different, unreviewed code; `+
		`pin an exact version such as cowsay@<version> or install it from a committed lockfile with npm ci`, diagnostics[0].Message)
}

func TestUnpinnedPackageExecAuthoredSources(t *testing.T) {
	document, err := aw.Parse(`---
on:
  workflow_dispatch:
  steps:
    - uses: actions/setup-go@v5
    - run: |
        if ! command -v gopls >/dev/null; then
          go install golang.org/x/tools/gopls@latest
        fi
steps:
  - run: pip install pandas
mcp-servers:
  fetch:
    command: uvx
    args: [mcp-server-fetch]
  pinned:
    command: npx
    args: ["-y", "@modelcontextprotocol/server-memory@2025.4.25"]
  everything:
    command: npx
    args: ["-y", "@modelcontextprotocol/server-everything"]
  docker:
    container: ghcr.io/example/server:1.0.0
mcp-scripts:
  lint:
    run: |
      npm ci
      npx eslint .
  format:
    run: npx prettier --check .
---
Prompt.
`)
	require.NoError(t, err)
	// Compiler-generated Actions steps are ignored when the authored document is present.
	workflow := &actions.Workflow{Jobs: []*actions.Job{{
		ID: "agent", RunsOn: "ubuntu-latest",
		Steps: []actions.Step{actions.RawStep{Fields: map[string]any{"run": "go install golang.org/x/tools/gopls@latest"}}},
	}}}
	runner, err := Default().Select("unpinned-package-exec")
	require.NoError(t, err)
	diagnostics, err := runner.Run(context.Background(), Input{Workflow: workflow, Document: document})
	require.NoError(t, err)
	var paths []string
	for _, diagnostic := range diagnostics {
		assert.Equal(t, AWAST, diagnostic.Source)
		assert.Equal(t, Warning, diagnostic.Severity)
		paths = append(paths, diagnostic.Path)
	}
	assert.Equal(t, []string{"mcp-scripts.format.run", "mcp-servers.everything.args", "mcp-servers.fetch.args", "on.steps[1].run", "steps[0].run"}, paths)

	diagnostics, err = runner.Run(context.Background(), Input{
		Document: document, ResolvedMCPScripts: map[string]string{"imported": "uvx ruff"},
	})
	require.NoError(t, err)
	assert.Contains(t, diagnosticPaths(diagnostics), "mcp-scripts.imported.run")
	assert.NotContains(t, diagnosticPaths(diagnostics), "mcp-scripts.format.run")
}

func diagnosticPaths(diagnostics []Diagnostic) []string {
	paths := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		paths = append(paths, diagnostic.Path)
	}
	return paths
}
