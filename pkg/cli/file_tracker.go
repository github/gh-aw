package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/logger"
)

var fileTrackerLog = logger.New("cli:file_tracker")

// FileTracker keeps track of files created or modified during workflow operations
// to enable proper staging and rollback functionality
type FileTracker struct {
	CreatedFiles    []string
	ModifiedFiles   []string
	OriginalContent map[string][]byte // Store original content for rollback
	OriginalMode    map[string]os.FileMode
	gitRoot         string
	deletedFiles    map[string]bool
	rootedPaths     map[string]string
}

// NewFileTracker creates a new file tracker
func NewFileTracker() *FileTracker {
	fileTrackerLog.Print("Creating new file tracker")
	return &FileTracker{
		OriginalContent: make(map[string][]byte),
		OriginalMode:    make(map[string]os.FileMode),
	}
}

func (ft *FileTracker) ensureGitRoot() error {
	if ft.gitRoot != "" {
		return nil
	}

	gitRoot, err := gitutil.FindGitRoot()
	if err != nil {
		fileTrackerLog.Printf("Failed to find git root: %v", err)
		return fmt.Errorf("file tracker requires being in a git repository: %w", err)
	}

	ft.gitRoot = gitRoot
	fileTrackerLog.Printf("File tracker initialized with git root: %s", gitRoot)
	return nil
}

// TrackCreated adds a file to the created files list
func (ft *FileTracker) TrackCreated(filePath string) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}
	fileTrackerLog.Printf("Tracking created file: %s", absPath)
	ft.CreatedFiles = append(ft.CreatedFiles, absPath)
}

func (ft *FileTracker) TrackCreatedAtRoot(filePath, rootRelativePath string) error {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return err
	}
	if err := ft.recordRootedPath(absPath, rootRelativePath); err != nil {
		return err
	}
	ft.CreatedFiles = append(ft.CreatedFiles, absPath)
	return nil
}

// TrackModified adds a file to the modified files list and stores its original content
func (ft *FileTracker) TrackModified(filePath string) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}

	// Store original content if not already stored
	if _, exists := ft.OriginalContent[absPath]; !exists {
		if content, err := os.ReadFile(absPath); err == nil {
			ft.OriginalContent[absPath] = content
			fileTrackerLog.Printf("Tracking modified file: %s (stored %d bytes)", absPath, len(content))
		} else {
			fileTrackerLog.Printf("Tracking modified file: %s (failed to store original: %v)", absPath, err)
		}
	}

	ft.ModifiedFiles = append(ft.ModifiedFiles, absPath)
}

func (ft *FileTracker) TrackModifiedAtRoot(filePath string, root *os.Root, rootRelativePath string) error {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return err
	}
	if _, exists := ft.OriginalContent[absPath]; !exists {
		content, err := root.ReadFile(rootRelativePath)
		if err != nil {
			return err
		}
		info, err := root.Stat(rootRelativePath)
		if err != nil {
			return err
		}
		ft.OriginalContent[absPath] = content
		ft.OriginalMode[absPath] = info.Mode().Perm()
		fileTrackerLog.Printf("Tracking modified file through rooted filesystem: %s (stored %d bytes)", absPath, len(content))
	}
	if err := ft.recordRootedPath(absPath, rootRelativePath); err != nil {
		return err
	}
	ft.ModifiedFiles = append(ft.ModifiedFiles, absPath)
	return nil
}

func (ft *FileTracker) recordRootedPath(absPath, rootRelativePath string) error {
	if err := ft.ensureGitRoot(); err != nil {
		return err
	}
	relativeToRepo, err := filepath.Rel(ft.gitRoot, absPath)
	if err != nil || !filepath.IsLocal(relativeToRepo) {
		return fmt.Errorf("cannot track file outside repository: %s", absPath)
	}
	if !filepath.IsLocal(rootRelativePath) {
		return fmt.Errorf("cannot track non-local rooted path: %s", rootRelativePath)
	}
	if ft.rootedPaths == nil {
		ft.rootedPaths = make(map[string]string)
	}
	ft.rootedPaths[absPath] = relativeToRepo
	return nil
}

// TrackDeleted keeps a removed file available for rollback and stages tracked deletions.
func (ft *FileTracker) TrackDeleted(filePath string) {
	ft.TrackModified(filePath)
	if ft.deletedFiles == nil {
		ft.deletedFiles = make(map[string]bool)
	}
	ft.deletedFiles[ft.ModifiedFiles[len(ft.ModifiedFiles)-1]] = true
}

// GetAllFiles returns all tracked files (created and modified)
func (ft *FileTracker) GetAllFiles() []string {
	all := make([]string, 0, len(ft.CreatedFiles)+len(ft.ModifiedFiles))
	all = append(all, ft.CreatedFiles...)
	all = append(all, ft.ModifiedFiles...)
	return all
}

// StageAllFiles stages all tracked files using git add
func (ft *FileTracker) StageAllFiles(verbose bool) error {
	allFiles := ft.GetAllFiles()
	fileTrackerLog.Printf("Staging %d tracked files", len(allFiles))
	if len(allFiles) == 0 {
		if verbose {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No files to stage"))
		}
		return nil
	}

	if err := ft.ensureGitRoot(); err != nil {
		return err
	}
	if len(ft.deletedFiles) > 0 {
		deleted := make([]string, 0, len(ft.deletedFiles))
		for path := range ft.deletedFiles {
			deleted = append(deleted, path)
		}
		cmd := exec.Command("git", append([]string{"ls-files", "-z", "--"}, deleted...)...)
		cmd.Dir = ft.gitRoot
		output, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("failed to inspect deleted files in git index: %w", err)
		}
		tracked := make(map[string]bool)
		for path := range strings.SplitSeq(string(output), "\x00") {
			if path != "" {
				tracked[filepath.Join(ft.gitRoot, filepath.FromSlash(path))] = true
			}
		}
		files := make([]string, 0, len(allFiles))
		for _, path := range allFiles {
			if ft.deletedFiles[path] && !tracked[path] {
				if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
					continue
				} else if err != nil {
					return fmt.Errorf("failed to inspect deleted file %s: %w", path, err)
				}
			}
			files = append(files, path)
		}
		allFiles = files
	}
	if len(allFiles) == 0 {
		return nil
	}
	console.LogVerbose(verbose, fmt.Sprintf("Staging %d files...", len(allFiles)))
	if verbose {
		for _, file := range allFiles {
			fmt.Fprintln(os.Stderr, console.FormatVerboseMessage("  - "+file))
		}
	}

	// Stage all files in a single git add command.
	args := append([]string{"add", "--"}, allFiles...)
	cmd := exec.Command("git", args...)
	cmd.Dir = ft.gitRoot
	if err := cmd.Run(); err != nil {
		fileTrackerLog.Printf("Failed to stage files: %v", err)
		return fmt.Errorf("failed to stage files: %w", err)
	}

	fileTrackerLog.Printf("Successfully staged all files")
	return nil
}

// RollbackCreatedFiles deletes all files that were created during the operation
func (ft *FileTracker) RollbackCreatedFiles(verbose bool) error {
	if len(ft.CreatedFiles) == 0 {
		return nil
	}

	fileTrackerLog.Printf("Rolling back %d created files", len(ft.CreatedFiles))
	console.LogVerbose(verbose, fmt.Sprintf("Rolling back %d created files...", len(ft.CreatedFiles)))

	var rollbackErrors []string
	for _, file := range ft.CreatedFiles {
		console.LogVerbose(verbose, "  - Deleting "+file)
		var err error
		if relative, rooted := ft.rootedPaths[file]; rooted {
			err = ft.removeRootedPath(relative)
		} else {
			err = os.Remove(file)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			fileTrackerLog.Printf("Failed to delete %s: %v", file, err)
			rollbackErrors = append(rollbackErrors, fmt.Sprintf("failed to delete %s: %v", file, err))
		}
	}

	if len(rollbackErrors) > 0 {
		return fmt.Errorf("rollback errors: %s", strings.Join(rollbackErrors, "; "))
	}

	fileTrackerLog.Print("Successfully rolled back created files")
	return nil
}

// RollbackModifiedFiles restores all modified files to their original state
func (ft *FileTracker) RollbackModifiedFiles(verbose bool) error {
	if len(ft.ModifiedFiles) == 0 {
		return nil
	}

	console.LogVerbose(verbose, fmt.Sprintf("Rolling back %d modified files...", len(ft.ModifiedFiles)))

	var errors []string
	for _, file := range ft.ModifiedFiles {
		console.LogVerbose(verbose, "  - Restoring "+file)

		// Restore original content if we have it
		if originalContent, exists := ft.OriginalContent[file]; exists {
			err := ft.restoreFileWithParents(file, originalContent, ft.OriginalMode[file])
			if err != nil {
				errors = append(errors, fmt.Sprintf("failed to restore %s: %v", file, err))
			}
		} else {
			if verbose {
				fmt.Fprintln(os.Stderr, console.FormatWarningMessage("No original content stored for "+file))
			}
		}
	}

	if len(errors) > 0 {
		return fmt.Errorf("rollback errors: %s", strings.Join(errors, "; "))
	}

	return nil
}

func (ft *FileTracker) removeRootedPath(relative string) error {
	if err := ft.ensureGitRoot(); err != nil {
		return err
	}
	root, err := os.OpenRoot(ft.gitRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(relative)
}

func (ft *FileTracker) restoreFileWithParents(file string, content []byte, mode os.FileMode) error {
	if err := ft.ensureGitRoot(); err != nil {
		return err
	}
	relative, err := filepath.Rel(ft.gitRoot, file)
	if err != nil || !filepath.IsLocal(relative) {
		return fmt.Errorf("cannot restore file outside repository: %s", file)
	}
	root, err := os.OpenRoot(ft.gitRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(relative), constants.DirPermPublic); err != nil {
		return err
	}
	if err := root.WriteFile(relative, content, constants.FilePermSensitive); err != nil {
		return err
	}
	if mode != 0 {
		return root.Chmod(relative, mode)
	}
	return nil
}

// RollbackAllFiles rolls back both created and modified files
func (ft *FileTracker) RollbackAllFiles(verbose bool) error {
	var errors []string

	if err := ft.RollbackCreatedFiles(verbose); err != nil {
		errors = append(errors, fmt.Sprintf("created files rollback: %v", err))
	}

	if err := ft.RollbackModifiedFiles(verbose); err != nil {
		errors = append(errors, fmt.Sprintf("modified files rollback: %v", err))
	}

	if len(errors) > 0 {
		return fmt.Errorf("rollback errors: %s", strings.Join(errors, "; "))
	}

	return nil
}
