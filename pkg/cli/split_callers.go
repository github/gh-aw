package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow"
)

// A deployed caller is owned by the source repository, not by a local Markdown file.
func readSplitCaller(path string) (*workflow.SplitMetadata, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular workflow file: %s", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	metadata, err := workflow.ReadSplitMetadata(content)
	if err != nil {
		return nil, fmt.Errorf("invalid split metadata in %s: %w", path, err)
	}
	if metadata == nil || metadata.SplitRole != "caller" || metadata.SplitCallee == nil {
		return nil, nil
	}
	return metadata, nil
}

func protectSplitCaller(path string) bool {
	caller, err := readSplitCaller(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(fmt.Sprintf("Preserving %s: %v", path, err)))
		return true
	}
	return caller != nil
}

func splitCallerItem(path string, metadata *workflow.SplitMetadata) WorkflowListItem {
	return WorkflowListItem{
		Workflow: normalizeWorkflowID(path),
		EngineID: "N/A",
		Compiled: "Split caller",
		Source:   metadata.Source,
		On:       metadata.SplitEvents,
	}
}

func matchingSplitCallers(dir, pattern string) []WorkflowListItem {
	if dir == "" {
		dir = getWorkflowsDir()
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.lock.yml"))
	if err != nil {
		workflowsLog.Printf("Unable to find split callers: %v", err)
		return nil
	}
	var callers []WorkflowListItem
	for _, file := range files {
		if pattern != "" && !strings.Contains(strings.ToLower(normalizeWorkflowID(file)), strings.ToLower(normalizeWorkflowID(pattern))) {
			continue
		}
		if _, err := os.Lstat(stringutil.LockFileToMarkdown(file)); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		metadata, err := readSplitCaller(file)
		if err != nil {
			workflowsLog.Printf("Unable to inspect split caller: %v", err)
			continue
		}
		if metadata != nil {
			callers = append(callers, splitCallerItem(file, metadata))
		}
	}
	return callers
}

func reportSplitCaller(item WorkflowListItem) {
	fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr(fmt.Sprintf("Skipping split caller %s (%s). Redeploy from the source repository to update it.", item.Workflow, item.Source)))
}

func onlySplitCallers(dir string, targets []string) bool {
	callers := matchingSplitCallers(dir, "")
	if len(callers) == 0 {
		return false
	}
	if len(targets) == 0 {
		files, err := getMarkdownWorkflowFiles(dir)
		if err != nil {
			return false
		}
		files, err = filterMarkdownFilesWithFrontmatter(files)
		if err != nil || len(files) != 0 {
			return false
		}
	} else {
		var selected []WorkflowListItem
		for _, target := range targets {
			name := normalizeWorkflowID(target)
			i := slices.IndexFunc(callers, func(item WorkflowListItem) bool { return item.Workflow == name })
			if i < 0 || isPackageURLTarget(target) {
				return false
			}
			selected = append(selected, callers[i])
		}
		callers = selected
	}
	for _, caller := range callers {
		reportSplitCaller(caller)
	}
	return true
}

func skipSplitCompileTargets(files []string, dir string) []string {
	var sources []string
	for _, file := range files {
		path := file
		if !strings.HasSuffix(path, ".lock.yml") {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				sources = append(sources, file)
				continue
			}
			path = stringutil.MarkdownToLockFile(path)
		}
		if filepath.Base(path) == path {
			if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
				path = filepath.Join(dir, path)
			}
		}
		if _, err := os.Lstat(stringutil.LockFileToMarkdown(path)); errors.Is(err, os.ErrNotExist) {
			if caller, err := readSplitCaller(path); err == nil && caller != nil {
				reportSplitCaller(splitCallerItem(path, caller))
				continue
			}
		}
		sources = append(sources, file)
	}
	return sources
}
