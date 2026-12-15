//go:build !js && !wasm

package workqueue

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var (
	policyPartPattern  = regexp.MustCompile(`^GH_AW_WORK_QUEUE_POLICY_[0-9]+$`)
	policyCountPattern = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// ReadPolicyConfig returns the protected policy JSON of env: GH_AW_WORK_QUEUE_POLICY,
// or its GH_AW_WORK_QUEUE_POLICY_PARTS chunks; "" when neither is set.
func ReadPolicyConfig(env map[string]string) (string, error) {
	raw, hasRaw := env["GH_AW_WORK_QUEUE_POLICY"]
	count, hasCount := env["GH_AW_WORK_QUEUE_POLICY_PARTS"]
	parts := 0
	for name := range env {
		if policyPartPattern.MatchString(name) {
			parts++
		}
	}
	if !hasCount {
		if parts > 0 {
			return "", errors.New("work-queue: Policy chunks require GH_AW_WORK_QUEUE_POLICY_PARTS")
		}
		if !hasRaw {
			return "", nil
		}
		if raw == "" {
			return "", errors.New("work-queue: protected Policy configuration must be a nonempty JSON string")
		}
		return raw, nil
	}
	if hasRaw {
		return "", errors.New("work-queue: conflicting complete and chunked Policy configuration")
	}
	total, err := strconv.Atoi(count)
	if !policyCountPattern.MatchString(count) || err != nil || total > 256 {
		return "", errors.New("work-queue: GH_AW_WORK_QUEUE_POLICY_PARTS must be an integer from 1 to 256")
	}
	if parts != total {
		return "", errors.New("work-queue: missing or extra protected Policy chunks")
	}
	var joined strings.Builder
	for index := range total {
		part := env["GH_AW_WORK_QUEUE_POLICY_"+strconv.Itoa(index)]
		if part == "" {
			return "", errors.New("work-queue: missing or invalid protected Policy chunk " + strconv.Itoa(index))
		}
		joined.WriteString(part)
	}
	return joined.String(), nil
}

// ReadPolicyEnv reads and validates the compiled policy of env; nil when absent.
func ReadPolicyEnv(env map[string]string) (*PolicyEnv, error) {
	raw, err := ReadPolicyConfig(env)
	if err != nil || raw == "" {
		return nil, err
	}
	if _, err := decodeStrict([]byte(raw)); err != nil {
		return nil, err
	}
	policy, err := ParsePolicyEnv([]byte(raw))
	if err != nil {
		code, message, ok := strings.Cut(err.Error(), ": ")
		if ok && (code == "policy_invalid" || code == "unsupported_protocol") {
			return nil, &ProtocolError{Code: code, Message: message}
		}
		return nil, &ProtocolError{Code: "policy_invalid", Message: err.Error()}
	}
	return &policy, nil
}

// PoolEnvOf returns the configured pool of policy.
func PoolEnvOf(policy *PolicyEnv, name string) (PoolEnv, error) {
	if policy != nil {
		if pool, ok := policy.Pools[name]; ok {
			return pool, nil
		}
	}
	return PoolEnv{}, queueError("pool_invalid", "pool %s is not configured", name)
}

// PolicyAllowsWorker reports whether policy still routes pool to worker id.
func PolicyAllowsWorker(policy *PolicyEnv, pool, id string) bool {
	if policy == nil {
		return false
	}
	if _, ok := policy.Pools[pool]; !ok {
		return false
	}
	for _, worker := range policy.Workers {
		if worker == id {
			return true
		}
	}
	return false
}

// Actor builds the publishing actor of role from the job's own context. No API
// call proves it: write access to the queue branch is the only authority.
func (r *Runtime) Actor(role string) (Actor, error) {
	repository, err := r.FullRepository()
	if err != nil {
		return Actor{}, err
	}
	actor := Actor{Role: role, Repository: repository}
	prefix := repository + "/"
	if ref := r.Getenv("GITHUB_WORKFLOW_REF"); len(ref) >= len(prefix) && strings.EqualFold(ref[:len(prefix)], prefix) {
		actor.Workflow, _, _ = strings.Cut(ref[len(prefix):], "@")
	}
	if runID := r.RunID(); runID != "" {
		actor.RunID = runID
		actor.RunAttempt = r.RunAttempt()
	}
	return actor, ValidateActor(actor)
}
