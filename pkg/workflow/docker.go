package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
)

var dockerLog = logger.New("workflow:docker")

const defaultMicroVMProbeImage = "mirror.gcr.io/library/busybox:latest"

// collectDockerImages collects all Docker images used in MCP configurations.
// When container pins are available (embedded or in the compiler's action cache),
// the returned slice uses the pinned references (image:tag@sha256:…) instead of
// bare tags, ensuring deterministic and supply-chain-safe image pulls.
func collectDockerImages(tools map[string]any, workflowData *WorkflowData, actionMode ActionMode) []string {
	return collectDockerImagesWithPins(tools, workflowData, actionMode, actionPinServices{})
}

func collectDockerImagesWithPins(tools map[string]any, workflowData *WorkflowData, actionMode ActionMode, pins actionPinServices) []string {
	return collectRunDockerImages(tools, pins.settings(workflowData), workflowData, actionMode, pins)
}

func collectDockerImagesWithInventory(tools map[string]any, workflowData *WorkflowData, actionMode ActionMode, pins actionPinServices) ([]string, []lockmanifest.Container) {
	var inventory pinEvidence
	pins.recordDockerImages = inventory.recordDockerImages
	collectRunDockerImages(tools, pins.settings(workflowData), workflowData, actionMode, pins)
	return inventory.dockerImages, inventory.dockerImagePins
}

func collectRunDockerImages(tools map[string]any, workflowData *EngineRun, inventory *WorkflowData, actionMode ActionMode, pins actionPinServices) []string { //nolint:largefunc // Existing image collection remains centralized.
	var images []string
	imageSet := make(map[string]struct{}) // Use a set to avoid duplicates
	var authoritativeProbeImages []string
	var authoritativeAWFImages []string
	authoritativeAWFImageSet := make(map[string]struct{})

	if isCloudHypervisorRuntime(workflowData) || isNVXRuntime(workflowData) {
		authoritativeProbeImages = append(authoritativeProbeImages, defaultMicroVMProbeImage)
	}

	// Check for GitHub tool (uses Docker image)
	if rawGithubTool, hasGitHub := tools["github"]; hasGitHub {
		// Only proceed when the value is an actual config map; a boolean false
		// means the tool is explicitly disabled.
		if githubTool, ok := rawGithubTool.(map[string]any); ok {
			githubType := getGitHubType(githubTool)
			// Only add if using local (Docker) mode
			if githubType == GitHubMCPModeLocal {
				githubDockerImageVersion := getGitHubDockerImageVersion(githubTool)
				image := "ghcr.io/github/github-mcp-server:" + githubDockerImageVersion
				if !setutil.Contains(imageSet, image) {
					images = append(images, image)
					imageSet[image] = struct {
					}{}
				}
			}
		}
	}
	if workflowData != nil && workflowData.Enclaves().GitHubDelegationEnabled() {
		image := "ghcr.io/github/github-mcp-server:" + string(constants.DefaultGitHubMCPServerVersion)
		if !setutil.Contains(imageSet, image) {
			images = append(images, image)
			imageSet[image] = struct{}{}
		}
	}

	// Safe outputs and ledger MCP servers share the published gh-aw node container.
	if workflowData != nil && (workflowData.SafeOutputsEnabled() || workflowData.Memory().Repo.LedgerEntry() != nil) {
		image := constants.DefaultGhAwNodeImage
		if !setutil.Contains(imageSet, image) {
			images = append(images, image)
			imageSet[image] = struct {
			}{}
			dockerLog.Printf("Added safe-outputs MCP server container: %s", image)
		}
	}

	// Check for agentic-workflows tool
	// In dev mode, the image is built locally in the workflow, so don't add to pull list
	// In release/script mode, use alpine:latest which needs to be pulled
	if _, hasAgenticWorkflows := tools["agentic-workflows"]; hasAgenticWorkflows {
		if !actionMode.IsDev() {
			// Release/script mode: Use alpine:latest (needs to be pulled)
			image := constants.DefaultAlpineImage
			if !setutil.Contains(imageSet, image) {
				images = append(images, image)
				imageSet[image] = struct {
				}{}
				dockerLog.Printf("Added agentic-workflows MCP server container: %s", image)
			}
		}
		// Dev mode: localhost/gh-aw:dev is built locally, not pulled
	}
	// The work-queue MCP server runs its setup-action script in the gh-aw node container.
	if isWorkQueueEnabled(workflowData) && !setutil.Contains(imageSet, constants.DefaultGhAwNodeImage) {
		images = append(images, constants.DefaultGhAwNodeImage)
		imageSet[constants.DefaultGhAwNodeImage] = struct{}{}
		dockerLog.Printf("Added work-queue MCP server container: %s", constants.DefaultGhAwNodeImage)
	}

	// Collect AWF (firewall) container images when firewall is enabled
	// AWF uses three containers: squid (proxy), agent, and api-proxy (for engines with LLM gateway support)
	if runFirewallEnabled(workflowData) {
		firewallConfig := getFirewallConfig(workflowData)
		awfImageTag := getAWFImageTag(firewallConfig)
		cache := pins.effectiveCache()
		sidecar := hasAWFRouterSidecarWithCache(workflowData, cache)
		sandboxImages := getSandboxAgentImagesForSidecarWithCache(workflowData, sidecar, cache)

		// Use the same enabled-role ledger as manifest completeness validation so
		// every AWF consumer is predownloaded under --skip-pull. A closed manifest
		// is authoritative: its literal references bypass aw.json container_pins.
		for _, role := range requiredAWFImageRolesForSidecar(workflowData, sidecar) {
			// Cloud Hypervisor boots the agent from the bundle. Validation
			// rules out Docker enclaves alongside a Cloud Hypervisor primary.
			if role == awfImageRoleAgent && isCloudHypervisorRuntime(workflowData) {
				continue
			}
			image := defaultAWFImageForRole(role, awfImageTag)
			if sandboxImages != nil {
				image = sandboxImages[role]
				if image != "" && !setutil.Contains(authoritativeAWFImageSet, image) {
					authoritativeAWFImages = append(authoritativeAWFImages, image)
					authoritativeAWFImageSet[image] = struct{}{}
					dockerLog.Printf("Added authoritative AWF %s container: %s", role, image)
				}
				continue
			}
			if image == "" || setutil.Contains(imageSet, image) {
				continue
			}
			images = append(images, image)
			imageSet[image] = struct{}{}
			dockerLog.Printf("Added AWF %s container: %s", role, image)
		}
	}

	// Collect sandbox.mcp container (MCP gateway)
	// Skip if sandbox is disabled (sandbox: false)
	if workflowData != nil && workflowData.Sandbox().Configured() {
		// Check if sandbox is disabled
		sandboxDisabled := workflowData.Sandbox().AgentDisabled()

		if !sandboxDisabled && workflowData.Sandbox().MCP != nil {
			mcpGateway := workflowData.Sandbox().MCP
			if mcpGateway.Container != "" {
				image := mcpGateway.Container
				if mcpGateway.Version != "" {
					image += ":" + mcpGateway.Version
				} else {
					image += ":" + effectiveMCPGatewayVersion(workflowData)
				}
				if !setutil.Contains(imageSet, image) {
					images = append(images, image)
					imageSet[image] = struct {
					}{}
					dockerLog.Printf("Added sandbox.mcp container: %s", image)
				}
			}
		} else if sandboxDisabled {
			dockerLog.Print("Sandbox disabled, skipping MCP gateway container image")
		}
	}

	// Collect images from custom MCP tools with container configurations
	for toolName, toolValue := range tools {
		if mcpConfig, ok := toolValue.(map[string]any); ok {
			if hasMcp, _ := hasMCPConfig(mcpConfig); hasMcp {
				// Check if this tool uses a container
				if mcpConf, err := mcpconfig.DecodeConnection(mcpConfig, toolName); err == nil {
					// Check for direct container field
					if mcpConf.Container != "" {
						image := mcpConf.Container
						if !setutil.Contains(imageSet, image) {
							images = append(images, image)
							imageSet[image] = struct {
							}{}
						}
					} else if mcpConf.Command == "docker" && len(mcpConf.Args) > 0 {
						// Extract container image from docker args
						// Args format: ["run", "--rm", "-i", ... , "container-image"]
						// The container image is the last arg
						var image string
						for _, arg := range mcpConf.Args {
							image = arg
						}
						// Skip if it's a docker flag (starts with -)
						if !strings.HasPrefix(image, "-") && !setutil.Contains(imageSet, image) {
							images = append(images, image)
							imageSet[image] = struct {
							}{}
						}
					}
				}
			}
		}
	}

	// Sort for stable output
	slices.Sort(images)
	slices.Sort(authoritativeAWFImages)
	dockerLog.Printf("Collected %d Docker images from tools", len(images)+len(authoritativeAWFImages))

	// Apply digest pins from the action cache when available.
	// Each pinned ref replaces the bare tag with "tag@sha256:…" so that the pull
	// is bound to a specific immutable manifest and not just to a mutable tag.
	pinnedImages, imagePins := applyContainerPinsWithPins(images, workflowData, pins)
	// The DinD probe is compiler-owned and uses its pinned mirror regardless of
	// workflow mappings that apply to other container images.
	probeImages, probePins := applyContainerPinsWithPins(authoritativeProbeImages, nil, pins)
	pinnedImages = mergeDockerImages(pinnedImages, probeImages)
	imagePins = mergeDockerImagePins(imagePins, probePins)

	// Closed AWF manifest references are already literal digest pins and must
	// remain unchanged. Keep them separate from normal image mapping so a non-AWF
	// container using the same source reference can still be redirected and both
	// runtime images are predownloaded.
	pinnedImages = mergeDockerImages(pinnedImages, authoritativeAWFImages)
	authoritativePins := make([]lockmanifest.Container, 0, len(authoritativeAWFImages))
	for _, image := range authoritativeAWFImages {
		authoritativePins = append(authoritativePins, lockmanifest.Container{Image: image})
	}
	imagePins = mergeDockerImagePins(imagePins, authoritativePins)
	if tools := workflowData.EffectiveTools(); tools.LSP.MCPEnabled() || tools.LSP.StructuralDiffs {
		pinned := workflowLSPImage(inventory)
		pinnedImages = mergeDockerImages(pinnedImages, []string{pinned})
		image, _, _ := strings.Cut(pinned, "@")
		imagePins = mergeDockerImagePins(imagePins, []lockmanifest.Container{{Image: image, PinnedImage: pinned}})
	}

	// Record pinned image refs and full pin info on the compile phase owner so they
	// can be included in the compiled lock file header and gh-aw-manifest for auditability.
	if pins.recordDockerImages != nil {
		pins.recordDockerImages(pinnedImages, imagePins)
	}

	return pinnedImages
}

// applyContainerPins substitutes cached digest-pinned references for any image
// tags that have an entry in the provided action cache's ContainerPins.
// Images without a cached pin are returned unchanged.
// Returns both the resolved image strings (for script args) and full lockmanifest.Container
// entries (for the manifest).
func applyContainerPins(images []string, workflowData *WorkflowData) ([]string, []lockmanifest.Container) {
	return applyContainerPinsWithPins(images, workflowData, actionPinServices{})
}

func applyContainerPinsWithPins(images []string, workflowData engineInput, pins actionPinServices) ([]string, []lockmanifest.Container) {
	result := make([]string, 0, len(images))
	pinsOut := make([]lockmanifest.Container, 0, len(images))

	cache := pins.effectiveCache()

	for _, img := range images {
		// Apply container_pins mapping from aw.json before digest resolution so that
		// redirected registries are pre-downloaded and recorded in the manifest.
		img = applyContainerPinMappingWithPins(img, workflowData, pins)
		if pin, ok := lookupContainerPin(img, cache); ok && pin.PinnedImage != "" {
			result = append(result, pin.PinnedImage)
			pinsOut = append(pinsOut, lockmanifest.Container(pin))
			dockerLog.Printf("Pinned container image: %s -> %s", img, pin.PinnedImage)
			continue
		}
		result = append(result, img)
		pinsOut = append(pinsOut, lockmanifest.Container{Image: img})

		// gh-aw-firewall images that fail to resolve a digest pin are the most
		// security-load-bearing containers (they confine the agent sandbox), so
		// record the miss as a resolution failure for lock-file auditing instead
		// of silently shipping an unpinned tag (see gh-aw#51248).
		if workflowData != nil && strings.HasPrefix(img, constants.DefaultFirewallRegistry+"/") {
			dockerLog.Printf("No digest pin found for gh-aw-firewall image: %s", img)
			// Split on the last colon so a registry:port prefix (unlikely for AWF
			// images, but generically correct) isn't mistaken for the tag separator.
			repo, tag := img, ""
			if idx := strings.LastIndex(img, ":"); idx >= 0 {
				repo, tag = img[:idx], img[idx+1:]
			}
			if pins.recordResolutionFailure != nil {
				pins.recordResolutionFailure(pinFailure{ResolutionFailure: actionpins.ResolutionFailure{
					Repo:      repo,
					Ref:       tag,
					ErrorType: "container_pin_not_found",
				}})
			}
		}
	}

	return result, pinsOut
}

// mergeDockerImages appends any images from newImages that are not already present
// in existing, preserving order for stability.
func mergeDockerImages(existing, newImages []string) []string {
	seen := make(map[string]struct {
	}, len(existing))
	for _, img := range existing {
		seen[img] = struct {
		}{}
	}
	result := existing
	for _, img := range newImages {
		if !setutil.Contains(seen, img) {
			result = append(result, img)
			seen[img] = struct {
			}{}
		}
	}
	return result
}

// mergeDockerImagePins appends any pin entries from newPins that are not already present
// in existing (keyed by Image), preserving order for stability.
func mergeDockerImagePins(existing, newPins []lockmanifest.Container) []lockmanifest.Container {
	seen := make(map[string]struct {
	}, len(existing))
	for _, p := range existing {
		seen[p.Image] = struct {
		}{}
	}
	result := existing
	for _, p := range newPins {
		if p.Image != "" && !setutil.Contains(seen, p.Image) {
			result = append(result, p)
			seen[p.Image] = struct {
			}{}
		}
	}
	return result
}

// dockerImagePullPolicy returns the configured Docker image pull policy.
func dockerImagePullPolicy(data *WorkflowData) string {
	if data == nil {
		return ""
	}
	return string(data.Sandbox.DockerImagePullPolicy)
}

func authoritativeMicroVMProbeImage(input engineInput, pins actionPinServices) string {
	if !isCloudHypervisorRuntime(input) && !isNVXRuntime(input) {
		return ""
	}
	images, _ := applyContainerPinsWithPins([]string{defaultMicroVMProbeImage}, nil, pins)
	if len(images) == 0 {
		return ""
	}
	return images[0]
}

// generateDownloadDockerImagesStep generates the step to download Docker images
func generateDownloadDockerImagesStep(yaml *strings.Builder, dockerImages []string, pullPolicy string, probeImage ...string) {
	if len(dockerImages) == 0 {
		return
	}

	yaml.WriteString("      - name: Download container images\n")
	busyboxProbe := ""
	if len(probeImage) > 0 {
		busyboxProbe = probeImage[0]
	}
	if pullPolicy == "always" || pullPolicy == "never" || busyboxProbe != "" {
		yaml.WriteString("        env:\n")
		if pullPolicy == "always" || pullPolicy == "never" {
			yaml.WriteString("          GH_AW_DOCKER_IMAGE_PULL_POLICY: ")
			yaml.WriteString(pullPolicy)
			yaml.WriteString("\n")
		}
		if busyboxProbe != "" {
			writeYAMLEnv(yaml, "          ", "GH_AW_BUSYBOX_PROBE_IMAGE", busyboxProbe)
		}
	}
	yaml.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/download_docker_images.sh\"")
	for _, image := range dockerImages {
		yaml.WriteString(" ")
		yaml.WriteString(image)
	}
	yaml.WriteString("\n")
}
