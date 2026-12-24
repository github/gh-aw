// This file provides cross-feature validation and warnings for repo-memory.
//
// Decoding and single-feature validation live in pkg/workflow/feature/memory.

package workflow

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

const (
	defaultRepoMemoryLedgerSegment = defaultRepoMemoryMaxFileSize / 1024
	defaultRepoMemoryLedgerRecord  = 32
	defaultRepoMemoryLedgerPatch   = defaultRepoMemoryMaxPatchSize / 1024
)

func validateRepoMemoryLedgerIsolation(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.EffectiveTools().Memory.Repo == nil {
		return nil
	}
	memory := workflowData.EffectiveTools().Memory.Repo.LedgerEntry()
	if memory == nil {
		return nil
	}
	if !isCloudHypervisorRuntime(workflowData.Sandbox.Agent) {
		return errors.New("tools.repo-memory.ledger requires sandbox.agent.runtime: cloud-hypervisor so AWF can deny the agent write access to ledger storage")
	}
	if workflowData.Sandbox.Agent == nil ||
		workflowData.Sandbox.Agent.Config == nil || workflowData.Sandbox.Agent.Config.Filesystem == nil {
		return nil
	}
	ledgerPath := path.Join(constants.TmpRepoMemoryDir, memory.ID, "ledger")
	for _, allowed := range workflowData.Sandbox.Agent.Config.Filesystem.AllowWrite {
		allowedPath := path.Clean(allowed)
		if pathContains(ledgerPath, allowedPath) || pathContains(allowedPath, ledgerPath) {
			return fmt.Errorf("sandbox.agent.config.filesystem.allowWrite path %q overlaps repo-memory ledger storage; keep ledger/shards read-only and write records through ledger MCP tools", allowed)
		}
	}
	return nil
}

func pathContains(child, parent string) bool {
	return child == parent || strings.HasPrefix(child, strings.TrimSuffix(parent, "/")+"/")
}

func repoMemoryLedgerLimitWarnings(config *RepoMemoryConfig) []string {
	memory := config.LedgerEntry()
	if memory == nil {
		return nil
	}
	maxFileSize := memory.MaxFileSize
	if maxFileSize <= 0 {
		maxFileSize = defaultRepoMemoryMaxFileSize
	}
	maxPatchSize := memory.MaxPatchSize
	if maxPatchSize <= 0 {
		maxPatchSize = defaultRepoMemoryMaxPatchSize
	}
	maxSegmentKB := memory.Ledger.MaxSegmentKB
	if maxSegmentKB <= 0 {
		maxSegmentKB = defaultRepoMemoryLedgerSegment
	}
	maxRecordKB := memory.Ledger.MaxRecordKB
	if maxRecordKB <= 0 {
		maxRecordKB = defaultRepoMemoryLedgerRecord
	}
	maxPatchKB := memory.Ledger.MaxPatchKB
	if maxPatchKB <= 0 {
		maxPatchKB = defaultRepoMemoryLedgerPatch
	}

	var warnings []string
	if maxSegmentKB*1024 > maxFileSize {
		warnings = append(warnings, fmt.Sprintf("tools.repo-memory.ledger.max-segment-kb (%d KiB) exceeds repo-memory max-file-size (%d bytes); larger ledger segments may not persist", maxSegmentKB, maxFileSize))
	}
	if maxRecordKB*1024 > maxFileSize {
		warnings = append(warnings, fmt.Sprintf("tools.repo-memory.ledger.max-record-kb (%d KiB) exceeds repo-memory max-file-size (%d bytes); larger ledger records may not persist", maxRecordKB, maxFileSize))
	}
	if maxPatchKB*1024 > maxPatchSize {
		warnings = append(warnings, fmt.Sprintf("tools.repo-memory.ledger.max-patch-kb (%d KiB) exceeds repo-memory max-patch-size (%d bytes); the persistence job may reject larger patches", maxPatchKB, maxPatchSize))
	}
	return warnings
}
