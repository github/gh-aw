package workflow

import "github.com/github/gh-aw/pkg/workflow/feature/memory"

// Test helpers delegating existing pkg/workflow tests through the memory slice
// and its adapter without retaining legacy production extractors.

func testDecodeCacheMemory(tools map[string]any) (*CacheMemoryConfig, error) {
	raw, ok := tools[memory.CacheFieldName]
	if !ok {
		return nil, nil
	}
	cfg, err := memory.Decode(memory.Section{CacheMemory: raw, HasCacheMemory: true})
	if err != nil {
		return nil, wrapMemoryValidationError(err)
	}
	return cfg.Cache, nil
}

func testDecodeCacheMemoryFromToolsConfig(toolsConfig *ToolsConfig) (*CacheMemoryConfig, error) {
	if toolsConfig == nil || toolsConfig.CacheMemory == nil {
		return nil, nil
	}
	cfg, err := memory.Decode(memory.Section{CacheMemory: toolsConfig.CacheMemory.Raw, HasCacheMemory: true})
	if err != nil {
		return nil, wrapMemoryValidationError(err)
	}
	return cfg.Cache, nil
}

func testDecodeDriveMemory(toolsConfig *ToolsConfig) (*DriveMemoryConfig, error) {
	if toolsConfig == nil || toolsConfig.DriveMemory == nil {
		return nil, nil
	}
	cfg, err := memory.Decode(memory.Section{DriveMemory: toolsConfig.DriveMemory.Raw, HasDriveMemory: true})
	if err != nil {
		return nil, wrapMemoryValidationError(err)
	}
	return cfg.Drive, nil
}

func testDecodeCommentMemory(raw any) *CommentMemoryConfig {
	cfg, err := memory.Decode(memory.Section{CommentMemory: raw, HasCommentMemory: true})
	if err != nil {
		return nil
	}
	return commentMemoryConfigFromSlice(cfg.Comment)
}

func testDecodeRepoMemory(toolsConfig *ToolsConfig, workflowID string) (*RepoMemoryConfig, error) {
	if toolsConfig == nil || toolsConfig.RepoMemory == nil {
		return nil, nil
	}
	repoCfg, err := memory.DecodeRepo(toolsConfig.RepoMemory.Raw, workflowID)
	if err != nil {
		return nil, wrapMemoryValidationError(err)
	}
	return repoMemoryConfigFromSlice(repoCfg), nil
}

func testDecodeLedger(raw any) (*LedgerToolConfig, error) {
	ledgerCfg, err := memory.DecodeLedger(raw)
	if err != nil {
		return nil, err
	}
	return ledgerToolConfigFromSlice(ledgerCfg), nil
}

func testParseRepoMemoryEntry(raw map[string]any, workflowID string) (RepoMemoryEntry, error) {
	cfg, err := memory.DecodeRepo(raw, workflowID)
	if err != nil {
		return RepoMemoryEntry{}, wrapMemoryValidationError(err)
	}
	compat := repoMemoryConfigFromSlice(cfg)
	if compat == nil || len(compat.Memories) == 0 {
		return RepoMemoryEntry{}, nil
	}
	return compat.Memories[0], nil
}

func testDefaultRepoMemoryEntry(workflowID string) RepoMemoryEntry {
	entry, _ := testParseRepoMemoryEntry(map[string]any{}, workflowID)
	return entry
}
