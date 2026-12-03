// @ts-check
/// <reference types="@actions/github-script" />

/**
 * Merge remote repository's .github folder into current repository
 *
 * This script handles importing .github folder content from remote repositories.
 * It uses sparse checkout to efficiently download only the .github folder
 * and merges it into the current repository, failing on conflicts.
 *
 * This script runs in a github-script context where core object
 * is available globally. When run as a plain Node.js process, shim.cjs
 * provides global.core. Do NOT use npm packages from the actions org.
 *
 * Environment Variables:
 * - GH_AW_REPOSITORY_IMPORTS: JSON array of repository imports (e.g., '["owner/repo@ref"]')
 * - GH_AW_AGENT_FILE: Path to the agent file (e.g., ".github/agents/my-agent.md") [legacy]
 * - GH_AW_AGENT_IMPORT_SPEC: Import specification (e.g., "owner/repo/.github/agents/agent.md@v1.0.0") [legacy]
 * - GITHUB_WORKSPACE: Path to the current repository workspace
 */

const fs = require("fs");
const path = require("path");
const { execFileSync } = require("child_process");

require("./shim.cjs");

const { withGuardedDirectory } = require("./symlink_guard.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { ERR_CONFIG, ERR_PARSE, ERR_SYSTEM, ERR_VALIDATION } = require("./error_codes.cjs");
const { getSetupTimeoutMs } = require("./child_process_timeouts.cjs");

const GIT_COMMAND_TIMEOUT_MS = getSetupTimeoutMs("importGit");
const READ_BUFFER_SIZE = 64 * 1024;
const FILE_OPEN_FLAGS = fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK;
const DIRECTORY_OPEN_FLAGS = fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_DIRECTORY;

/**
 * Parse the agent import specification to extract repository details
 * Format: owner/repo/path@ref or owner/repo@ref or owner/repo/path
 * @param {string} importSpec - The import specification
 * @returns {{owner: string, repo: string, ref: string} | null}
 */
function parseAgentImportSpec(importSpec) {
  if (!importSpec) {
    return null;
  }

  core.info(`Parsing import spec: ${importSpec}`);

  // Remove section reference if present (file.md#Section)
  let cleanSpec = importSpec;
  if (importSpec.includes("#")) {
    cleanSpec = importSpec.split("#")[0];
  }

  // Split on @ to get path and ref
  const parts = cleanSpec.split("@");
  const pathPart = parts[0];
  const ref = parts.length > 1 ? parts[1] : "main";

  // Parse path: owner/repo or owner/repo/path/to/file.md
  const slashParts = pathPart.split("/");
  if (slashParts.length < 2) {
    core.warning(`Invalid import spec format: ${importSpec}`);
    return null;
  }

  const owner = slashParts[0];
  const repo = slashParts[1];

  // Check if this is a local import (starts with . or doesn't have owner/repo format)
  if (owner.startsWith(".") || owner.includes("github/workflows")) {
    core.info("Import is local, skipping remote .github folder merge");
    return null;
  }

  core.info(`Parsed: owner=${owner}, repo=${repo}, ref=${ref}`);
  return { owner, repo, ref };
}

/**
 * Check if a path exists
 * @param {string} filePath - Path to check
 * @returns {boolean}
 */
function pathExists(filePath) {
  try {
    fs.accessSync(filePath, fs.constants.F_OK);
    return true;
  } catch {
    return false;
  }
}

function withPinnedSubdirectory(parentDirectory, relativePath, operation) {
  const components = relativePath.split(path.sep).filter(Boolean);
  if (components.length === 0) return operation(parentDirectory);

  const [component, ...remaining] = components;
  const directoryPath = path.join(parentDirectory, component);
  const expected = fs.lstatSync(directoryPath);
  if (expected.isSymbolicLink() || !expected.isDirectory()) {
    throw new Error(`${ERR_VALIDATION}: Source path is not a regular directory: ${directoryPath}`);
  }

  const fd = fs.openSync(directoryPath, DIRECTORY_OPEN_FLAGS);
  try {
    const opened = fs.fstatSync(fd);
    if (!opened.isDirectory() || opened.dev !== expected.dev || opened.ino !== expected.ino) {
      throw new Error(`${ERR_VALIDATION}: Source directory changed while opening: ${directoryPath}`);
    }
    return withPinnedSubdirectory(`/proc/self/fd/${fd}`, remaining.join(path.sep), operation);
  } finally {
    fs.closeSync(fd);
  }
}

function getAllFilesAt(dir, relativeDir = "") {
  const files = [];
  let items;
  try {
    items = fs.readdirSync(dir);
  } catch (err) {
    throw new Error(`${ERR_SYSTEM}: Failed to read directory ${dir}: ${getErrorMessage(err)}`, { cause: err });
  }

  for (const item of items) {
    validateSafePath(item, dir, "directory item");
    const fullPath = path.join(dir, item);
    let stat;
    try {
      stat = fs.lstatSync(fullPath);
    } catch (err) {
      throw new Error(`${ERR_SYSTEM}: Failed to inspect path ${fullPath}: ${getErrorMessage(err)}`, { cause: err });
    }

    const relativePath = path.join(relativeDir, item);
    if (stat.isSymbolicLink()) {
      core.warning(`Skipping symbolic link in imported .github folder: ${relativePath}`);
    } else if (stat.isDirectory()) {
      files.push(...withPinnedSubdirectory(dir, item, childDir => getAllFilesAt(childDir, relativePath)));
    } else if (stat.isFile()) {
      files.push(relativePath);
    } else {
      core.warning(`Skipping non-regular file in imported .github folder: ${relativePath}`);
    }
  }

  return files;
}

/**
 * Recursively get all files in a directory without following directory symlinks.
 * @param {string} dir - Directory to scan
 * @param {string} baseDir - Base directory for relative paths
 * @returns {string[]} Array of relative file paths
 */
function getAllFiles(dir, baseDir = dir) {
  return withGuardedDirectory(dir, false, sourceRoot => getAllFilesAt(sourceRoot, path.relative(baseDir, dir)));
}

function openRegularFileNoFollowAt(directory, name) {
  if (fs.constants.O_NOFOLLOW === undefined) {
    throw new Error(`${ERR_SYSTEM}: O_NOFOLLOW is not available on this platform`);
  }

  const filePath = path.join(directory, name);
  const expected = fs.lstatSync(filePath);
  if (expected.isSymbolicLink() || !expected.isFile()) {
    throw new Error(`${ERR_VALIDATION}: Not a regular file: ${filePath}`);
  }

  const fd = fs.openSync(filePath, FILE_OPEN_FLAGS);
  try {
    const opened = fs.fstatSync(fd);
    const current = fs.lstatSync(filePath);
    if (!opened.isFile() || opened.dev !== expected.dev || opened.ino !== expected.ino || current.dev !== opened.dev || current.ino !== opened.ino) {
      throw new Error(`${ERR_VALIDATION}: File changed while opening: ${filePath}`);
    }
    return { fd, stat: opened, filePath };
  } catch (error) {
    fs.closeSync(fd);
    throw error;
  }
}

function assertFileUnchanged(fd, expected) {
  const current = fs.fstatSync(fd);
  if (current.dev !== expected.dev || current.ino !== expected.ino || current.size !== expected.size || current.mtimeMs !== expected.mtimeMs || current.ctimeMs !== expected.ctimeMs) {
    throw new Error(`${ERR_VALIDATION}: File changed while reading`);
  }
}

function readExactAt(fd, buffer, length, position) {
  let offset = 0;
  while (offset < length) {
    const bytesRead = fs.readSync(fd, buffer, offset, length - offset, position + offset);
    if (bytesRead === 0) throw new Error(`${ERR_VALIDATION}: File changed while reading`);
    offset += bytesRead;
  }
}

function filesHaveSameContentsAt(sourceDirectory, sourceName, destDirectory, destName) {
  const source = openRegularFileNoFollowAt(sourceDirectory, sourceName);
  let destination;
  try {
    destination = openRegularFileNoFollowAt(destDirectory, destName);
    if (source.stat.size !== destination.stat.size) return false;

    const sourceBuffer = Buffer.allocUnsafe(READ_BUFFER_SIZE);
    const destinationBuffer = Buffer.allocUnsafe(READ_BUFFER_SIZE);
    let position = 0;
    while (position < source.stat.size) {
      const length = Math.min(READ_BUFFER_SIZE, source.stat.size - position);
      readExactAt(source.fd, sourceBuffer, length, position);
      readExactAt(destination.fd, destinationBuffer, length, position);
      if (!sourceBuffer.subarray(0, length).equals(destinationBuffer.subarray(0, length))) return false;
      position += length;
    }

    assertFileUnchanged(source.fd, source.stat);
    assertFileUnchanged(destination.fd, destination.stat);
    return true;
  } finally {
    fs.closeSync(source.fd);
    if (destination) fs.closeSync(destination.fd);
  }
}

function copyRegularFileNoFollowAt(sourceDirectory, sourceName, destDirectory, destName) {
  const source = openRegularFileNoFollowAt(sourceDirectory, sourceName);
  let tempDir;
  try {
    try {
      tempDir = fs.mkdtempSync(path.join(destDirectory, `.${destName}.merge-`));
    } catch (error) {
      throw new Error(`${ERR_SYSTEM}: Failed to create temporary copy directory for ${destName}: ${getErrorMessage(error)}`, { cause: error });
    }
    const tempFile = path.join(tempDir, "file");
    const destFd = fs.openSync(tempFile, fs.constants.O_WRONLY | fs.constants.O_CREAT | fs.constants.O_EXCL | fs.constants.O_NOFOLLOW, 0o600);
    try {
      const buffer = Buffer.allocUnsafe(READ_BUFFER_SIZE);
      let position = 0;
      while (position < source.stat.size) {
        const length = Math.min(READ_BUFFER_SIZE, source.stat.size - position);
        readExactAt(source.fd, buffer, length, position);
        let written = 0;
        while (written < length) {
          const count = fs.writeSync(destFd, buffer, written, length - written);
          if (count === 0) throw new Error(`${ERR_SYSTEM}: Could not complete file copy`);
          written += count;
        }
        position += length;
      }
      assertFileUnchanged(source.fd, source.stat);
      try {
        fs.fchmodSync(destFd, source.stat.mode & 0o777);
      } catch (error) {
        throw new Error(`${ERR_SYSTEM}: Failed to preserve file permissions for ${destName}: ${getErrorMessage(error)}`, { cause: error });
      }
    } finally {
      fs.closeSync(destFd);
    }

    fs.linkSync(tempFile, path.join(destDirectory, destName));
  } finally {
    fs.closeSync(source.fd);
    if (tempDir) {
      try {
        fs.rmSync(tempDir, { recursive: true, force: true });
      } catch (error) {
        throw new Error(`${ERR_SYSTEM}: Failed to clean temporary copy directory for ${destName}: ${getErrorMessage(error)}`, { cause: error });
      }
    }
  }
}

/**
 * Validate that a string only contains safe characters for git operations
 * @param {string} value - Value to validate
 * @param {string} name - Name of the parameter (for error messages)
 * @throws {Error} If value contains unsafe characters
 */
function validateGitParameter(value, name) {
  // Allow alphanumeric, hyphens, underscores, dots, and forward slashes
  // This is safe for git owner/repo/ref names
  const safePattern = /^[a-zA-Z0-9._/-]+$/;
  if (!safePattern.test(value)) {
    throw new Error(`${ERR_VALIDATION}: Invalid ${name}: contains unsafe characters. Only alphanumeric, hyphens, underscores, dots, and forward slashes are allowed.`);
  }
}

/**
 * Validate path to prevent path traversal attacks
 * @param {string} userPath - Path component from user input
 * @param {string} basePath - Base path that result must be within
 * @param {string} name - Name of the parameter (for error messages)
 * @throws {Error} If path attempts to traverse outside base path
 */
function validateSafePath(userPath, basePath, name) {
  // Reject paths with null bytes
  if (userPath.includes("\0")) {
    throw new Error(`${ERR_VALIDATION}: Invalid ${name}: contains null bytes`);
  }

  // Reject paths that attempt to traverse up (..)
  if (userPath.includes("..")) {
    throw new Error(`${ERR_VALIDATION}: Invalid ${name}: path traversal detected`);
  }

  // Resolve the full path and ensure it's within the base path
  const resolvedPath = path.resolve(basePath, userPath);
  const resolvedBase = path.resolve(basePath);

  if (!resolvedPath.startsWith(resolvedBase + path.sep) && resolvedPath !== resolvedBase) {
    throw new Error(`${ERR_VALIDATION}: Invalid ${name}: path escapes base directory`);
  }

  return resolvedPath;
}

/**
 * Sparse checkout the .github folder from a remote repository
 * @deprecated This function is no longer used. The compiler now generates actions/checkout steps
 * that checkout repositories into .github/aw/imports/ (relative to GITHUB_WORKSPACE), and mergeRepositoryGithubFolder uses those.
 * @param {string} owner - Repository owner
 * @param {string} repo - Repository name
 * @param {string} ref - Git reference (branch, tag, or SHA)
 * @param {string} tempDir - Temporary directory for checkout
 */
function sparseCheckoutGithubFolder(owner, repo, ref, tempDir) {
  core.info(`Performing sparse checkout of .github folder from ${owner}/${repo}@${ref}`);

  // Validate inputs to prevent command injection
  validateGitParameter(owner, "owner");
  validateGitParameter(repo, "repo");
  validateGitParameter(ref, "ref");

  const serverUrl = process.env.GITHUB_SERVER_URL || "https://github.com";
  const repoUrl = `${serverUrl}/${owner}/${repo}.git`;

  try {
    // Initialize git repository
    execFileSync("git", ["init"], { cwd: tempDir, stdio: "pipe", timeout: GIT_COMMAND_TIMEOUT_MS });
    core.info("Initialized temporary git repository");

    // Configure sparse checkout
    execFileSync("git", ["config", "core.sparseCheckout", "true"], { cwd: tempDir, stdio: "pipe", timeout: GIT_COMMAND_TIMEOUT_MS });
    core.info("Enabled sparse checkout");

    // Set sparse checkout pattern to only include .github folder
    const sparseCheckoutFile = path.join(tempDir, ".git", "info", "sparse-checkout");
    fs.writeFileSync(sparseCheckoutFile, ".github/\n");
    core.info("Configured sparse checkout pattern: .github/");

    // Add remote - using execFileSync prevents shell injection
    execFileSync("git", ["remote", "add", "origin", repoUrl], { cwd: tempDir, stdio: "pipe", timeout: GIT_COMMAND_TIMEOUT_MS });
    core.info(`Added remote: ${repoUrl}`);

    // Fetch and checkout - using execFileSync with validated ref
    core.info(`Fetching ref: ${ref}`);
    execFileSync("git", ["fetch", "--depth", "1", "origin", ref], { cwd: tempDir, stdio: "pipe", timeout: GIT_COMMAND_TIMEOUT_MS });

    core.info("Checking out .github folder");
    execFileSync("git", ["checkout", "FETCH_HEAD"], { cwd: tempDir, stdio: "pipe", timeout: GIT_COMMAND_TIMEOUT_MS });

    core.info("Sparse checkout completed successfully");
  } catch (error) {
    throw new Error(`${ERR_PARSE}: Sparse checkout failed: ${getErrorMessage(error)}`, { cause: error });
  }
}

/**
 * Merge .github folder from source to destination, failing on conflicts
 * Only copies files from specific subfolders: agents, skills, prompts, instructions, plugins
 * @param {string} sourcePath - Source .github folder path
 * @param {string} destPath - Destination .github folder path
 * @returns {{merged: number, conflicts: string[]}}
 */
function mergeGithubFolder(sourcePath, destPath) {
  core.info(`Merging .github folder from ${sourcePath} to ${destPath}`);

  if (process.platform !== "linux") {
    throw new Error(`${ERR_SYSTEM}: Remote .github imports require Linux descriptor-relative file access`);
  }
  return withGuardedDirectory(sourcePath, false, sourceRoot => mergeGithubFolderAt(sourceRoot, destPath));
}

function mergeGithubFolderAt(sourceRoot, destPath) {
  const conflicts = [];
  let mergedCount = 0;

  // Only copy files from these specific subfolders
  const allowedSubfolders = ["agents", "skills", "prompts", "instructions", "plugins"];

  // Get all files from source .github folder
  const sourceFiles = getAllFilesAt(sourceRoot);
  core.info(`Found ${sourceFiles.length} files in source .github folder`);

  for (const relativePath of sourceFiles) {
    // Validate relative path to prevent path traversal
    validateSafePath(relativePath, sourceRoot, "relative file path");

    // Check if the file is in one of the allowed subfolders
    const pathParts = relativePath.split(path.sep);
    const topLevelFolder = pathParts[0];

    if (!allowedSubfolders.includes(topLevelFolder)) {
      core.info(`Skipping file outside allowed subfolders: ${relativePath}`);
      continue;
    }

    const sourceDirectoryPath = path.dirname(relativePath);
    const sourceName = path.basename(relativePath);
    const destinationDirectoryPath = path.join(destPath, sourceDirectoryPath);
    withPinnedSubdirectory(sourceRoot, sourceDirectoryPath, sourceDirectory => {
      withGuardedDirectory(
        destinationDirectoryPath,
        true,
        destinationDirectory => {
          const destinationPath = path.join(destinationDirectory, sourceName);
          let destinationExists = false;
          try {
            fs.lstatSync(destinationPath);
            destinationExists = true;
          } catch (err) {
            if (!err || typeof err !== "object" || Reflect.get(err, "code") !== "ENOENT") throw err;
          }

          if (destinationExists) {
            let same;
            try {
              same = filesHaveSameContentsAt(sourceDirectory, sourceName, destinationDirectory, sourceName);
            } catch (err) {
              throw new Error(`${ERR_SYSTEM}: Failed to read file for merge conflict detection: ${getErrorMessage(err)}`, { cause: err });
            }
            if (!same) {
              conflicts.push(relativePath);
              core.error(`Conflict detected: ${relativePath}`);
            } else {
              core.info(`File already exists with same content: ${relativePath}`);
            }
            return;
          }

          try {
            copyRegularFileNoFollowAt(sourceDirectory, sourceName, destinationDirectory, sourceName);
            mergedCount++;
            core.info(`Merged file: ${relativePath}`);
          } catch (err) {
            if (!err || typeof err !== "object" || Reflect.get(err, "code") !== "EEXIST") {
              throw new Error(`${ERR_SYSTEM}: Failed to copy file ${relativePath}: ${getErrorMessage(err)}`, { cause: err });
            }
            try {
              if (filesHaveSameContentsAt(sourceDirectory, sourceName, destinationDirectory, sourceName)) {
                core.info(`File already exists with same content: ${relativePath}`);
              } else {
                conflicts.push(relativePath);
                core.error(`Conflict detected: ${relativePath}`);
              }
            } catch (compareError) {
              throw new Error(`${ERR_SYSTEM}: Failed to read file for merge conflict detection: ${getErrorMessage(compareError)}`, { cause: compareError });
            }
          }
        },
        0o755
      );
    });
  }

  return { merged: mergedCount, conflicts };
}

/**
 * Merge a repository's .github folder into the workspace using pre-checked-out folder
 * @param {string} owner - Repository owner
 * @param {string} repo - Repository name
 * @param {string} ref - Git reference
 * @param {string} workspace - Workspace path
 */
async function mergeRepositoryGithubFolder(owner, repo, ref, workspace) {
  core.info(`Merging .github folder from ${owner}/${repo}@${ref} into workspace`);

  // Calculate the pre-checked-out folder path
  // This matches the format generated by the compiler: .github/aw/imports/<owner>-<repo>-<sanitized-ref>
  // The path is relative to GITHUB_WORKSPACE, so we need to resolve it
  const sanitizedRef = ref.replace(/\//g, "-").replace(/:/g, "-").replace(/\\/g, "-");
  const relativePath = `.github/aw/imports/${owner}-${repo}-${sanitizedRef}`;
  const checkoutPath = path.join(workspace, relativePath);

  core.info(`Looking for pre-checked-out repository at: ${checkoutPath}`);

  // Check if the pre-checked-out folder exists
  if (!pathExists(checkoutPath)) {
    throw new Error(`${ERR_SYSTEM}: Pre-checked-out repository not found at ${checkoutPath}. The actions/checkout step may have failed.`);
  }

  // Check if .github folder exists in the checked-out repository
  const sourceGithubFolder = path.join(checkoutPath, ".github");
  if (!pathExists(sourceGithubFolder)) {
    core.warning(`Remote repository ${owner}/${repo}@${ref} does not contain a .github folder`);
    return;
  }

  // Merge .github folder into current repository
  const destGithubFolder = path.join(workspace, ".github");

  // Ensure destination .github folder exists
  if (!pathExists(destGithubFolder)) {
    try {
      fs.mkdirSync(destGithubFolder, { recursive: true });
    } catch (err) {
      throw new Error(`${ERR_SYSTEM}: Failed to create directory ${destGithubFolder}: ${getErrorMessage(err)}`, { cause: err });
    }
    core.info("Created .github folder in workspace");
  }

  const { merged, conflicts } = mergeGithubFolder(sourceGithubFolder, destGithubFolder);

  // Report results
  if (conflicts.length > 0) {
    core.error(`Found ${conflicts.length} file conflicts:`);
    for (const conflict of conflicts) {
      core.error(`  - ${conflict}`);
    }
    throw new Error(`${ERR_VALIDATION}: Cannot merge .github folder from ${owner}/${repo}@${ref}: ${conflicts.length} file(s) conflict with existing files`);
  }

  if (merged > 0) {
    core.info(`Successfully merged ${merged} file(s) from ${owner}/${repo}@${ref}`);
  } else {
    core.info("No new files to merge");
  }
}

/**
 * Main execution
 */
async function main() {
  try {
    core.info("Starting remote .github folder merge");

    // Check for repository imports (owner/repo@ref format - merge entire .github folder)
    const repositoryImportsEnv = process.env.GH_AW_REPOSITORY_IMPORTS;
    if (repositoryImportsEnv) {
      core.info(`Repository imports detected: ${repositoryImportsEnv}`);

      // Parse the JSON array of repository imports
      let repositoryImports;
      try {
        repositoryImports = JSON.parse(repositoryImportsEnv);
      } catch (error) {
        throw new Error(`${ERR_PARSE}: Failed to parse GH_AW_REPOSITORY_IMPORTS: ${getErrorMessage(error)}`, { cause: error });
      }

      if (!Array.isArray(repositoryImports)) {
        throw new Error(`${ERR_PARSE}: GH_AW_REPOSITORY_IMPORTS must be a JSON array`);
      }

      // Get workspace path
      const workspace = process.env.GITHUB_WORKSPACE;
      if (!workspace) {
        throw new Error(`${ERR_CONFIG}: GITHUB_WORKSPACE environment variable not set`);
      }

      // Process each repository import
      for (const repoImport of repositoryImports) {
        core.info(`Processing repository import: ${repoImport}`);

        const parsed = parseAgentImportSpec(repoImport);
        if (!parsed) {
          core.warning(`Skipping invalid repository import: ${repoImport}`);
          continue;
        }

        const { owner, repo, ref } = parsed;
        await mergeRepositoryGithubFolder(owner, repo, ref, workspace);
      }

      core.info("All repository imports processed successfully");
      return;
    }

    // Legacy path: Handle agent file imports (for backward compatibility)
    // Get agent file path from environment
    const agentFile = process.env.GH_AW_AGENT_FILE;
    if (!agentFile) {
      core.info("No GH_AW_AGENT_FILE or GH_AW_REPOSITORY_IMPORTS specified, skipping .github folder merge");
      return;
    }

    core.info(`Agent file: ${agentFile}`);

    // Get agent import specification
    const importSpec = process.env.GH_AW_AGENT_IMPORT_SPEC;
    if (!importSpec) {
      core.info("No GH_AW_AGENT_IMPORT_SPEC specified, assuming local agent");
      return;
    }

    core.info(`Agent import spec: ${importSpec}`);

    // Parse import specification
    const parsed = parseAgentImportSpec(importSpec);
    if (!parsed) {
      core.info("Agent is local or import spec is invalid, skipping remote merge");
      return;
    }

    const { owner, repo, ref } = parsed;
    core.info(`Remote agent detected: ${owner}/${repo}@${ref}`);

    // Get workspace path
    const workspace = process.env.GITHUB_WORKSPACE;
    if (!workspace) {
      throw new Error(`${ERR_CONFIG}: GITHUB_WORKSPACE environment variable not set`);
    }

    await mergeRepositoryGithubFolder(owner, repo, ref, workspace);

    core.info("Remote .github folder merge completed successfully");
  } catch (error) {
    const errorMessage = getErrorMessage(error);
    core.setFailed(`Failed to merge remote .github folder: ${errorMessage}`);
  }
}

// Run if executed directly (not imported)
if (require.main === module) {
  main().catch(err => {
    core.setFailed(err && err.stack ? err.stack : getErrorMessage(err));
  });
}

module.exports = {
  parseAgentImportSpec,
  pathExists,
  getAllFiles,
  sparseCheckoutGithubFolder,
  mergeGithubFolder,
  mergeRepositoryGithubFolder,
  main,
};
