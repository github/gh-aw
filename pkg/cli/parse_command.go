package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/spf13/cobra"
)

// NewParseCommand creates a local, parse-only frontmatter JSON command.
func NewParseCommand() *cobra.Command {
	var baseDir string
	var resolveRepositories bool
	cmd := &cobra.Command{
		Use:   "parse <file|->",
		Short: "Parse workflow Markdown frontmatter as JSON",
		Long: `Parse a local Markdown file, or exact Markdown content from stdin using "-".
Print the parser's frontmatter as a JSON object. When imports are present,
resolved-imports lists their transitive closure in dependency order.
By default, repository-only imports remain in imports but not in resolved-imports;
they are checked out at workflow runtime. Use --resolve-repositories to include
repository references pinned to commits in resolved-imports.
Imports from stdin are resolved relative to the current directory or --base-dir.
This does not validate the workflow schema, compile, install, or execute workflows.
Missing or empty frontmatter produces {}. Malformed frontmatter is an error.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` parse .github/workflows/example.md
  ` + string(constants.CLIExtensionPrefix) + ` parse - < .github/workflows/example.md
  git show <commit>:.github/workflows/example.md | ` + string(constants.CLIExtensionPrefix) + ` parse -`,
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		// Parsing must not load project configuration through the root hook.
		PersistentPreRun: func(*cobra.Command, []string) {},
		RunE: func(cmd *cobra.Command, args []string) error {
			source := args[0] //nolint:uncheckedsliceindex // cobra.ExactArgs(1) guarantees one argument.
			var content []byte
			var err error
			if source == "-" {
				content, err = io.ReadAll(cmd.InOrStdin())
			} else {
				content, err = os.ReadFile(source)
			}
			if err != nil {
				return fmt.Errorf("failed to read Markdown from %q: %w", source, err)
			}

			result, err := parser.ExtractFrontmatterFromContent(string(content))
			if err != nil {
				return err
			}
			if err := resolveParseImports(cmd.Context(), result.Frontmatter, source, baseDir, resolveRepositories); err != nil {
				return err
			}
			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(result.Frontmatter); err != nil {
				return fmt.Errorf("failed to write frontmatter JSON: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&baseDir, "base-dir", "", "Base directory for resolving imports (default \"file directory\" or \"current directory for stdin\")")
	cmd.Flags().BoolVar(&resolveRepositories, "resolve-repositories", false, "Include repository imports pinned to commit SHAs in resolved-imports")
	cmd.SetOut(os.Stdout)
	return cmd
}

func resolveParseImports(ctx context.Context, frontmatter map[string]any, source, baseDir string, resolveRepositories bool) error {
	if _, exists := frontmatter["imports"]; !exists {
		return nil
	}
	if _, exists := frontmatter["resolved-imports"]; exists {
		return errors.New("frontmatter field 'resolved-imports' conflicts with parse output")
	}
	if baseDir == "" {
		baseDir = "."
		if source != "-" {
			baseDir = filepath.Dir(source)
		}
	}
	baseDir, err := filepath.Abs(baseDir)
	if err != nil {
		return fmt.Errorf("failed to resolve import base directory: %w", err)
	}
	cacheDir, err := os.MkdirTemp("", "gh-aw-parse-imports-")
	if err != nil {
		return fmt.Errorf("failed to create import cache: %w", err)
	}
	defer os.RemoveAll(cacheDir)
	cache := parser.NewImportCache(cacheDir)
	cache.SetRequireStablePaths(true)
	imports, err := parser.ProcessImportsFromFrontmatterWithSource(frontmatter, baseDir, cache, "", "")
	if err != nil {
		var cycle *parser.ImportCycleError
		if errors.As(err, &cycle) {
			return parser.FormatImportCycleError(cycle)
		}
		return err
	}
	for path, content := range imports.MetadataDocuments {
		if strings.HasPrefix(path, parser.BuiltinPathPrefix) {
			_, err = parser.ExtractFrontmatterFromBuiltinFile(path, []byte(content))
		} else {
			_, err = parser.ExtractFrontmatterFromContent(content)
		}
		if err != nil {
			return fmt.Errorf("failed to parse imported file %q: %w", path, err)
		}
	}
	resolved := append([]string{}, imports.ImportedFiles...)
	if resolveRepositories {
		resolved, err = appendResolvedParseRepositories(ctx, resolved, imports.RepositoryImports)
		if err != nil {
			return err
		}
	}
	frontmatter["resolved-imports"] = resolved
	return nil
}

func appendResolvedParseRepositories(ctx context.Context, resolved, repositories []string) ([]string, error) {
	seen := make(map[string]struct{}, len(resolved))
	for _, path := range resolved {
		seen[path] = struct{}{}
	}
	for _, spec := range repositories {
		pinned, err := resolveParseRepositoryImport(ctx, spec)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[pinned]; !exists {
			resolved = append(resolved, pinned)
			seen[pinned] = struct{}{}
		}
	}
	return resolved, nil
}

func resolveParseRepositoryImport(ctx context.Context, spec string) (string, error) {
	cleanSpec, _, _ := strings.Cut(spec, "#")
	repository, ref, hasRef := strings.Cut(cleanSpec, "@")
	if !hasRef {
		ref = "main"
	}
	owner, repo, ok := strings.Cut(repository, "/")
	if !ok || !parser.IsValidGitHubIdentifier(owner) || !parser.IsValidGitHubRepositoryName(repo) {
		return "", fmt.Errorf("invalid repository import %q", spec)
	}
	if strings.Contains(ref, "@") {
		return "", fmt.Errorf("invalid repository import %q: ref must not contain '@'", spec)
	}
	if err := gitutil.ValidateGitRef(ref); err != nil {
		return "", fmt.Errorf("invalid repository import %q: %w", spec, err)
	}
	sha, err := resolveRefToSHAForHost(ctx, owner, repo, ref, "")
	if err != nil {
		return "", fmt.Errorf("failed to resolve repository import %q: %w", spec, err)
	}
	return repository + "@" + sha, nil
}
