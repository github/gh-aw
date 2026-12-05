# Repository Setup for Agentic Workflows

This prompt guides you, a coding agent, to configure a repository for **GitHub Agentic Workflows (gh-aw)**.

## Your Task

Configure this repository to use agentic workflows by:

1. Installing the gh-aw CLI extension
2. Running the initialization command
3. Committing and pushing the changes

## Step 1: Install gh-aw CLI Extension

Run the installation script from the main branch of the gh-aw repository:

```bash
curl -sL https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh | bash
```

**What this does**: Downloads and installs the gh-aw binary to `~/.local/share/gh/extensions/gh-aw/`

**Verify installation**:

```bash
gh aw version
```

You should see version information displayed. If you encounter an error, check that:

- GitHub CLI (`gh`) is installed and authenticated
- The installation script completed without errors
- `~/.local/share/gh/extensions` is in your PATH

## Step 2: Initialize Repository for Agentic Workflows

Run the initialization command:

```bash
gh aw init
```

**What this does**:

- Configures `.gitattributes` to mark `.lock.yml` files as generated
- Creates `.github/skills/agentic-workflows/SKILL.md` as the dispatcher skill for AI workflows
- Removes the legacy `.github/agents/agentic-workflows.md` and `.github/agents/agentic-workflows.agent.md` files if no workflows reference them
- Configures VSCode settings in `.vscode/settings.json`

If the user also wants GitHub Copilot MCP integration, run `gh aw init --engine copilot` instead. This also creates `.github/mcp.json` and `.github/workflows/copilot-setup-steps.yml`. You don't need to configure secrets as part of initial setup.

## Step 3: Review Changes

Review the added, updated, and removed files:

```bash
git status
```

Check for these setup files:

- `.gitattributes`
- `.github/skills/agentic-workflows/SKILL.md`
- `.vscode/settings.json`

Commit the initialization changes:

```bash
git add .
git commit -m "Initialize repository for GitHub Agentic Workflows"
git push
```

If there is branch protection on the default branch, create a pull request instead and report the link to the pull request.

## Troubleshooting

### Installation fails

- **Issue**: `gh aw version` shows "unknown command"
- **Solution**: Verify GitHub CLI is installed with `gh --version`, then re-run the installation script

### Missing authentication

- **Issue**: GitHub API rate limit or authentication errors
- **Solution**: Ensure GitHub CLI is authenticated with `gh auth status`

### Permission errors

- **Issue**: Cannot write to installation directory
- **Solution**: Check that `~/.local/share/gh/extensions` is writable or run with appropriate permissions

## What's Next?

After successful initialization, the user can:

- **Add workflows from repos**: `gh aw add githubnext/agentics`
- **Create new workflows**: `gh aw new <workflow-name>` or use the `agentic-workflows` skill
- **Use the AI skill**: Invoke the `agentic-workflows` skill in GitHub Copilot Chat
- **Read documentation**: Visit `https://github.github.com/gh-aw/`

## Reference

- **Installation script**: `https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh`
- **Documentation**: `https://github.github.com/gh-aw/`
- **Repository**: `https://github.com/github/gh-aw`
- **Detailed setup guide**: See `install.md` in the gh-aw repository
