//go:build !js && !wasm

package workqueue

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// defaultEffectsPath is the effects file the finish step folds into Completions.
const defaultEffectsPath = "/tmp/gh-aw/work-queue.effects.jsonl"

// internalEffectKinds are staged Git objects: not visible effects (their ref update is).
var internalEffectKinds = []string{"git_blob", "git_tree", "git_commit"}

// effectsFilePath is GH_AW_WORK_QUEUE_EFFECTS or the default.
func effectsFilePath(env map[string]string) string {
	if path := env["GH_AW_WORK_QUEUE_EFFECTS"]; path != "" {
		return path
	}
	return defaultEffectsPath
}

// effectLine is the effects-file record of one succeeded visible effect:
// {claim_handle, kind: <safe-output type>, resource: {repository, number?, id?, claim_ref?, claim_ref_prefix?, commit?, status?}}.
func effectLine(effect object) (object, error) {
	resource := object{"repository": effect["repository"]}
	if number, ok := protocol.MemberInt(effect, "number"); ok && number != 0 {
		resource["number"] = effect["number"]
	}
	if id := protocol.ScalarText(effect["id"]); id != "" && id != "0" {
		resource["id"] = id
	}
	fields := []string{"commit", "status"}
	if effect["kind"] == "git_ref" {
		fields = []string{"claim_ref", "claim_ref_prefix", "commit", "status"}
	}
	for _, field := range fields {
		if protocol.MemberString(effect, field) != "" {
			resource[field] = effect[field]
		}
	}
	kind := effect["kind"]
	if effect["output_type"] != nil {
		kind = effect["output_type"]
	}
	// An absent member is not JSON data: canonical encoding rejects it.
	if !protocol.Has(effect, "claim_handle") || (!protocol.Has(effect, "kind") && effect["output_type"] == nil) {
		return nil, protocol.QueueError("codec_invalid", "expected JSON data")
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
		record, err := effectLine(effect)
		if err != nil {
			return nil, err
		}
		line, err := protocol.CanonicalValue(record)
		if err != nil {
			return nil, err
		}
		lines = append(lines, string(line)+"\n")
	}
	return lines, nil
}

// appendClaimEffects appends a Claim's succeeded effects to the effects file and
// returns the number of lines written.
func appendClaimEffects(effects []object, filename string) (int, error) {
	lines, err := effectLines(effects)
	if err != nil || len(lines) == 0 {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(filename), constants.DirPermUmask); err != nil {
		return 0, err
	}
	file, err := os.OpenFile(filename, os.O_WRONLY|os.O_APPEND|os.O_CREATE, constants.FilePermUmask)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	if _, err := file.WriteString(strings.Join(lines, "")); err != nil {
		return 0, err
	}
	return len(lines), file.Close()
}
