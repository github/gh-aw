// This file contains ARC/DinD path rewriting, chroot patch, and image digest helpers.

package workflow

import (
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
)

var arcDindPathLog = logger.New("workflow:awf_arc_dind")

func rewriteArcDindPath(path string) string {
	return strings.ReplaceAll(path, constants.TmpGhAwDir, awfArcDindRootPathExpr)
}

func rewriteArcDindEngineCommand(command string) string {
	arcDindPathLog.Print("Rewriting engine command for arc-dind topology")
	rewritten := rewriteArcDindPath(command)
	return fmt.Sprintf("if ! _GH_AW_EFFECTIVE_UID=\"$(id -u)\" || [[ ! \"$_GH_AW_EFFECTIVE_UID\" =~ ^[0-9]+$ ]] || (( 10#$_GH_AW_EFFECTIVE_UID == 0 )); then\n  echo \"AWF resolved a root or invalid ARC/DinD agent identity; refusing to run the agent\" >&2\n  exit 1\nfi\nexport HOME=%s\nexport GH_AW_HARNESS_TELEMETRY_DIR=\"%s/sandbox/agent\"\nexport GH_AW_PROMPT=\"%s\"\n%s",
		awfArcDindHomePathExpr, awfArcDindRootPathExpr, rewriteArcDindPath(constants.AwPromptsFile), rewritten)
}

// buildAWFImageTagWithDigests returns an image tag value for AWF's --image-tag flag.
// When known firewall container digests are available, it appends AWF's digest
// metadata format:
//
//	<tag>,squid=sha256:...,agent=sha256:...,api-proxy=sha256:...,cli-proxy=sha256:...
//
// For arc-dind topology, build-tools is also included:
//
//	<tag>,squid=sha256:...,agent=sha256:...,api-proxy=sha256:...,cli-proxy=sha256:...,build-tools=sha256:...
//
// This keeps AWF sidecar configuration aligned with digest-pinned pre-download images.
func buildAWFImageTagWithDigests(imageTag string, workflowData *WorkflowData) string {
	return buildAWFImageTagWithDigestsWithCache(imageTag, workflowData, nil)
}

func buildAWFImageTagWithDigestsWithCache(imageTag string, input engineInput, cache *actioncache.ActionCache) string {
	workflowData := engineSettings(input)
	return awfImageTagWithRoles(imageTag, workflowData, defaultDockerEnclaveImageRolesWithCache(workflowData, cache), cache)
}

func awfImageTagWithRoles(imageTag string, workflowData *EngineRun, roles []string, cache *actioncache.ActionCache) string {
	if imageTag == "" {
		return imageTag
	}

	type digestSpec struct {
		name  string
		image string
	}
	specs := []digestSpec{
		{name: "squid", image: constants.DefaultFirewallRegistry + "/squid:" + imageTag},
		{name: "agent", image: constants.DefaultFirewallRegistry + "/agent:" + imageTag},
		{name: "agent-act", image: constants.DefaultFirewallRegistry + "/agent-act:" + imageTag},
		{name: "api-proxy", image: constants.DefaultFirewallRegistry + "/api-proxy:" + imageTag},
		{name: "cli-proxy", image: constants.DefaultFirewallRegistry + "/cli-proxy:" + imageTag},
	}
	if isArcDindTopology(workflowData) {
		specs = append(specs, digestSpec{name: "build-tools", image: constants.DefaultFirewallRegistry + "/build-tools:" + imageTag})
	}
	for _, role := range roles {
		specs = append(specs, digestSpec{name: role, image: path.Join(constants.DefaultFirewallRegistry, role) + ":" + imageTag})
	}

	parts := []string{imageTag}
	var missing []string
	for _, spec := range specs {
		digest := lookupContainerDigestWithCache(spec.image, cache)
		if digest == "" {
			missing = append(missing, spec.name)
			continue
		}
		parts = append(parts, spec.name+"="+digest)
	}
	if len(missing) > 0 {
		arcDindPathLog.Printf("No cached digest found for images: %s", strings.Join(missing, ", "))
	}

	if len(parts) == 1 {
		return imageTag
	}
	arcDindPathLog.Printf("Built AWF image tag with %d digest(s) for tag %s", len(parts)-1, imageTag)
	return strings.Join(parts, ",")
}

// AWF v0.29.5 public-debug accepts compiler-resolved enclave pins through the
// legacy imageTag metadata, not through container.images enclave overrides.
func defaultDockerEnclaveImageRoles(data *WorkflowData) []string {
	return defaultDockerEnclaveImageRolesWithCache(data, nil)
}

func defaultDockerEnclaveImageRolesWithCache(input engineInput, cache *actioncache.ActionCache) []string {
	data := engineSettings(input)
	if len(getSandboxAgentImagesWithCache(data, cache)) > 0 {
		return nil
	}
	return dockerEnclaveImageRoles(data)
}

func dockerEnclaveImageRoles(data *EngineRun) []string {
	if !enclavesEnabled(data) {
		return nil
	}
	if data.Enclaves().Server() != nil {
		return []string{"enclave-mcp-server"}
	}
	var roles []string
	for _, enclave := range data.Enclaves().Entries {
		if enclave == nil || enclave.Runtime == string(AgentRuntimeCloudHypervisor) {
			continue
		}
		if enclave.Agent != nil {
			roles = append(roles, "enclave-agent")
		}
		if enclave.Script != nil {
			roles = append(roles, "enclave-script")
		}
	}
	if len(roles) > 0 {
		roles = append(roles, "enclave-mcp-server")
	}
	return roles
}

func validateDefaultDockerEnclaveImagePins(data *WorkflowData) error {
	return validateDefaultDockerEnclaveImagePinsWithCache(data, nil)
}

func validateDefaultDockerEnclaveImagePinsWithCache(input engineInput, cache *actioncache.ActionCache) error {
	data := engineSettings(input)
	if !awfVersionAtLeast(getFirewallConfig(data), constants.AWFDockerEnclaveSetupMinVersion) {
		return nil
	}
	roles := defaultDockerEnclaveImageRolesWithCache(data, cache)
	if len(roles) == 0 {
		return nil
	}
	tag := getAWFImageTag(getFirewallConfig(data))
	if strings.EqualFold(tag, "latest") {
		return nil
	}
	// All automatically selected Docker roles must come from the same release.
	roles = append([]string{"squid", "agent", "api-proxy", "cli-proxy"}, roles...)
	for _, role := range roles {
		image := path.Join(constants.DefaultFirewallRegistry, role) + ":" + tag
		digest := lookupContainerDigestWithCache(image, cache)
		if !awfPinnedImagePattern.MatchString(image + "@" + digest) {
			return fmt.Errorf("enclaves requires an immutable same-release pin for %s; update the container pin catalog or configure sandbox.agent.images explicitly", image)
		}
	}
	return nil
}

// lookupContainerDigest resolves a container image digest from embedded container pins.
func lookupContainerDigest(image string, _ *WorkflowData) string {
	return lookupContainerDigestWithCache(image, nil)
}

// lookupContainerDigestWithCache resolves a container image digest from cache first,
// then falls back to embedded container pins.
func lookupContainerDigestWithCache(image string, cache *actioncache.ActionCache) string {
	if pin, ok := lookupContainerPin(image, cache); ok && pin.Digest != "" {
		return pin.Digest
	}
	return ""
}

// buildArcDindChrootConfigPatchBody returns the Node.js command that patches the AWF
// config file with chroot.binariesSourcePath and chroot.identity.*.
//
// Using the repository JavaScript helper avoids a runtime Python dependency and keeps the
// patch logic aligned with the rest of the actions/setup/js helpers.
// The config path under ${RUNNER_TEMP}/gh-aw is updated in place.
func buildArcDindChrootConfigPatchBody() string {
	return fmt.Sprintf(
		`  GH_AW_CHROOT_BINARIES_SOURCE_PATH="%s" GH_AW_CHROOT_IDENTITY_HOME="%s" node "${RUNNER_TEMP}/gh-aw/actions/patch_awf_chroot_config.cjs"`,
		awfArcDindChrootBinariesSourcePath,
		awfArcDindChrootIdentityHome,
	)
}

// buildArcDindChrootConfigPatchBodyBash returns bash commands (using jq) that patch the AWF
// config file with chroot.binariesSourcePath and chroot.identity.*. This is the bash
// equivalent of buildArcDindChrootConfigPatchBody, used for detection runs where Python
// must not be injected.
// The config path under ${RUNNER_TEMP}/gh-aw is updated in place.
func buildArcDindChrootConfigPatchBodyBash() string {
	return fmt.Sprintf(
		`  _GH_AW_CHROOT_JSON=$(jq -c --arg src "%s" --arg user "$(id -un)" --argjson uid "$(id -u)" --argjson gid "$(id -g)" --arg home "%s" '.chroot={"binariesSourcePath":$src,"identity":(if $uid > 0 and $gid > 0 then {"user":$user,"uid":$uid,"gid":$gid,"home":$home} else {"home":$home} end)}' "${RUNNER_TEMP}/gh-aw/awf-config.json") || { echo "chroot config patch failed" >&2; exit 1; }
  printf '%%s\n' "$_GH_AW_CHROOT_JSON" > "${RUNNER_TEMP}/gh-aw/awf-config.json"`,
		awfArcDindChrootBinariesSourcePath,
		awfArcDindChrootIdentityHome,
	)
}
