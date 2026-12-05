package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

const (
	testedCandidateJobName = "tested_candidate"
	testedTransportDir     = "${{ runner.temp }}/gh-aw-tested-transport"
	testedAgentOutput      = testedTransportDir + "/agent_output.json"
	testedEvidence         = "${{ needs." + testedCandidateJobName + ".outputs.evidence }}"
)

func testedCandidatePolicy(data *WorkflowData) *TestedCandidateConfig {
	if data == nil || data.SafeOutputs == nil || data.SafeOutputs.CreatePullRequests == nil {
		return nil
	}
	return data.SafeOutputs.CreatePullRequests.TestedCandidate
}

func testedCandidateSetupSteps(setupRef string) []string {
	return []string{
		"      - name: Install trusted tested-candidate runtime\n",
		"        uses: " + setupRef + "\n",
		"        with:\n",
		"          destination: " + SetupActionDestination + "\n",
	}
}

// GitHub creates PRs by head name, not by SHA. Check the provider's rules for
// exactly that name, with a separately scoped reader, before consuming artifacts.
func testedHeadProtectionStep(preserveBranch bool) []string {
	head := "            const head = `gh-aw-tested-${process.env.GITHUB_RUN_ID}`;\n"
	if preserveBranch {
		head = "            const evidence = JSON.parse(process.env.GH_AW_TESTED_CANDIDATE_EVIDENCE);\n" +
			"            const { validateTestProposal } = require('" + SetupActionDestination + "/tested_candidate_proposal.cjs');\n" +
			"            const head = validateTestProposal({ branch: evidence.branch }, process.env).branch;\n"
	}
	return []string{
		"      - name: Verify tested head protection\n",
		"        id: tested_head_protection\n",
		"        uses: " + getActionPin("actions/github-script") + "\n",
		"        env:\n",
		"          GH_AW_TESTED_CANDIDATE_EVIDENCE: " + testedEvidence + "\n",
		"        with:\n",
		"          github-token: ${{ secrets.GH_AW_TESTED_RULES_READER || github.token }}\n",
		"          script: |\n",
		head,
		"            await require('" + SetupActionDestination + "/push_signed_commits.cjs').assertTestedHeadProtection(github, { owner: context.repo.owner, repo: context.repo.repo }, head);\n",
		"            core.setOutput('head', head);\n",
	}
}

// Both consumers use precisely one transport, not the merged agent + fallback
// download used by best-effort handlers. Never extract agent files over scripts.
func testedCandidateDownloadSteps() []string {
	return buildArtifactDownloadSteps(ArtifactDownloadConfig{
		StepName:        "Download tested-candidate transport",
		ArtifactName:    constants.AgentArtifactName.String(),
		DownloadPath:    testedTransportDir,
		ContinueOnError: new(false),
	}, getActionPin)
}

func testedCandidateCheckoutSteps() []string {
	return []string{
		"      - name: Check out trusted base commit\n",
		"        uses: " + getActionPin("actions/checkout") + "\n",
		"        with:\n",
		"          ref: ${{ github.sha }}\n",
		"          fetch-depth: 0\n",
		"          persist-credentials: false\n",
	}
}

// No local/script/tag fallback: otherwise the two jobs could execute different
// releases, or a development setup action from the workspace.
func (c *Compiler) testedCandidateSetupRef(data *WorkflowData) (string, error) {
	ref, _, _ := strings.Cut(c.resolveActionReference("./actions/setup", data), " # ")
	repo, _, _ := strings.Cut(ref, "@")
	if (repo != GitHubOrgRepo+"/actions/setup" && repo != GitHubActionsOrgRepo+"/setup") || !plainActionPinReference.MatchString(ref) {
		return "", errors.New("tested-candidate requires an immutable SHA-pinned github/gh-aw or github/gh-aw-actions setup action; compile in release/action mode with a resolvable release or explicit setup SHA")
	}
	return ref, nil
}

func (c *Compiler) buildTestedCandidateJob(data *WorkflowData, agentJob string) (*Job, error) {
	ref, err := c.testedCandidateSetupRef(data)
	if err != nil {
		return nil, err
	}
	policy, err := json.Marshal(testedCandidatePolicy(data))
	if err != nil {
		return nil, fmt.Errorf("serialize tested-candidate policy: %w", err)
	}
	steps := testedCandidateCheckoutSteps()
	steps = append(steps, testedCandidateSetupSteps(ref)...)
	steps = append(steps, testedCandidateDownloadSteps()...)
	steps = append(steps,
		"      - name: Test candidate offline\n",
		"        id: test\n",
		"        env:\n",
		fmt.Sprintf("          GH_AW_TEST_POLICY: %q\n", policy),
		"          GH_AW_AGENT_OUTPUT: "+testedAgentOutput+"\n",
		"          GH_AW_TEST_ARTIFACT_DIR: "+testedTransportDir+"\n",
		"        run: node \""+SetupActionDestinationShell+"/tested_candidate_supervisor.cjs\"\n",
	)
	return &Job{
		Name:           testedCandidateJobName,
		RunsOn:         "runs-on: ubuntu-latest",
		Permissions:    NewPermissionsContentsRead().RenderToYAML(),
		Needs:          []string{agentJob},
		If:             "(github.event_name == 'push' || github.event_name == 'workflow_dispatch') && startsWith(github.ref, 'refs/heads/')",
		TimeoutMinutes: 20,
		Steps:          steps,
		Outputs:        map[string]string{"evidence": "${{ steps.test.outputs.evidence }}"},
	}, nil
}
