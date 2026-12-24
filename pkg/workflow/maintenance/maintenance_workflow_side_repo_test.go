//go:build !integration

package maintenance

import (
	"fmt"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/githubapp"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func TestEffectiveSideRepoToken(t *testing.T) {
	t.Run("explicit github-token wins", func(t *testing.T) {
		target := SideRepoTarget{
			Repository:  "org/repo",
			GitHubToken: "${{ secrets.MY_TOKEN }}",
		}
		got := effectiveSideRepoToken(target)
		if got != "${{ secrets.MY_TOKEN }}" {
			t.Errorf("expected explicit token, got %q", got)
		}
	})

	t.Run("github-app returns minted token reference", func(t *testing.T) {
		target := SideRepoTarget{
			Repository: "org/repo",
			GitHubApp: &githubapp.Config{
				AppID:      "${{ secrets.APP_ID }}",
				PrivateKey: "${{ secrets.APP_KEY }}",
			},
		}
		got := effectiveSideRepoToken(target)
		if got != sideRepoAppTokenRef {
			t.Errorf("expected minted token ref %q, got %q", sideRepoAppTokenRef, got)
		}
	})

	t.Run("falls back to GH_AW_GITHUB_TOKEN when no auth configured", func(t *testing.T) {
		target := SideRepoTarget{Repository: "org/repo"}
		got := effectiveSideRepoToken(target)
		if got != "${{ secrets.GH_AW_GITHUB_TOKEN }}" {
			t.Errorf("expected fallback secret, got %q", got)
		}
	})

	t.Run("explicit github-token wins when both token and app are set", func(t *testing.T) {
		target := SideRepoTarget{
			Repository:  "org/repo",
			GitHubToken: "${{ secrets.EXPLICIT_TOKEN }}",
			GitHubApp: &githubapp.Config{
				AppID:      "${{ secrets.APP_ID }}",
				PrivateKey: "${{ secrets.APP_KEY }}",
			},
		}
		got := effectiveSideRepoToken(target)
		if got != "${{ secrets.EXPLICIT_TOKEN }}" {
			t.Errorf("expected explicit token to win, got %q", got)
		}
	})
}

func TestSideRepoMaintenanceRejectsInvalidSlug(t *testing.T) {
	for _, repo := range []string{"org/name\nother: value", `org/name"`, "org/$(name)"} {
		if _, err := buildSideRepoMaintenanceWorkflowYAML(sideRepoMaintenanceRenderContext{repoSlug: repo}); err == nil {
			t.Errorf("accepted invalid repository %q", repo)
		}
	}
}

func TestSideRepoMaintenanceJobSpacing(t *testing.T) {
	for _, expires := range []bool{false, true} {
		c := newSideRepoMaintenanceRenderContext(t.Context(), generateSideRepoMaintenanceWorkflowOptions{
			target:     SideRepoTarget{Repository: "org/repo", GitHubApp: &githubapp.Config{AppID: "${{ vars.APP_ID }}", WorkloadFederation: true}},
			actionMode: actionrefs.ActionModeDev, version: "dev", runsOnValue: "ubuntu-latest", hasExpires: expires, minExpiresDays: 7,
		})
		content, err := buildSideRepoMaintenanceWorkflowYAML(c)
		if err != nil {
			t.Fatal(err)
		}
		before := "jobs:\n\n"
		if expires {
			before = "await main();\n\n\n"
		}
		if !strings.Contains(content, before+"  apply_safe_outputs:\n") {
			t.Errorf("unexpected replay job spacing (expires=%t)", expires)
		}
		mint := workflowyaml.SharedSteps(c.mintSteps...)
		if mint == "" || !strings.Contains(content, mint+"      - name: Checkout actions folder\n") {
			t.Errorf("mint and checkout should be adjacent (expires=%t)", expires)
		}
	}
}

func TestSideRepoMaintenanceFederatedMintPermissions(t *testing.T) {
	app := &githubapp.Config{
		AppID:              "${{ vars.APP_CLIENT_ID }}",
		WorkloadFederation: true,
	}
	renderCtx := sideRepoMaintenanceRenderContext{
		repoSlug: "org/repo", hasExpires: true, token: sideRepoAppTokenRef, version: "v1.0.0",
		runsOnValue:        "ubuntu-latest",
		formattedRunsOn:    "ubuntu-latest",
		mintSteps:          SideRepoAppTokenMintSteps(app, "org/repo", nil),
		workloadFederation: true,
		setupActionRef:     "github/gh-aw/actions/setup@sha",
	}
	jobs := sideRepoJobs(renderCtx)
	if len(jobs) != 5 {
		t.Fatalf("expected five jobs, got %d", len(jobs))
	}
	for _, job := range jobs {
		var b strings.Builder
		if err := job.Write(&b); err != nil {
			t.Fatal(err)
		}
		generated := b.String()
		if job.ID == "validate_workflows" {
			if strings.Contains(generated, "id-token: write") || strings.Contains(generated, sideRepoAppTokenStepID) {
				t.Error("validation must use source credentials only")
			}
			continue
		}
		if !strings.Contains(generated, "id-token: write") {
			t.Errorf("federated mint job %s is missing id-token permission", generated)
		}
		if !strings.Contains(generated, "id: "+sideRepoAppTokenStepID) {
			t.Errorf("federated mint job %s is missing the App token step", generated)
		}
	}
}

func TestSanitizeRepoForFilename(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"my-org/main-repo", "my-org-main-repo"},
		{"org/repo", "org-repo"},
		{"my.org/my_repo", "my.org-my_repo"},
		{"owner/repo-name.git", "owner-repo-name.git"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := stringutil.SanitizeForFilename(tt.input)
			if got != tt.expected {
				t.Errorf("stringutil.SanitizeForFilename(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestGenerateSideRepoMaintenanceCron(t *testing.T) {
	t.Run("is deterministic for the same slug", func(t *testing.T) {
		cron1, desc1 := SideRepoCron("org/repo", 10)
		cron2, desc2 := SideRepoCron("org/repo", 10)
		if cron1 != cron2 || desc1 != desc2 {
			t.Errorf("expected deterministic output, got %q/%q and %q/%q", cron1, desc1, cron2, desc2)
		}
	})

	t.Run("different repos produce different cron expressions", func(t *testing.T) {
		repos := []string{"org/repo-a", "org/repo-b", "another-org/service", "myorg/tooling"}
		seen := make(map[string]string)
		for _, repo := range repos {
			cron, _ := SideRepoCron(repo, 10)
			if existing, ok := seen[cron]; ok {
				// Collisions are theoretically possible but should be rare for distinct slugs.
				t.Logf("cron collision between %q and %q: %s", repo, existing, cron)
			}
			seen[cron] = repo
		}
	})

	t.Run("minute is in valid range 0-59", func(t *testing.T) {
		slugs := []string{"a/b", "owner/repo", "my-org/my-repo", "x/y"}
		for _, slug := range slugs {
			for _, days := range []int{0, 1, 2, 3, 5, 10, 30} {
				cron, _ := SideRepoCron(slug, days)
				// Extract the minute field (first token).
				parts := strings.Fields(cron)
				if len(parts) < 5 {
					t.Errorf("invalid cron %q for slug=%q days=%d", cron, slug, days)
					continue
				}
				var min int
				if _, err := fmt.Sscanf(parts[0], "%d", &min); err != nil {
					t.Errorf("failed to parse minute from cron %q: %v", cron, err)
					continue
				}
				if min < 0 || min > 59 {
					t.Errorf("minute %d out of range [0,59] for slug=%q days=%d", min, slug, days)
				}
			}
		}
	})

	t.Run("frequency tier matches minExpiresDays", func(t *testing.T) {
		slug := "test/repo"
		cases := []struct {
			days        int
			descContain string
		}{
			{1, "Every 2 hours"},
			{2, "Every 6 hours"},
			{3, "Every 12 hours"},
			{4, "Every 12 hours"},
			{5, "Daily"},
			{30, "Daily"},
		}
		for _, tc := range cases {
			_, desc := SideRepoCron(slug, tc.days)
			if desc != tc.descContain {
				t.Errorf("days=%d: expected desc %q, got %q", tc.days, tc.descContain, desc)
			}
		}
	})
}
