//go:build !js && !wasm

package workqueue

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// DefaultEffectsPath is the effects file the finish step folds into Completions.
const DefaultEffectsPath = "/tmp/gh-aw/work-queue.effects.jsonl"

// internalEffectKinds are staged Git objects: not visible effects (their ref update is).
var internalEffectKinds = []string{"git_blob", "git_tree", "git_commit"}

// effectsFilePath is GH_AW_WORK_QUEUE_EFFECTS or the default.
func effectsFilePath(env map[string]string) string {
	if path := env["GH_AW_WORK_QUEUE_EFFECTS"]; path != "" {
		return path
	}
	return DefaultEffectsPath
}

// effectNullish reports JavaScript null or undefined.
func effectNullish(record object, key string) bool {
	value, ok := record[key]
	return !ok || value == nil
}

// EffectLine is the effects-file record of one succeeded visible effect:
// {claim_handle, kind: <safe-output type>, resource: {repository, number?, id?, claim_ref?, claim_ref_prefix?, commit?, status?}}.
func EffectLine(effect object) (object, error) {
	resource := object{"repository": nil}
	if !effectNullish(effect, "repository") {
		resource["repository"] = effect["repository"]
	}
	if jsTruthy(effect["number"], true) {
		resource["number"] = effect["number"]
	}
	if jsTruthy(effect["id"], true) {
		resource["id"] = jsString(effect["id"])
	}
	if effect["kind"] == "git_ref" {
		for _, field := range []string{"claim_ref", "claim_ref_prefix"} {
			if jsTruthy(effect[field], true) {
				resource[field] = effect[field]
			}
		}
	}
	for _, field := range []string{"commit", "status"} {
		if jsTruthy(effect[field], true) {
			resource[field] = effect[field]
		}
	}
	kind := effect["kind"]
	if !effectNullish(effect, "output_type") {
		kind = effect["output_type"]
	}
	// An undefined member is not JSON data: canonical encoding rejects it.
	if !has(effect, "claim_handle") || (!has(effect, "kind") && effectNullish(effect, "output_type")) {
		return nil, queueError("codec_invalid", "expected JSON data")
	}
	return object{"claim_handle": effect["claim_handle"], "kind": kind, "resource": resource}, nil
}

// effectLines renders the succeeded visible effects as effects-file lines.
func effectLines(effects []object) ([]string, error) {
	lines := []string{}
	for _, effect := range effects {
		kind, _ := effect["kind"].(string)
		if effect["outcome"] != "succeeded" || slices.Contains(internalEffectKinds, kind) {
			continue
		}
		record, err := EffectLine(effect)
		if err != nil {
			return nil, err
		}
		line, err := CanonicalValue(record)
		if err != nil {
			return nil, err
		}
		lines = append(lines, string(line)+"\n")
	}
	return lines, nil
}

// AppendClaimEffects appends a Claim's succeeded effects to the effects file and
// returns the number of lines written.
func AppendClaimEffects(effects []object, filename string) (int, error) {
	lines, err := effectLines(effects)
	if err != nil || len(lines) == 0 {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0o777); err != nil {
		return 0, err
	}
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o666)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	if _, err := file.WriteString(strings.Join(lines, "")); err != nil {
		return 0, err
	}
	return len(lines), file.Close()
}
