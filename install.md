# Repository Setup for Agentic Workflows

This prompt guides you, a coding agent, to configure a repository for **GitHub Agentic Workflows (gh-aw)**.

## Your Task

Configure this repository to use agentic workflows by:

1. Installing the gh-aw CLI extension
2. Running the initialization command
3. Committing and pushing the changes

## Step 1: Install the gh-aw CLI Extension with Bash

Follow the [Bash installation steps](.github/aw/cli-commands.md#install-the-gh-aw-extension).
In Codespaces, this installs the public release without sending the SAML-scoped
token or changing `gh` authentication.
Continue to Step 2 only after `gh aw version` reports a version.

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

If `gh aw version` reports an unknown command, check `gh --version` and
`gh extension list`. If the installer failed, use its error to diagnose the
failure before retrying. Do not bypass checksum verification.

### Missing authentication

- **Issue**: GitHub API rate limit or authentication errors
- **Solution**: Ensure GitHub CLI is authenticated with `gh auth status`

### Permission errors

The installer needs write access to `~/.local/share/gh/extensions/gh-aw/`.
If the sandbox denies access, stop and report the blocked path. Do not retry
with elevated privileges.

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
