package actionrefs

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
)

var pinsLog = logger.New("workflow:action_pins")

var plainActionPinReference = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._/-]+@[a-fA-F0-9]{40}$`)

// Keep exact mappings distinct from ordinary uses of the same target until prefix rewriting finishes.
const ExactPinMappingMarker = "__gh_aw_exact_pin__"

func BundledPin(repo string) string {
	pins := actionpins.GetActionPinsByRepo(repo)
	if len(pins) == 0 {
		pinsLog.Printf("No embedded pins found for repo: %s", repo)
		return ""
	}
	pin := pins[0] //nolint:uncheckedsliceindex // The empty case returns above.
	return actionpins.FormatPinnedActionReference(repo, pin.SHA, pin.Version)
}

// PinValidator records invalid pins while jobs are built so that
// resolver fallback behavior cannot hide validation errors at the YAML boundary.
type PinValidator struct {
	Resolver actionpins.SHAResolver
	Err      error
}

func (v *PinValidator) ResolveSHA(ctx context.Context, repo, version string) (string, error) {
	sha, err := v.Resolver.ResolveSHA(ctx, repo, version)
	if err == nil {
		v.Validate(repo, sha)
		if v.Err != nil {
			return "", v.Err
		}
	}
	return sha, err
}

func (v *PinValidator) Validate(repo, sha string) {
	if v.Err == nil {
		if validationErr := ValidateYAMLActionPin(sha); validationErr != nil {
			v.Err = fmt.Errorf("maintenance action %s: %w", repo, validationErr)
		}
	}
}

func ValidateYAMLActionPin(actionPin string) error {
	if strings.IndexFunc(actionPin, func(r rune) bool {
		return (unicode.IsControl(r) && r != '\t') || r == '\u2028' || r == '\u2029'
	}) >= 0 {
		return errors.New("invalid action pin: unsupported control character or line separator")
	}
	if strings.Contains(actionPin, "${{") {
		return errors.New("invalid action pin: GitHub Actions expressions are not allowed")
	}
	return nil
}

func ClearExactPinMarker(fields map[string]any) bool {
	exact := false
	for _, key := range []string{"name", "uses"} {
		value, _ := fields[key].(string)
		if strings.Contains(value, ExactPinMappingMarker) {
			exact = true
			value = strings.Replace(value, " "+ExactPinMappingMarker, "", 1)
			value = strings.Replace(value, ExactPinMappingMarker, "", 1)
			if key == "uses" {
				value = strings.TrimSuffix(value, " #")
			}
			fields[key] = value
		}
	}
	return exact
}

func MapStepPin(fields map[string]any, ctx *actionpins.PinContext) error {
	if len(ctx.Mappings) == 0 && len(ctx.PrefixMappings) == 0 {
		return nil
	}
	if ClearExactPinMarker(fields) {
		return nil
	}
	uses, _ := fields["uses"].(string)
	ref, comment, found := strings.Cut(uses, " #")
	if !plainActionPinReference.MatchString(ref) {
		return nil
	}
	if found {
		comment = " #" + comment
	}
	ref, comment, err := resolveStepPin(ref, comment, ctx)
	if err != nil {
		return err
	}
	fields["uses"] = ref + comment
	return nil
}

func resolveStepPin(pin, comment string, ctx *actionpins.PinContext) (string, string, error) {
	reference := pin + comment
	repo, version := RepoAndSourceVersion(reference)
	if _, ok := ctx.Mappings[actionpins.FormatCacheKey(repo, version)]; ok {
		ref, err := actionpins.ResolveActionPin(repo, version, ctx)
		// A canceled lookup can still return a bundled fallback pin.
		if ctxErr := ctxutil.OrBackground(ctx.Ctx).Err(); ctxErr != nil {
			return "", "", ctxErr
		}
		if err != nil || ref == "" {
			if err == nil {
				err = errors.New("mapped target has no resolvable pin")
			}
			return "", "", fmt.Errorf("unable to resolve action pin mapping for %s@%s: %w", repo, version, err)
		}
		var hasComment bool
		reference, comment, hasComment = strings.Cut(ref, " # ")
		if hasComment {
			comment = " # " + comment
		}
	} else {
		reference = actionpins.ApplyResolvedActionPinPrefix(repo, pin, ctx)
	}
	if err := ValidateYAMLActionPin(reference); err != nil {
		return "", "", fmt.Errorf("invalid action pin reference for %s@%s: %w", repo, version, err)
	}
	if err := ValidateYAMLActionPin(comment); err != nil {
		return "", "", fmt.Errorf("invalid action pin comment for %s@%s: %w", repo, version, err)
	}
	return reference, comment, nil
}

func RepoAndSourceVersion(reference string) (string, string) {
	repo, suffix, _ := strings.Cut(reference, "@")
	_, version, _ := strings.Cut(suffix, " # ")
	version = strings.TrimSpace(version)
	if _, sourceVersion, found := strings.Cut(version, " (source "); found && strings.HasSuffix(sourceVersion, ")") {
		version = strings.TrimSuffix(sourceVersion, ")")
	}
	return repo, version
}

// File generators wrap the resolver to report invalid pins before writing.
// On a snapshot miss use the bundle, not a live lookup of a tag or branch.
func CachedPin(repo string, resolver actionpins.SHAResolver) string {
	validator, _ := resolver.(*PinValidator)
	if validator != nil {
		resolver = validator.Resolver
	}
	shared, ok := resolver.(*actioncache.ActionResolver)
	if !ok || shared == nil {
		if resolver == nil {
			return BundledPin(repo)
		}
		if validator != nil {
			resolver = validator
		}
		return actionpins.ResolveLatestActionPin(repo, &actionpins.PinContext{Resolver: resolver})
	}
	ref, err := SnapshotPin(repo, shared)
	if err != nil && validator != nil && validator.Err == nil {
		validator.Err = err
	}
	if ref == "" {
		return BundledPin(repo)
	}
	return ref
}
