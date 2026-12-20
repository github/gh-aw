//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

var (
	policyPartPattern = regexp.MustCompile(`^GH_AW_WORK_QUEUE_POLICY_[0-9]+$`)
)

// readPolicyConfig returns the protected policy JSON of env: GH_AW_WORK_QUEUE_POLICY,
// or its GH_AW_WORK_QUEUE_POLICY_PARTS chunks; "" when neither is set.
func readPolicyConfig(env map[string]string) (string, error) {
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
			return "", protocol.PlainError("work-queue: Policy chunks require GH_AW_WORK_QUEUE_POLICY_PARTS")
		}
		if !hasRaw {
			return "", nil
		}
		if raw == "" {
			return "", protocol.PlainError("work-queue: protected Policy configuration must be a nonempty JSON string")
		}
		return raw, nil
	}
	if hasRaw {
		return "", protocol.PlainError("work-queue: conflicting complete and chunked Policy configuration")
	}
	total, err := strconv.Atoi(count)
	if !protocol.DecimalPattern.MatchString(count) || err != nil || total > 256 {
		return "", protocol.PlainError("work-queue: GH_AW_WORK_QUEUE_POLICY_PARTS must be an integer from 1 to 256")
	}
	if parts != total {
		return "", protocol.PlainError("work-queue: missing or extra protected Policy chunks")
	}
	var joined strings.Builder
	for index := range total {
		part := env["GH_AW_WORK_QUEUE_POLICY_"+strconv.Itoa(index)]
		if part == "" {
			return "", protocol.PlainError("work-queue: missing or invalid protected Policy chunk " + strconv.Itoa(index))
		}
		joined.WriteString(part)
	}
	return joined.String(), nil
}

// readPolicyEnv reads and validates the compiled policy of env; nil when absent.
func readPolicyEnv(env map[string]string) (*PolicyEnv, error) {
	raw, err := readPolicyConfig(env)
	if err != nil || raw == "" {
		return nil, err
	}
	if err := validatePolicyEnvJSON([]byte(raw)); err != nil {
		return nil, err
	}
	policy, err := ParsePolicyEnv([]byte(raw))
	if err != nil {
		code, message, ok := strings.Cut(err.Error(), ": ")
		if ok && (code == "policy_invalid" || code == "unsupported_protocol") {
			return nil, &protocol.ProtocolError{Code: code, Message: message}
		}
		return nil, &protocol.ProtocolError{Code: "policy_invalid", Message: err.Error()}
	}
	return &policy, nil
}

// policySafeInteger reports a JSON number that is a JavaScript safe integer.
func policySafeInteger(value any) (float64, bool) {
	number, isNumber := value.(json.Number)
	if !isNumber {
		return 0, false
	}
	parsed, err := strconv.ParseFloat(string(number), 64)
	return parsed, err == nil && parsed == math.Trunc(parsed) && math.Abs(parsed) <= float64(protocol.MaxSafeInteger)
}

func policyInteger(value any, minimum, maximum float64, name string) error {
	if number, ok := policySafeInteger(value); !ok || number < minimum || number > maximum {
		return protocol.QueueError("policy_invalid", "%s must be an integer in %v..%v", name, minimum, maximum)
	}
	return nil
}

// policyIdentity is the codec's identity check with a byte bound.
func policyIdentity(value any, name string, maxBytes int) (string, error) {
	text, isString := value.(string)
	if !isString {
		return "", protocol.QueueError("invalid_unicode", "strings must contain valid Unicode scalar values")
	}
	if text == "" || len(text) > maxBytes || strings.ContainsFunc(text, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", protocol.QueueError("ledger_invalid", "invalid %s", name)
	}
	return text, nil
}

// validatePolicyEnvJSON validates the compiled v6 policy environment; checks run
// in a fixed order, so the first failing check determines the error.
func validatePolicyEnvJSON(raw []byte) error {
	value, err := protocol.DecodeStrict(raw)
	if err != nil {
		return err
	}
	policy, isObject := value.(map[string]any)
	if !isObject {
		return protocol.QueueError("policy_invalid", "work queue policy must be an object")
	}
	if version, isNumber := protocol.MemberInt(policy, "version"); !isNumber || version != PolicyEnvVersion {
		return protocol.QueueError("unsupported_protocol", "work queue policy environment v6 required")
	}
	if _, err := protocol.Closed(policy, []string{"version", "pending_limit", "issues", "effect_scope", "workers", "pools"}, []string{"prune_claim_branches"}, "work queue policy", "policy_invalid"); err != nil {
		return err
	}
	if err := policyInteger(policy["pending_limit"], 1, protocol.MaxPendingWork, "pending_limit"); err != nil {
		return err
	}
	if prune, present := policy["prune_claim_branches"]; present {
		if _, isBool := prune.(bool); !isBool {
			return protocol.QueueError("policy_invalid", "prune_claim_branches must be a boolean")
		}
	}
	if policy["issues"] != false {
		issues, err := protocol.Closed(policy["issues"], []string{"label", "title_prefix"}, []string{"orphaned_after_days"}, "work queue issues", "policy_invalid")
		if err != nil {
			return err
		}
		if _, err := policyIdentity(issues["label"], "Issue label", 64); err != nil {
			return err
		}
		if _, err := policyIdentity(issues["title_prefix"], "Issue title prefix", 128); err != nil {
			return err
		}
		if days, present := issues["orphaned_after_days"]; present {
			if err := policyInteger(days, 1, 3650, "orphaned_after_days"); err != nil {
				return err
			}
		}
	}
	scope, err := policyIdentity(policy["effect_scope"], "effect scope", 256)
	if err != nil {
		return err
	}
	if !protocol.RepositoryPattern.MatchString(scope) {
		return protocol.QueueError("policy_invalid", "effect_scope must be owner/name")
	}
	workers, isArray := policy["workers"].([]any)
	if !isArray || len(workers) == 0 || len(workers) > 256 {
		return protocol.QueueError("policy_invalid", "policy must approve 1..256 workers")
	}
	for index, value := range workers {
		worker, err := policyIdentity(value, "worker", 256)
		if err != nil {
			return err
		}
		if !workerIDPattern.MatchString(worker) || strings.Contains(worker, "..") {
			return protocol.QueueError("policy_invalid", "invalid worker %s", worker)
		}
		if _, err := policyIdentity(workerWorkflow(worker), "worker workflow", 256); err != nil {
			return err
		}
		if previous, _ := workers[max(0, index-1)].(string); index > 0 && previous >= worker {
			return protocol.QueueError("policy_invalid", "workers must be sorted and unique")
		}
	}
	pools, isObject := policy["pools"].(map[string]any)
	if !isObject {
		return protocol.QueueError("policy_invalid", "pools must be an object")
	}
	if len(pools) == 0 || len(pools) > 64 {
		return protocol.QueueError("policy_invalid", "policy must define 1..64 pools")
	}
	for _, name := range jsPropertyOrder(jsonObjectKeys(raw, "pools")) {
		if _, err := policyIdentity(name, "pool", 256); err != nil {
			return err
		}
		pool, err := protocol.Closed(pools[name], []string{"concurrency", "max_attempts"}, []string{"mode", "deadline"}, "pool "+name, "policy_invalid")
		if err != nil {
			return err
		}
		if mode, present := pool["mode"]; present && mode != ModeProject {
			return protocol.QueueError("policy_invalid", "%s.mode must be project when set", name)
		}
		if err := policyInteger(pool["concurrency"], 1, 4096, name+".concurrency"); err != nil {
			return err
		}
		if err := policyInteger(pool["max_attempts"], 1, 16, name+".max_attempts"); err != nil {
			return err
		}
		if deadline, present := pool["deadline"]; present {
			if err := policyInteger(deadline, 1, protocol.DeadlineMinutesMax, name+".deadline"); err != nil {
				return err
			}
		}
	}
	return nil
}

// contextRepository is @actions/github Context.repo: GITHUB_REPOSITORY, else
// the event payload's repository.
func (r *runtime) contextRepository() (string, string, error) {
	if repository := r.Getenv("GITHUB_REPOSITORY"); repository != "" {
		parts := strings.Split(repository, "/")
		owner, name := parts[0], ""
		if len(parts) > 1 {
			name = parts[1]
		}
		return owner, name, nil
	}
	if event, err := r.Event(); err == nil {
		if repository, ok := event["repository"].(map[string]any); ok {
			owner, _ := repository["owner"].(map[string]any)
			login, _ := owner["login"].(string)
			name, _ := repository["name"].(string)
			return login, name, nil
		}
	}
	return "", "", protocol.PlainError("context.repo requires a GITHUB_REPOSITORY environment variable like 'owner/repo'")
}

// Actor builds the publishing actor of role from the job's own context
// (the GITHUB_* run environment). No API
// call proves it: write access to the queue branch is the only authority.
func (r *runtime) Actor(role string) (protocol.Actor, error) {
	owner, name, err := r.contextRepository()
	if err != nil {
		return protocol.Actor{}, err
	}
	if owner == "" || name == "" {
		return protocol.Actor{}, protocol.QueueError("request_invalid", "actor requires the repository context")
	}
	repository := owner + "/" + name
	actor := map[string]any{"role": role, "repository": repository}
	prefix := repository + "/"
	if ref, present := r.LookupEnv("GITHUB_WORKFLOW_REF"); present && len(ref) >= len(prefix) && strings.EqualFold(ref[:len(prefix)], prefix) {
		actor["workflow"], _, _ = strings.Cut(ref[len(prefix):], "@")
	}
	runID, err := r.RunID()
	if err != nil {
		return protocol.Actor{}, err
	}
	attempt, err := r.RunAttempt()
	if err != nil {
		return protocol.Actor{}, err
	}
	actor["run_id"] = runID
	actor["run_attempt"] = json.Number(strconv.Itoa(attempt))
	value, err := protocol.GenericValue(actor)
	if err != nil {
		return protocol.Actor{}, err
	}
	if _, _, err := protocol.ValidateActorValue(value); err != nil {
		return protocol.Actor{}, err
	}
	var result protocol.Actor
	if err := protocol.DecodeInto(value, &result); err != nil {
		return protocol.Actor{}, err
	}
	return result, nil
}

// jsPropertyOrder orders object keys as JavaScript enumerates them: array
// indices ascending, then the other keys in source order.
func jsPropertyOrder(keys []string) []string {
	var indices, names []string
	for _, key := range keys {
		if number, err := strconv.ParseUint(key, 10, 32); err == nil && number < 1<<32-1 && strconv.FormatUint(number, 10) == key {
			indices = append(indices, key)
		} else {
			names = append(names, key)
		}
	}
	slices.SortStableFunc(indices, func(a, b string) int {
		return cmp.Compare(arrayIndexValue(a), arrayIndexValue(b))
	})
	return append(indices, names...)
}

// arrayIndexValue is the numeric value of a key that jsPropertyOrder
// accepted as an array index; any other key orders as 0.
func arrayIndexValue(key string) uint64 {
	value, err := strconv.ParseUint(key, 10, 32)
	if err != nil {
		return 0
	}
	return value
}

// jsonObjectKeys returns the source key order of the object at path in data.
func jsonObjectKeys(data []byte, path ...any) []string {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	keys, _ := walkJSONKeys(decoder, path)
	return keys
}

func walkJSONKeys(decoder *json.Decoder, path []any) ([]string, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return nil, nil
	}
	var keys []string
	for index := 0; decoder.More(); index++ {
		var match bool
		if delimiter == '{' {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyToken.(string)
			keys = append(keys, key)
			match = len(path) > 0 && path[0] == key
		} else {
			match = len(path) > 0 && path[0] == index
		}
		if match {
			return walkJSONKeys(decoder, path[1:])
		}
		var skip json.RawMessage
		if err := decoder.Decode(&skip); err != nil {
			return nil, err
		}
	}
	if len(path) > 0 {
		return nil, io.EOF
	}
	return keys, nil
}
