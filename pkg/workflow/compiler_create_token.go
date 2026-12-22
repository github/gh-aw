package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/goccy/go-yaml/ast"
)

type tokenPosition struct {
	fragment, offset int
}

type tokenMint struct {
	tokenPosition
	reserved     bool
	federatedRef string
}

type tokenField struct {
	tokenPosition
	fallback, minted string
}

type tokenFields []tokenField

func (fields *tokenFields) add(offset int, fallback, minted string) {
	if fields != nil {
		*fields = append(*fields, tokenField{tokenPosition{offset: offset}, fallback, minted})
	}
}

const mintedToken = "${{ steps.create-token.outputs.token }}"

// Legacy producers supply both multi-step blocks and individual lines. Inspect
// only candidate action steps as they enter the job, never the assembled job.
func acceptedTokenMints(steps []string, at int) ([]tokenMint, error) {
	if !slices.ContainsFunc(steps, func(s string) bool {
		return strings.Contains(s, "actions/create-github-app-token@")
	}) {
		return nil, nil
	}
	var mints []tokenMint
	var step strings.Builder
	var start tokenPosition
	accept := func() error {
		if !strings.Contains(step.String(), "actions/create-github-app-token@") {
			return nil
		}
		// Inspect syntax only: aliases may refer to earlier steps outside this block.
		sequence, err := parseLegacyStepSequence([]string{step.String()})
		if err != nil || sequence == nil {
			return err
		}
		for _, node := range sequence.Values {
			uses, ok := mintField(node, "uses").(*ast.StringNode)
			if !ok || !strings.HasPrefix(uses.Value, appTokenAction+"@") {
				continue
			}
			id, _ := mintField(node, "id").(*ast.StringNode)
			mint := tokenMint{tokenPosition: start, reserved: id != nil && id.Value == "create-token"}
			with := mintField(node, "with")
			if mintField(with, "client-id") != nil && mintField(with, "private-key") == nil && mintField(with, "skip-token-revoke") != nil {
				mint.federatedRef = uses.Value
			}
			if mint.reserved || mint.federatedRef != "" {
				mints = append(mints, mint)
			}
		}
		return nil
	}
	for i, fragment := range steps {
		offset := 0
		for line := range strings.SplitAfterSeq(fragment, "\n") {
			if strings.HasPrefix(line, "      - ") {
				if err := accept(); err != nil {
					return nil, err
				}
				step.Reset()
				start = tokenPosition{at + i, offset}
			}
			step.WriteString(line)
			offset += len(line)
		}
	}
	err := accept()
	return mints, err
}

// Only accepted mints survive dry-run replacement. Resolve producer-owned
// fields once late hooks and typed contributions have their final positions.
func (jm *JobManager) wireCreateTokenJobs(data *WorkflowData, generatedMintPins ...string) error {
	if privateKeyAppTokenPinErr != nil {
		return privateKeyAppTokenPinErr
	}
	var federatedRefs []string
	for _, pin := range append(generatedMintPins, getActionPin(appTokenAction)) {
		ref, _, _ := strings.Cut(pin, " ")
		federatedRefs = append(federatedRefs, ref)
	}
	for _, job := range jm.ordered {
		first := tokenPosition{fragment: len(job.Steps)}
		for _, mint := range job.tokenMints {
			if mint.federatedRef != "" && slices.Contains(federatedRefs, mint.federatedRef) {
				if err := validateFederatedAppTokenMint(job, data); err != nil {
					return err
				}
				if !allowsFederatedAppTokenOIDC(job, data) {
					return fmt.Errorf("github-app.workload-federation requires id-token: write in job %q; remove conflicting permission restrictions", job.Name)
				}
				if job.Permissions == nil && data != nil && data.Permissions != nil {
					job.Permissions = data.Permissions.Clone()
				}
				job.ensurePermissions().Set(PermissionIdToken, PermissionWrite)
			}
			if mint.reserved && mint.before(first) {
				first = mint.tokenPosition
			}
		}
		if first.fragment == len(job.Steps) {
			continue
		}
		if shouldGrantCreateTokenOIDC(job, data) {
			if level, exists := job.Permissions.Get(PermissionIdToken); !exists || level != PermissionWrite {
				job.ensurePermissions().Set(PermissionIdToken, PermissionWrite)
			}
		}
		// Fill from the end so earlier offsets remain valid.
		for _, field := range slices.Backward(job.tokenFields) {
			if !first.before(field.tokenPosition) {
				continue
			}
			if field.fragment < 0 || field.fragment >= len(job.Steps) {
				return fmt.Errorf("compiler bug: job %q has %d fragments, missing token fragment %d at offset %d; please report this issue", job.Name, len(job.Steps), field.fragment, field.offset)
			}
			block := job.Steps[field.fragment]
			if field.offset < 0 || field.offset > len(block) || !strings.HasPrefix(block[field.offset:], field.fallback) {
				return fmt.Errorf("compiler bug: job %q expected default token field %q in fragment %d at offset %d; please report this issue", job.Name, field.fallback, field.fragment, field.offset)
			}
			job.Steps[field.fragment] = block[:field.offset] + field.minted + block[field.offset+len(field.fallback):]
		}
		job.tokenFields = nil
	}
	return nil
}

func (p tokenPosition) before(other tokenPosition) bool {
	return p.fragment < other.fragment || p.fragment == other.fragment && p.offset < other.offset
}

func mintField(node ast.Node, key string) ast.Node {
	if anchor, ok := node.(*ast.AnchorNode); ok {
		node = anchor.Value
	}
	if mapping, ok := node.(*ast.MappingNode); ok {
		for _, field := range mapping.Values {
			if field.Key.GetToken().Value == key {
				if anchor, ok := field.Value.(*ast.AnchorNode); ok {
					return anchor.Value
				}
				return field.Value
			}
		}
	}
	return nil
}

func shouldGrantCreateTokenOIDC(job *Job, data *WorkflowData) bool {
	return allowsAppTokenOIDC(job, data, true)
}

func allowsFederatedAppTokenOIDC(job *Job, data *WorkflowData) bool {
	if job == nil {
		return false
	}
	authoredPermissions := job.AuthoredPermissions
	if authoredPermissions == nil {
		authoredPermissions = job.Permissions
	}
	if authoredPermissions != nil && authoredPermissions.Shorthand == "read-all" {
		return false
	}
	if level, exists := authoredPermissions.GetExplicit(PermissionIdToken); exists && level != PermissionWrite {
		return false
	}
	if data != nil && data.Permissions != nil {
		if data.Permissions.Shorthand == "read-all" {
			return false
		}
		if level, exists := data.Permissions.GetExplicit(PermissionIdToken); exists && level != PermissionWrite {
			return false
		}
	}
	return allowsAppTokenOIDC(job, data, true)
}

func validateFederatedAppTokenMint(job *Job, data *WorkflowData) error {
	if job == nil || job.Name != string(constants.AgentJobName) || data == nil {
		return nil
	}
	firewallConfig := getFirewallConfig(data)
	if !workflowFirewallEnabled(data) || !awfSupportsExcludeEnv(firewallConfig) {
		return fmt.Errorf(
			"github-app.workload-federation in the agent job requires an enabled AWF sandbox at version %s or newer to keep Actions OIDC credentials out of the agent; enable sandbox.agent and update sandbox.agent.version",
			constants.AWFExcludeEnvMinVersion,
		)
	}
	return nil
}

func allowsAppTokenOIDC(job *Job, data *WorkflowData, checkSafeOutputs bool) bool {
	if job == nil {
		return false
	}
	if level, exists := job.Permissions.Get(PermissionIdToken); exists && level == PermissionNone {
		return false
	}
	if data == nil {
		return true
	}
	if checkSafeOutputs && data.SafeOutputs != nil && data.SafeOutputs.IDToken != nil && *data.SafeOutputs.IDToken == string(PermissionNone) {
		return false
	}
	if level, exists := data.Permissions.Get(PermissionIdToken); exists && level == PermissionNone {
		return false
	}
	return true
}
