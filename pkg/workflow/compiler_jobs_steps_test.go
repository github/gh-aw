//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ========================================
// Custom Job Setup and Pre-Step Tests
// ========================================

// TestBuildCustomJobsWithActivation tests building custom jobs with activation dependency
func TestBuildCustomJobsWithActivation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-jobs-test")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  custom_lint:
    runs-on: ubuntu-latest
    steps:
      - run: echo "lint"
  custom_build:
    runs-on: ubuntu-latest
    needs: custom_lint
    steps:
      - run: echo "build"
---

# Test Workflow

Test content`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("CompileWorkflow() error: %v", err)
	}

	// Read compiled output
	lockFile := filepath.Join(tmpDir, "test.lock.yml")
	content, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	yamlStr := string(content)

	// Check that custom jobs exist
	if !strings.Contains(yamlStr, "custom_lint:") {
		t.Error("Expected custom_lint job")
	}
	if !strings.Contains(yamlStr, "custom_build:") {
		t.Error("Expected custom_build job")
	}

	// custom_lint without explicit needs should depend on activation
	// custom_build has explicit needs so should keep that
}

// TestCustomJobPreStepsAreInsertedBeforeCheckout verifies jobs.<job-id>.pre-steps
// are emitted after setup-injected steps and before checkout in custom jobs.
func TestCustomJobPreStepsAreInsertedBeforeCheckout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-job-pre-steps")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  custom_job:
    runs-on: ubuntu-latest
    pre-steps:
      - name: Pre setup
        run: echo "pre"
      - name: Prepare token
        run: echo "token"
    steps:
      - name: Checkout repo
        uses: actions/checkout@v6
      - name: Main work
        run: echo "work"
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("CompileWorkflow() error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "test.lock.yml")
	content, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	yamlStr := string(content)
	customJobSection := extractJobSection(yamlStr, "custom_job")
	if customJobSection == "" {
		t.Fatal("Expected custom_job section in lock file")
	}

	assertStepOrderInSection(t, customJobSection,
		"- name: Configure GH_HOST for enterprise compatibility",
		"- name: Pre setup",
		"- name: Prepare token",
		"- name: Checkout repo",
		"- name: Main work",
	)
	assert.Contains(t, customJobSection, "persist-credentials: false", "custom job checkout should disable credential persistence by default")
}

func TestCustomJobCheckoutPreservesExplicitPersistCredentialsTrue(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-job-checkout-persist-true")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  custom_job:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout repo
        uses: actions/checkout@v6
        with:
          persist-credentials: true
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("CompileWorkflow() error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "test.lock.yml")
	content, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	yamlStr := string(content)
	customJobSection := extractJobSection(yamlStr, "custom_job")
	if customJobSection == "" {
		t.Fatal("Expected custom_job section in lock file")
	}

	assert.Contains(t, customJobSection, "persist-credentials: true", "explicit persist-credentials: true should be preserved")
	assert.NotContains(t, customJobSection, "persist-credentials: false", "compiler should not override explicit persist-credentials: true")
}

func TestCustomJobCheckoutHardensNullPersistCredentials(t *testing.T) {
	// A nil value for persist-credentials (YAML null) must be treated as absent
	// and hardened to false. The compiler rejects YAML null in with-fields before
	// reaching this function, but direct unit coverage guards against future
	// code paths that could pass a nil value through.
	stepMap := map[string]any{
		"uses": "actions/checkout@v6",
		"with": map[string]any{
			"persist-credentials": nil,
		},
	}
	ensureCheckoutPersistCredentials(stepMap)
	withMap, _ := stepMap["with"].(map[string]any)
	assert.Equal(t, false, withMap["persist-credentials"], "null persist-credentials should be hardened to false")
}

func TestPreStepsInsertAfterSetupBoundary(t *testing.T) {
	tmpDir := testutil.TempDir(t, "builtin-job-pre-steps-setup-boundary")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  pre_activation:
    pre-steps:
      - name: Pre-activation uses pre-step
        uses: actions/setup-node@v4
        with:
          node-version: "24"
  activation:
    pre-steps:
      - name: Activation run pre-step
        run: echo "activation prep"
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("CompileWorkflow() error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "test.lock.yml")
	content, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	yamlStr := string(content)
	var lockFileYAML map[string]any
	if err := yaml.Unmarshal(content, &lockFileYAML); err != nil {
		t.Fatalf("Expected generated lock file to be valid YAML: %v", err)
	}
	jobsNode, ok := lockFileYAML["jobs"].(map[string]any)
	if !ok {
		t.Fatalf("Expected generated lock file to contain jobs map, got: %T", lockFileYAML["jobs"])
	}
	if _, ok := jobsNode["pre_activation"]; !ok {
		t.Fatalf("Expected pre_activation job in parsed lock file YAML")
	}
	if _, ok := jobsNode["activation"]; !ok {
		t.Fatalf("Expected activation job in parsed lock file YAML")
	}

	preActivationSection := extractJobSection(yamlStr, "pre_activation")
	if preActivationSection == "" {
		t.Fatal("Expected pre_activation section in lock file")
	}
	preActivationJobNameIdx := indexInNonCommentLinesInSection(preActivationSection, "job-name: ${{ github.job }}")
	preActivationPreStepIdx := indexInNonCommentLinesInSection(preActivationSection, "- name: Pre-activation uses pre-step")
	preActivationMembershipCheckIdx := indexInNonCommentLinesInSection(preActivationSection, "- name: Check team membership for workflow")
	if preActivationJobNameIdx == -1 || preActivationPreStepIdx == -1 || preActivationMembershipCheckIdx == -1 {
		t.Fatalf("Expected setup body, pre-step, and membership check in pre_activation section:\n%s", preActivationSection)
	}
	if preActivationPreStepIdx <= preActivationJobNameIdx {
		t.Fatalf("Expected pre_activation pre-step to be inserted after setup step body in section:\n%s", preActivationSection)
	}
	if preActivationPreStepIdx >= preActivationMembershipCheckIdx {
		t.Fatalf("Expected pre_activation pre-step before the first regular step in section:\n%s", preActivationSection)
	}

	activationSection := extractJobSection(yamlStr, "activation")
	if activationSection == "" {
		t.Fatal("Expected activation section in lock file")
	}
	activationJobNameIdx := indexInNonCommentLinesInSection(activationSection, "job-name: ${{ github.job }}")
	activationPreStepIdx := indexInNonCommentLinesInSection(activationSection, "- name: Activation run pre-step")
	activationCheckoutIdx := indexInNonCommentLinesInSection(activationSection, "- name: Checkout base repository snapshot")
	if activationJobNameIdx == -1 || activationPreStepIdx == -1 || activationCheckoutIdx == -1 {
		t.Fatalf("Expected setup body, pre-step, and repository checkout in activation section:\n%s", activationSection)
	}
	if activationPreStepIdx <= activationJobNameIdx {
		t.Fatalf("Expected activation pre-step to be inserted after setup step body in section:\n%s", activationSection)
	}
	if activationPreStepIdx >= activationCheckoutIdx {
		t.Fatalf("Expected activation pre-step before checkout in section:\n%s", activationSection)
	}
}

func TestInsertPreStepsAfterSetupBeforeCheckout(t *testing.T) {
	tests := []struct {
		name     string
		steps    []string
		preSteps []string
		want     []string
	}{
		{
			name: "insert at next step boundary after setup id",
			steps: []string{
				"      - name: Setup Scripts",
				"        uses: actions/github-script@v7",
				"        with:",
				"          job-name: ${{ github.job }}",
				"        id: setup",
				"      - name: Checkout repository",
				"        uses: actions/checkout@v6",
			},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Setup Scripts",
				"        uses: actions/github-script@v7",
				"        with:",
				"          job-name: ${{ github.job }}",
				"        id: setup",
				"      - name: Pre setup",
				"        run: echo \"pre\"",
				"      - name: Checkout repository",
				"        uses: actions/checkout@v6",
			},
		},
		{
			name: "append when setup is final step and no boundary exists",
			steps: []string{
				"      - name: Setup Scripts",
				"        uses: actions/github-script@v7",
				"        id: setup",
			},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Setup Scripts",
				"        uses: actions/github-script@v7",
				"        id: setup",
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
		},
		{
			name: "insert before checkout when setup step is not present",
			steps: []string{
				"      - name: Checkout repository",
				"        uses: actions/checkout@v6",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
				"      - name: Checkout repository",
				"        uses: actions/checkout@v6",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
		},
		{
			name: "insert before token mint when no setup or checkout exists",
			steps: []string{
				"      - name: Generate GitHub App token",
				"        uses: actions/create-github-app-token@v3",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
				"      - name: Generate GitHub App token",
				"        uses: actions/create-github-app-token@v3",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
		},
		{
			name: "insert before token mint shorthand step without name",
			steps: []string{
				"      - uses: actions/create-github-app-token@v3",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
				"      - uses: actions/create-github-app-token@v3",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
		},
		{
			name: "insert after setup scaffold when token mint and checkout also present",
			steps: []string{
				"      - name: Setup Scripts",
				"        uses: actions/github-script@v7",
				"        id: setup",
				"      - name: Generate GitHub App token",
				"        uses: actions/create-github-app-token@v3",
				"      - name: Checkout repository",
				"        uses: actions/checkout@v6",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Setup Scripts",
				"        uses: actions/github-script@v7",
				"        id: setup",
				"      - name: Pre setup",
				"        run: echo \"pre\"",
				"      - name: Generate GitHub App token",
				"        uses: actions/create-github-app-token@v3",
				"      - name: Checkout repository",
				"        uses: actions/checkout@v6",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
		},
		{
			name: "insert before checkout shorthand step without name",
			steps: []string{
				"      - uses: actions/checkout@v6",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
				"      - uses: actions/checkout@v6",
				"      - name: Main work",
				"        run: echo \"work\"",
			},
		},
		{
			name: "return input steps unchanged when pre-steps are empty",
			steps: []string{
				"      - name: Main work",
				"        run: echo \"work\"",
			},
			preSteps: []string{},
			want: []string{
				"      - name: Main work",
				"        run: echo \"work\"",
			},
		},
		{
			name:  "insert pre-steps when steps are empty",
			steps: []string{},
			preSteps: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
			want: []string{
				"      - name: Pre setup",
				"        run: echo \"pre\"",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job := Job{Steps: tt.steps}
			job.insertPreStepsAtEarliestBoundary(tt.preSteps, false)
			got := job.Steps
			if !slices.Equal(got, tt.want) {
				t.Fatalf("insertPreStepsAtEarliestBoundary() mismatch\nwant:\n%q\ngot:\n%q", tt.want, got)
			}
		})
	}
}

func TestInsertSetupStepsAtStart(t *testing.T) {
	steps := []string{
		"      - name: Setup Scripts",
		"        uses: actions/github-script@v7",
		"        id: setup",
		"      - name: Set runtime paths",
		"        run: echo runtime",
		"      - name: Main work",
		"        run: echo work",
	}
	setupSteps := []string{
		"      - name: Setup extension",
		"        run: echo setup",
	}

	job := Job{Steps: steps}
	job.insertLegacySteps(0, setupSteps)
	got := job.Steps
	want := []string{
		"      - name: Setup extension",
		"        run: echo setup",
		"      - name: Setup Scripts",
		"        uses: actions/github-script@v7",
		"        id: setup",
		"      - name: Set runtime paths",
		"        run: echo runtime",
		"      - name: Main work",
		"        run: echo work",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("insertSetupStepsAtStart() mismatch\nwant:\n%q\ngot:\n%q", want, got)
	}
}

func TestCustomJobContainersWithValidation(t *testing.T) {
	tests := []struct {
		name      string
		builtin   bool
		config    string
		container any
		service   any
		wantShell string
		wantError string
	}{
		{
			name:      "image shorthand",
			config:    "    container: node:24\n    services:\n      cache: redis:7\n",
			container: "node:24",
			service:   map[string]any{"image": "redis:7"},
		},
		{
			name:      "sh-only image with registry secret and safe service port",
			config:    "    container:\n      image: alpine:3\n      credentials:\n        username: ${{ secrets.REGISTRY_USERNAME }}\n        password: ${{ secrets.REGISTRY_PASSWORD }}\n    services:\n      cache:\n        image: redis:7\n        credentials:\n          username: ${{ secrets.REDIS_USERNAME }}\n          password: ${{ secrets.REDIS_PASSWORD }}\n        ports: ['6379:6379']\n",
			container: map[string]any{"image": "alpine:3", "credentials": map[string]any{"username": "${{ secrets.REGISTRY_USERNAME }}", "password": "${{ secrets.REGISTRY_PASSWORD }}"}},
			service:   map[string]any{"image": "redis:7", "credentials": map[string]any{"username": "${{ secrets.REDIS_USERNAME }}", "password": "${{ secrets.REDIS_PASSWORD }}"}, "ports": []any{"6379:6379"}},
			wantShell: "sh",
		},
		{
			name:      "service entrypoint and command",
			config:    "    services:\n      cache:\n        image: redis:7\n        entrypoint: /usr/local/bin/redis-entrypoint.sh\n        command: redis-server --appendonly no\n",
			container: nil,
			service:   map[string]any{"image": "redis:7", "entrypoint": "/usr/local/bin/redis-entrypoint.sh", "command": "redis-server --appendonly no"},
		},
		{
			name:      "unknown container key",
			config:    "    container:\n      image: node:24\n      unexpected-container-key: true\n",
			wantError: "unexpected-container-key",
		},
		{
			name:      "unknown service key",
			config:    "    services:\n      cache:\n        image: redis:7\n        unexpected-service-key: true\n",
			wantError: "unexpected-service-key",
		},
		{
			name: "untrusted container credential expression",
			config: "    container:\n      image: alpine:3\n      credentials:\n" +
				"        username: ${{ github.event.issue.title }}\n        password: ${{ secrets.REGISTRY_PASSWORD }}\n",
			wantError: "untrusted context",
		},
		{
			name:      "untrusted service expression",
			config:    "    services:\n      cache:\n        image: ${{ steps.build.outputs.image }}\n",
			wantError: "untrusted context",
		},
		{
			name:      "built-in job container",
			builtin:   true,
			config:    "    container: node:24\n",
			wantError: "jobs.agent.container is not supported on built-in jobs",
		},
		{
			name:      "built-in job services",
			builtin:   true,
			config:    "    services:\n      cache: redis:7\n",
			wantError: "jobs.agent.services is not supported on built-in jobs",
		},
		{
			name:      "built-in job defaults",
			builtin:   true,
			config:    "    defaults:\n      run:\n        shell: bash\n",
			wantError: "jobs.agent.defaults is not supported on built-in jobs",
		},
		{
			name:      "built-in job snapshot",
			builtin:   true,
			config:    "    snapshot: custom-image\n",
			wantError: "jobs.agent.snapshot is not supported on built-in jobs",
		},
		{
			name:      "built-in job cancellation timeout",
			builtin:   true,
			config:    "    cancel-timeout-minutes: 5\n",
			wantError: "jobs.agent.cancel-timeout-minutes is not supported on built-in jobs",
		},
		{
			name:      "built-in job cache mode",
			builtin:   true,
			config:    "    cache-mode: read\n",
			wantError: "jobs.agent.cache-mode is not supported on built-in jobs",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "custom-job-containers")
			job := "  extra:\n    runs-on: ubuntu-latest\n" + tt.config + "    steps:\n      - run: echo extra\n"
			if tt.builtin {
				job = "  agent:\n" + tt.config
			}
			source := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
jobs:
` + job + `---
# Test workflow

Say hello.
`
			path := filepath.Join(tmpDir, "test.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0644))
			err := NewCompiler(WithSkipValidation(false)).CompileWorkflow(path)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}

			require.NoError(t, err)
			lock, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
			require.NoError(t, err)
			var compiled struct {
				Jobs map[string]struct {
					Container any            `yaml:"container"`
					Services  map[string]any `yaml:"services"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(lock, &compiled))
			require.Contains(t, compiled.Jobs, "extra")
			assert.Equal(t, tt.container, compiled.Jobs["extra"].Container)
			assert.Equal(t, map[string]any{"cache": tt.service}, compiled.Jobs["extra"].Services)
			if tt.wantShell != "" {
				customJobSection := extractJobSection(string(lock), "extra")
				assert.Contains(t, customJobSection, "shell: "+tt.wantShell)
			}
		})
	}
}

func TestCustomJobAdditionalActionFieldsWithValidation(t *testing.T) {
	for _, cacheMode := range []string{"read", "write", "write-only", "none"} {
		t.Run("cache-mode "+cacheMode, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "custom-job-action-fields")
			source := `---
on: workflow_dispatch
permissions:
  artifact-metadata: read
  contents: read
engine: copilot
strict: false
tools:
  cache-memory: true
jobs:
  extra:
    runs-on: ubuntu-latest
    container: alpine:3
    restore-memory: true
    permissions:
      artifact-metadata: write
    defaults:
      run:
        shell: bash
        working-directory: src
    snapshot:
      image-name: custom-runner
      version: '2'
      if: github.ref == 'refs/heads/main'
    cancel-timeout-minutes: 5
    cache-mode: ` + cacheMode + `
    steps:
      - run: echo extra
---
# Test workflow

Say hello.
`
			path := filepath.Join(tmpDir, "test.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0644))
			require.NoError(t, NewCompiler(WithSkipValidation(false)).CompileWorkflow(path))

			lock, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
			require.NoError(t, err)
			var compiled struct {
				Jobs map[string]map[string]any `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(lock, &compiled))
			require.Contains(t, compiled.Jobs, "extra")
			extra := compiled.Jobs["extra"]
			assert.Equal(t, cacheMode, extra["cache-mode"])
			assert.EqualValues(t, 5, extra["cancel-timeout-minutes"])
			assert.Equal(t, map[string]any{
				"run": map[string]any{"shell": "bash", "working-directory": "src"},
			}, extra["defaults"])
			assert.Equal(t, map[string]any{
				"image-name": "custom-runner",
				"version":    "2",
				"if":         "github.ref == 'refs/heads/main'",
			}, extra["snapshot"])
			steps, ok := extra["steps"].([]any)
			require.True(t, ok)
			foundHost, foundMemory, foundUser := false, false, false
			for _, rawStep := range steps {
				step := rawStep.(map[string]any)
				name, _ := step["name"].(string)
				switch {
				case step["id"] == "ghes-host-config":
					foundHost = true
					assert.Equal(t, "sh", step["shell"])
					assert.Equal(t, "${{ github.workspace }}", step["working-directory"])
				case strings.HasPrefix(name, "Create cache-memory directory"):
					foundMemory = true
					assert.Equal(t, "sh", step["shell"])
					assert.Equal(t, "${{ github.workspace }}", step["working-directory"])
				case step["run"] == "echo extra":
					foundUser = true
					assert.NotContains(t, step, "shell")
					assert.NotContains(t, step, "working-directory")
				}
			}
			assert.True(t, foundHost)
			assert.True(t, foundMemory)
			assert.True(t, foundUser)
			extraPermissions, ok := extra["permissions"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "write", extraPermissions["artifact-metadata"])

			agentPermissions, ok := compiled.Jobs["agent"]["permissions"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "read", agentPermissions["artifact-metadata"])
		})
	}

	t.Run("cancel timeout expression", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "custom-job-cancel-timeout-expression")
		source := `---
on: workflow_dispatch
permissions: {}
engine: copilot
strict: false
jobs:
  extra:
    runs-on: ubuntu-latest
    defaults:
      run:
        shell: sh
        working-directory: src
    cancel-timeout-minutes: '${{ github.run_number }}'
    steps:
      - run: echo extra
---
# Test workflow

Say hello.
`
		path := filepath.Join(tmpDir, "test.md")
		require.NoError(t, os.WriteFile(path, []byte(source), 0644))
		require.NoError(t, NewCompiler(WithSkipValidation(false)).CompileWorkflow(path))

		lock, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
		require.NoError(t, err)
		var compiled struct {
			Jobs map[string]map[string]any `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal(lock, &compiled))
		assert.Equal(t, "${{ github.run_number }}", compiled.Jobs["extra"]["cancel-timeout-minutes"])
		steps, ok := compiled.Jobs["extra"]["steps"].([]any)
		require.True(t, ok)
		host, ok := steps[0].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "ghes-host-config", host["id"])
		assert.Equal(t, "bash", host["shell"])
		assert.Equal(t, "${{ github.workspace }}", host["working-directory"])
	})

	t.Run("snapshot shorthand", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "custom-job-snapshot-shorthand")
		source := `---
on: workflow_dispatch
permissions: {}
engine: copilot
strict: false
jobs:
  extra:
    runs-on: ubuntu-latest
    snapshot: custom-runner
    steps:
      - run: echo extra
---
# Test workflow

Say hello.
`
		path := filepath.Join(tmpDir, "test.md")
		require.NoError(t, os.WriteFile(path, []byte(source), 0644))
		require.NoError(t, NewCompiler(WithSkipValidation(false)).CompileWorkflow(path))

		lock, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
		require.NoError(t, err)
		var compiled struct {
			Jobs map[string]map[string]any `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal(lock, &compiled))
		assert.Equal(t, "custom-runner", compiled.Jobs["extra"]["snapshot"])
	})
}

func TestCustomJobAdditionalActionFieldsRejectInvalidForms(t *testing.T) {
	tests := []struct {
		name      string
		fields    string
		wantError string
	}{
		{name: "unknown cache mode", fields: "    cache-mode: invalid\n", wantError: "cache-mode"},
		{name: "unknown run default", fields: "    defaults:\n      run:\n        invalid: value\n", wantError: "invalid"},
		{name: "untrusted default shell", fields: "    defaults:\n      run:\n        shell: '${{ github.event.issue.title }}'\n", wantError: "untrusted context"},
		{name: "untrusted default directory", fields: "    defaults:\n      run:\n        working-directory: '${{ github.event.issue.title }}'\n", wantError: "untrusted context"},
		{name: "snapshot without image name", fields: "    snapshot:\n      version: v2\n", wantError: "image-name"},
		{name: "invalid cancel timeout type", fields: "    cancel-timeout-minutes: true\n", wantError: "cancel-timeout-minutes"},
		{name: "invalid artifact metadata permission", fields: "    permissions:\n      artifact-metadata: admin\n", wantError: "artifact-metadata"},
		{name: "invalid service entrypoint type", fields: "    services:\n      cache:\n        image: redis:7\n        entrypoint: [bad]\n", wantError: "entrypoint"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "custom-job-action-fields-invalid")
			source := `---
on: workflow_dispatch
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  extra:
    runs-on: ubuntu-latest
` + tt.fields + `    steps:
      - run: echo extra
---
# Test workflow

Say hello.
`
			path := filepath.Join(tmpDir, "test.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0644))
			err := NewCompiler(WithSkipValidation(false)).CompileWorkflow(path)
			require.ErrorContains(t, err, tt.wantError)
		})
	}
}

func TestIsolateCustomJobRunSteps(t *testing.T) {
	input := []string{
		"      - name: Explicit shell\n        shell: bash\n        run: echo one\n",
		"      - name: Action\n        uses: actions/example@v1\n",
		"      - name: Default shell\n        run: echo two\n",
	}
	output := strings.Join(isolateCustomJobRunSteps(input, true), "")
	assert.Contains(t, output, "        shell: bash\n        working-directory: ${{ github.workspace }}\n        run: echo one\n")
	assert.Contains(t, output, "      - name: Action\n        uses: actions/example@v1\n")
	assert.Contains(t, output, "        shell: sh\n        working-directory: ${{ github.workspace }}\n        run: echo two\n")
}

func TestCustomJobArtifactMetadataPermissionNotGrantedByDefault(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-job-no-artifact-metadata-default")
	source := `---
on: workflow_dispatch
permissions: {}
engine: copilot
strict: false
jobs:
  extra:
    runs-on: ubuntu-latest
    steps:
      - run: echo extra
---
# Test workflow

Say hello.
`
	path := filepath.Join(tmpDir, "test.md")
	require.NoError(t, os.WriteFile(path, []byte(source), 0644))
	require.NoError(t, NewCompiler(WithSkipValidation(false)).CompileWorkflow(path))

	lock, err := os.ReadFile(filepath.Join(tmpDir, "test.lock.yml"))
	require.NoError(t, err)
	assert.NotContains(t, string(lock), "artifact-metadata:")
}

func TestCustomJobPreStepsSchemaValidation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-job-pre-steps-schema")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  custom_job:
    runs-on: ubuntu-latest
    pre-steps:
      name: Invalid pre-steps
      run: echo "invalid"
    steps:
      - run: echo "work"
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	err := compiler.CompileWorkflow(testFile)
	if err == nil {
		t.Fatal("Expected schema validation error for non-array jobs.<job-id>.pre-steps, got nil")
	}
	if !strings.Contains(err.Error(), "pre-steps") {
		t.Fatalf("Expected error to mention pre-steps, got: %v", err)
	}
}

func TestCustomJobSetupStepsSchemaValidation(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-job-setup-steps-schema")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  custom_job:
    runs-on: ubuntu-latest
    setup-steps:
      name: Invalid setup-steps
      run: echo "invalid"
    steps:
      - run: echo "work"
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	err := compiler.CompileWorkflow(testFile)
	if err == nil {
		t.Fatal("Expected schema validation error for non-array jobs.<job-id>.setup-steps, got nil")
	}
	if !strings.Contains(err.Error(), "setup-steps") {
		t.Fatalf("Expected error to mention setup-steps, got: %v", err)
	}
}

func TestCustomJobSetupAndPreStepsOrdering(t *testing.T) {
	tmpDir := testutil.TempDir(t, "custom-job-setup-and-pre-steps")

	frontmatter := `---
on: push
permissions:
  contents: read
engine: copilot
strict: false
jobs:
  custom_job:
    runs-on: ubuntu-latest
    setup-steps:
      - name: Setup step
        run: echo "setup"
    pre-steps:
      - name: Pre step
        run: echo "pre"
    steps:
      - name: Main step
        run: echo "work"
---

# Test Workflow
`

	testFile := filepath.Join(tmpDir, "test.md")
	if err := os.WriteFile(testFile, []byte(frontmatter), 0644); err != nil {
		t.Fatal(err)
	}

	compiler := NewCompiler()
	if err := compiler.CompileWorkflow(testFile); err != nil {
		t.Fatalf("CompileWorkflow() returned error: %v", err)
	}

	lockFile := filepath.Join(tmpDir, "test.lock.yml")
	lockContent, err := os.ReadFile(lockFile)
	if err != nil {
		t.Fatalf("Failed to read lock file: %v", err)
	}

	customJobSection := extractJobSection(string(lockContent), "custom_job")
	if customJobSection == "" {
		t.Fatal("Expected custom_job section")
	}
	assertStepOrderInSection(t, customJobSection,
		"- name: Setup step",
		"- name: Configure GH_HOST for enterprise compatibility",
		"- name: Pre step",
		"- name: Main step",
	)
}

func assertStepOrderInSection(t *testing.T, section string, orderedSteps ...string) {
	t.Helper()

	prev := -1
	for _, step := range orderedSteps {
		idx := indexInNonCommentLinesInSection(section, step)
		if idx == -1 {
			t.Fatalf("Expected step %q in section:\n%s", step, section)
		}
		if prev >= idx {
			t.Fatalf("Expected step order %v in section, but %q appeared at %d after previous index %d\n%s",
				orderedSteps, step, idx, prev, section)
		}
		prev = idx
	}
}

func indexInNonCommentLinesInSection(content string, target string) int {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.Contains(line, target) {
			return i
		}
	}
	return -1
}
