//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const guestDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

const guestPolicy = `    guest:
      rootfs: /var/lib/guest/integration.ext4
      sha256: ` + guestDigest + `
      repo: octo/images
      signer-workflow: octo/images/.github/workflows/build.yml
`

const guestWorkflow = `---
on: workflow_dispatch
runs-on: ubuntu-24.04
engine: copilot
network:
  allowed: [defaults]
safe-outputs:
  create-issue:
  threat-detection: true
sandbox:
  agent:
    runtime: cloud-hypervisor
` + guestPolicy + `---
Report the guest hostname.
`

func compileGuestWorkflow(t *testing.T, source string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "guest.md")
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	if err := NewFileCompiler(CompilerOptions{StrictMode: true}).CompileWorkflow(path); err != nil {
		return "", err
	}
	lock, err := os.ReadFile(filepath.Join(dir, "guest.lock.yml"))
	require.NoError(t, err)
	return string(lock), nil
}

func TestCompileCloudHypervisorGuest(t *testing.T) {
	bundled, err := compileGuestWorkflow(t, strings.Replace(guestWorkflow, guestPolicy, "", 1))
	require.NoError(t, err)
	require.Contains(t, extractJobSection(bundled, "agent"), `--cloud-hypervisor-rootfs "${GH_AW_CLOUD_HYPERVISOR_ROOTFS}"`)
	assert.NotContains(t, bundled, "--cloud-hypervisor-custom-rootfs")

	lock, err := compileGuestWorkflow(t, guestWorkflow)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, `--cloud-hypervisor-artifact-manifest "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST}"`)
	assert.Contains(t, agent, `--cloud-hypervisor-artifact-manifest-bundle "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_MANIFEST_BUNDLE}"`)
	assert.Contains(t, agent, `--cloud-hypervisor-artifact-release-tag "${GH_AW_CLOUD_HYPERVISOR_ARTIFACT_RELEASE_TAG}"`)
	assert.Contains(t, agent, "GH_TOKEN: ${{ github.token }}")
	assert.Contains(t, agent, "--exclude-env GH_TOKEN")
	assert.Equal(t, 4, strings.Count(lock, "--cloud-hypervisor-custom-rootfs"))
	detection := extractJobSection(lock, "detection")
	require.Contains(t, detection, "download_docker_images.sh")
	assert.NotContains(t, detection, "--cloud-hypervisor-custom-rootfs")
	for _, arg := range []struct{ flag, value string }{
		{"--cloud-hypervisor-custom-rootfs", "/var/lib/guest/integration.ext4"},
		{"--cloud-hypervisor-custom-rootfs-sha256", guestDigest},
		{"--cloud-hypervisor-custom-rootfs-attestation-repo", "octo/images"},
		{"--cloud-hypervisor-custom-rootfs-signer-workflow", "octo/images/.github/workflows/build.yml"},
	} {
		assert.Contains(t, agent, arg.flag+" "+arg.value)
		assert.NotContains(t, detection, arg.value)
	}
}

func TestCompileCloudHypervisorGuestHostToken(t *testing.T) {
	source := strings.Replace(guestWorkflow, "    guest:", "    host-github-token: ${{ secrets.IMAGE_ATTESTATION_TOKEN }}\n    guest:", 1)
	lock, err := compileGuestWorkflow(t, source)
	require.NoError(t, err)
	agent := extractJobSection(lock, "agent")
	assert.Contains(t, agent, "GH_TOKEN: ${{ secrets.IMAGE_ATTESTATION_TOKEN }}")
	assert.Contains(t, agent, "--exclude-env GH_TOKEN")
	assert.Contains(t, agent, "sandbox.agent.host-github-token resolved to an empty credential")
	assert.NotContains(t, extractJobSection(lock, "detection"), "IMAGE_ATTESTATION_TOKEN")
}

func TestCompileCloudHypervisorGuestDefaultRunner(t *testing.T) {
	lock, err := compileGuestWorkflow(t, strings.Replace(guestWorkflow, "runs-on: ubuntu-24.04\n", "", 1))
	require.NoError(t, err)
	assert.Contains(t, extractJobSection(lock, "agent"), "runs-on: ubuntu-latest")
}

func TestCompileCloudHypervisorGuestValidation(t *testing.T) {
	for _, tc := range []struct{ name, from, to, want string }{
		{"missing rootfs", "      rootfs: /var/lib/guest/integration.ext4\n", "", "rootfs"},
		{"missing digest", "      sha256: " + guestDigest + "\n", "", "sha256"},
		{"missing repo", "      repo: octo/images\n", "", "repo"},
		{"missing signer", "      signer-workflow: octo/images/.github/workflows/build.yml\n", "", "signer-workflow"},
		{"relative rootfs", "/var/lib/guest/integration.ext4", "guest.ext4", "rootfs"},
		{"rootfs traversal", "/var/lib/guest", "/var/lib/../guest", "rootfs"},
		{"rootfs expression", "/var/lib/guest", "${{ runner.temp }}", "rootfs"},
		{"short digest", guestDigest, guestDigest[:63], "sha256"},
		{"nonhex digest", guestDigest, guestDigest[:63] + "g", "sha256"},
		{"uppercase digest", guestDigest, strings.ToUpper(guestDigest), "sha256"},
		{"numeric digest", guestDigest, "1234", "sandbox"},
		{"digest expression", guestDigest, "${{ vars.DIGEST }}", "sha256"},
		{"invalid repo", "repo: octo/images", "repo: images", "repo"},
		{"repo expression", "repo: octo/images", "repo: ${{ github.repository }}", "repo"},
		{"signer expression", "build.yml", "${{ vars.FILE }}", "signer-workflow"},
		{"different signer repo", "octo/images/.github", "octo/other/.github", "signer-workflow"},
		{"signer ref", "build.yml", "build.yml@main", "signer-workflow"},
		{"nested signer", "build.yml", "nested/build.yml", "signer-workflow"},
		{"docker", "runtime: cloud-hypervisor", "runtime: docker", "sandbox.agent.guest requires sandbox.agent.runtime: cloud-hypervisor"},
		{"implicit runtime", "    runtime: cloud-hypervisor\n", "", "sandbox.agent.guest requires sandbox.agent.runtime: cloud-hypervisor"},
		{"self-hosted", "ubuntu-24.04", "[self-hosted, linux, x64]", "requires a GitHub-hosted Ubuntu x86_64 KVM runner"},
		{"arm runner", "ubuntu-24.04", "ubuntu-24.04-arm", "requires a GitHub-hosted Ubuntu x86_64 KVM runner"},
		{"enclave", "sandbox:", `enclaves:
  - script:
    runtime: cloud-hypervisor
    repos:
      - repo: github/gh-aw
        sensitivity: internal
sandbox:`, "enclave"},
		{"older AWF", "    guest:", "    version: v0.30.3\n    guest:", "0.30.4"},
		{"prerelease AWF", "    guest:", "    version: v0.30.4-rc.1\n    guest:", "0.30.4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileGuestWorkflow(t, strings.Replace(guestWorkflow, tc.from, tc.to, 1))
			require.ErrorContains(t, err, tc.want)
		})
	}
}
