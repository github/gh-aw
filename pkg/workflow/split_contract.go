package workflow

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/gitutil"
	"go.yaml.in/yaml/v3"
)

const splitFormatVersion = 1

type SplitLocation struct {
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Ref        string `json:"ref"`
}

func (l SplitLocation) uses() string {
	return l.Repository + "/" + l.Path + "@" + l.Ref
}

var splitUses = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+/\.github/workflows/[a-zA-Z0-9_.-]+\.lock\.yml@[a-zA-Z0-9_./+-]+$`)
var splitDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func (l *SplitLocation) valid() bool {
	return l != nil && splitUses.MatchString(l.uses()) && !strings.Contains(l.uses(), "..") && gitutil.ValidateGitRef(l.Ref) == nil
}

type SplitMetadata struct {
	CompilationMode    string         `json:"compilation_mode"`
	SplitRole          string         `json:"split_role"`
	SplitFormatVersion int            `json:"split_format_version"`
	SplitSignature     string         `json:"split_signature"`
	Source             string         `json:"source,omitempty"`
	SplitCallee        *SplitLocation `json:"split_callee,omitempty"`
	SplitTriggers      map[string]any `json:"split_triggers,omitempty"`
	SplitEvents        []string       `json:"split_events,omitempty"`
	SplitSchedules     []string       `json:"split_schedules,omitempty"`
}

// ReadSplitMetadata reads only header comments, never a lookalike inside a script.
func ReadSplitMetadata(content []byte) (*SplitMetadata, error) {
	var result *SplitMetadata
	for line := range strings.Lines(string(content)) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			break
		}
		payload, ok := strings.CutPrefix(line, "# gh-aw-metadata:")
		if !ok {
			continue
		}
		var m LockMetadata
		if err := json.Unmarshal([]byte(payload), &m); err != nil {
			return nil, err
		}
		if m.SplitMetadata == nil || m.CompilationMode == "" {
			continue
		}
		if result != nil || m.SchemaVersion != LockSchemaV4 || m.CompilationMode != "split" || !splitDigest.MatchString(m.SplitSignature) || m.SplitFormatVersion < 1 {
			return nil, errors.New("invalid split compatibility metadata")
		}
		switch m.SplitRole {
		case "caller":
			if !m.SplitCallee.valid() || m.Source != m.SplitCallee.uses() {
				return nil, errors.New("invalid split callee location")
			}
			if len(m.SplitEvents) == 0 || !slices.IsSorted(m.SplitEvents) {
				return nil, errors.New("missing or unsorted split caller events")
			}
			for i, event := range m.SplitEvents {
				if !splitEventName.MatchString(event) || i > 0 && event == m.SplitEvents[i-1] {
					return nil, errors.New("invalid or duplicate split caller event")
				}
			}
		case "callee":
			if len(m.SplitTriggers) == 0 {
				return nil, errors.New("missing split trigger plan")
			}
		default:
			return nil, errors.New("invalid split role")
		}
		result = m.SplitMetadata
	}
	return result, nil
}

type splitInput struct {
	Type     string `json:"type" yaml:"type"`
	Required bool   `json:"required" yaml:"required"`
	Default  any    `json:"default,omitempty" yaml:"default,omitempty"`
}

type splitSecret struct {
	Required bool `json:"required" yaml:"required"`
}

type splitCall struct {
	Inputs  map[string]splitInput  `json:"inputs" yaml:"inputs"`
	Secrets map[string]splitSecret `json:"secrets" yaml:"secrets,omitempty"`
}

type splitContract struct {
	Call        splitCall         `json:"call"`
	Events      []string          `json:"events"`
	Dispatch    []string          `json:"dispatch"`
	Permissions map[string]string `json:"permissions"`
	Protocol    string            `json:"protocol"`
}

func newSplitContract(call splitCall, events map[string]any, permissions map[string]string) splitContract {
	dispatch, _ := events["workflow_dispatch"].(map[string]any)
	inputs, _ := dispatch["inputs"].(map[string]any)
	return splitContract{Call: call, Events: slices.Sorted(maps.Keys(events)), Dispatch: slices.Sorted(maps.Keys(inputs)), Permissions: permissions, Protocol: splitProtocol}
}

func (c splitContract) signature() (string, error) {
	encoded, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(encoded)), nil
}

func decodeSplitYAML(content []byte, out any) error {
	d := yaml.NewDecoder(bytes.NewReader(content))
	if err := d.Decode(out); err != nil {
		return err
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("expected one workflow document")
	}
	return nil
}

// CompareSplitCaller compares deployment identifiers separately from executable YAML.
func CompareSplitCaller(existing, candidate []byte) string {
	if len(existing) == 0 {
		return "new_split_deployment"
	}
	a, err := ReadSplitMetadata(existing)
	b, otherErr := ReadSplitMetadata(candidate)
	if err != nil || otherErr != nil || a == nil || b == nil || a.SplitRole != "caller" || b.SplitRole != "caller" {
		return "invalid_split_metadata"
	}
	if a.SplitFormatVersion != b.SplitFormatVersion {
		return "split_format_incompatible"
	}
	if a.SplitSignature != b.SplitSignature {
		return "split_signature_changed"
	}
	if *a.SplitCallee != *b.SplitCallee {
		return "split_reference_changed"
	}
	var before, after map[string]any
	if decodeSplitYAML(existing, &before) != nil || decodeSplitYAML(candidate, &after) != nil {
		return "invalid_caller_yaml"
	}
	if !slices.Equal(a.SplitEvents, b.SplitEvents) {
		if reflect.DeepEqual(before["on"], after["on"]) {
			return "invalid_split_metadata"
		}
		return "trigger_configuration_changed"
	}
	if reflect.DeepEqual(before, after) {
		return "compatible"
	}
	return "trigger_compilation_changed"
}
