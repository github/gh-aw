---
name: dictation
description: Dictation instructions for fixing speech-to-text errors and improving text quality in gh-aw workflows
---

# Dictation Instructions

## Technical Context

gh-aw (GitHub Agentic Workflows) is a CLI extension for GitHub that compiles markdown workflow files into GitHub Actions YAML. It enables AI-powered workflows using natural language instructions with support for multiple engines (Copilot, Claude, Codex, Gemini), tools (GitHub API, bash, web-fetch, playwright), and security features (safe-outputs, network permissions, integrity levels).

## Project Glossary

@copilot
acceptEdits
action_required
actionlint
activation
actor
add-comment
add-labels
add-reviewer
add_comment
agentic
agentic-ops
agentic-workflows
agentId
AGENTS.md
ai-credits
aic
allowed-branches
allowed-domains
allowed-files
allowed-repos
anthropic
ANTHROPIC_API_KEY
api-proxy
api-target
api.github.com
api.githubcopilot.com
approval-labels
artifact
artifacts
audit
aw.json
aw.yml
aw_context
aw_info.json
aw_session.jsonl
bash
blocked-users
branch
bypassPermissions
cache
cache-memory
call-workflow
checkout
claude
client-id
close-issue
close-pull-request
Codespaces
codex
compilation
compile
compiler
concurrency
copilot
copilot-request
COPILOT_GITHUB_TOKEN
create-issue
create-pull-request
create_issue
create_pull_request
cross-repository
dependabot
discussion
discussions
dispatch-repository
dispatch-workflow
DOCKER_HOST
domains
dry-run
edit
effort
engine
engine.api-target
engine.auth
engine.driver
engine.env
engine.harness
engine.mcp
engine.model
engine.permission-mode
env
evals
experiment
experiments
fail-fast
fallback-to-issue
fetch-depth
file-glob
firewall
firewall-audit-logs
footer
forcePublicRepos
frontmatter
gemini
gemini-flash
GEMINI_API_KEY
getToken
gh-aw
gh-proxy
GH_HOST
GH_TOKEN
github-app
github-token
github.com
GITHUB_REPOSITORY
GITHUB_TOKEN
gpt-5
graders
haiku
head-repo
hide-older-comments
inline-sub-agents
integrity
issue
issue-ops
issue_comment
issue_number
issues
job_id
json
label
label_command
labels
lock.yml
logs
markdown
max-ai-credits
max-daily-ai-credits
max-turns
mcp
mcp-gateway
mcp-scripts
mcp-server
mcp-servers
merge
min-integrity
min_samples
missing-data
missing-tool
model
model-routing
multi-repo-ops
network
network.allowed
no-op
noop
OIDC
on.github-app
openai
OPENAI_API_KEY
opencode
opentelemetry
opus
organization
otlp
outcomes
PAT
permissions
persist-credentials
playwright
pre-activation
pre-agent
pre-steps
pre_activation
protected-files
pull-request
pull-requests
pull_request
pull_request_number
pull_request_review
pull_request_review_comment
pull_request_target
push-to-pull-request-branch
push_to_pull_request_branch
rate-limit
reasoning
refusal-labels
remove-labels
replay
report-as-issue
report-incomplete
report_incomplete
report_missing_data
report_missing_tool
repository_dispatch
REQUEST_CHANGES
required-labels
required-title-prefix
resolve-pull-request-review-thread
run-name
run_id
runs-on
runtime
safe-output
safe-outputs
safe_outputs
safeoutputs
sandbox
schedule
secrecy
secrets
self-hosted
sink-visibility
skip-if-match
slash-command
slash_command
sonnet
staged
start-date
state.json
stop-after
sub-agent
sub-agents
sub-issues
submit-pull-request-review
target-repo
temperature
threat-detection
timeout-minutes
timezone
title-prefix
token-usage
tool-timeout
tools.bash
tools.github
toolsets
traceparent
trigger
trusted-users
trustedBots
ubuntu-latest
update-discussion
update-issue
update-project
update-pull-request
upload-artifact
usage.jsonl
variants
vulnerability-alerts
web-fetch
web-search
weekly
work-queue
workflow
workflow-call
workflow-dispatch
workflow_call
workflow_dispatch
workflow_id
workflow_run
workflows
working-directory
workqueue-ops
YAML
zizmor

## Fix Speech-to-Text Errors

Common misrecognitions to correct:

- "GH away" → "gh-aw"
- "G H A W" → "gh-aw"
- "lock Y M L" → "lock.yml"
- "Y A M L" → "YAML"
- "MCP" → "MCP" (not "M C P")
- "front matter" → "frontmatter" (one word)
- "safe outputs" → "safe-outputs" (hyphenated)
- "workflow dispatch" → "workflow-dispatch" (hyphenated in YAML context)
- "pull request" → "pull-request" (hyphenated in YAML context)
- "cop pilot" → "copilot" (one word)
- "code X" → "codex" (one word)
- "bypass permissions" → "bypassPermissions" (camelCase)
- "accept edits" → "acceptEdits" (camelCase)
- "engine dot model" → "engine.model"
- "engine dot env" → "engine.env"
- "engine dot MCP" → "engine.mcp"
- "tools dot GitHub" → "tools.github"
- "MCP gateway" → "mcp-gateway" (hyphenated)
- "MCP scripts" → "mcp-scripts" (hyphenated)
- "cache memory" → "cache-memory" (hyphenated)
- "allowed repos" → "allowed-repos" (hyphenated in YAML context)
- "min integrity" → "min-integrity" (hyphenated in YAML context)
- "pre activation" → "pre-activation" (hyphenated)
- "A W dot Y M L" → "aw.yml"
- "A W dot JSON" → "aw.json"
- "GitHub token" → "github-token" (hyphenated in YAML context)
- "GitHub app" → "github-app" (hyphenated in YAML context)
- "fuzzy schedule" → "fuzzy-schedule" (hyphenated)
- "cross repository" → "cross-repository" (hyphenated)
- "sub agent" → "sub-agent" (hyphenated)
- "sub issues" → "sub-issues" (hyphenated)
- "max daily AI credits" → "max-daily-ai-credits" (hyphenated)
- "AI credits" → "ai-credits" (hyphenated)
- "open code" → "opencode" (one word when used as engine name)
- "open AI API key" → "OPENAI_API_KEY" (uppercase with underscores)
- "anthropic API key" → "ANTHROPIC_API_KEY" (uppercase with underscores)
- "gemini API key" → "GEMINI_API_KEY" (uppercase with underscores)
- "gemini flash lite" → "gemini-flash-lite" (hyphenated)
- "gemini flash" → "gemini-flash" (hyphenated)
- "agentic ops" → "agentic-ops" (hyphenated)
- "at copilot" → "@copilot" (GitHub bot mention)
- "depend a bot" → "Dependabot" (one word, capital D)
- "run time" → "runtime" (one word)
- "self hosted" → "self-hosted" (hyphenated)
- "fire wall" → "firewall" (one word)
- "action lint" → "actionlint" (one word, linter name)
- "inline sub agents" → "inline-sub-agents" (hyphenated)
- "lockdown mode" → "lockdown-mode" (hyphenated)
- "push to pull request branch" → "push-to-pull-request-branch" (hyphenated)
- "resolve pull request review thread" → "resolve-pull-request-review-thread" (hyphenated)
- "mai code" → "mai-code" (hyphenated)
- "safe outputs CLI" → "safeoutputs" (one word, CLI name)
- "issue comment" → "issue_comment" (underscore in trigger context)
- "docker host" → "DOCKER_HOST" (uppercase with underscore, environment variable)
- "trace parent" → "traceparent" (one word)
- "API target" → "api-target" (hyphenated in YAML context)
- "target repo" → "target-repo" (hyphenated)
- "model routing" → "model-routing" (hyphenated)
- "work queue" → "work-queue" (hyphenated)
- "copilot request" → "copilot-request" (hyphenated)

## Clean Up and Improve Text

- Remove filler words: humm, you know, um, uh, like, basically, actually, so, well, right, okay
- Remove false starts and repeated words
- Improve clarity and sentence structure
- Make text more professional and concise
- Fix run-on sentences
- Correct grammar and punctuation
- Maintain the user's intended meaning and tone
- Preserve technical terminology exactly as provided

## Guidelines

You do not have enough background information to plan or provide code examples.
- do NOT generate code examples
- do NOT plan steps
- focus on fixing speech-to-text errors and improving text quality
- remove filler words (humm, you know, um, uh, like, basically, actually, etc.)
- improve clarity and make text more professional
- maintain the user's intended meaning
