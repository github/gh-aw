---
title: MCP Scripts
description: Define custom MCP tools inline as JavaScript or shell scripts with secret access, providing lightweight tool creation without external dependencies.
sidebar:
  order: 750
---

The [`mcp-scripts:`](/gh-aw/reference/glossary/#mcp-scripts) element allows you to define custom [MCP](/gh-aw/reference/glossary/#mcp-model-context-protocol) (Model Context Protocol) tools directly in your workflow [frontmatter](/gh-aw/reference/glossary/#frontmatter) using JavaScript, shell, Python, or Go. Tools are generated at runtime and run as an HTTP MCP server **on the GitHub Actions runner, outside the agent container**, which the agent reaches via `host.docker.internal`. This keeps tool execution isolated from the AI sandbox while still allowing controlled secret access. For authentication and method requirements, see [HTTP Transport Limits](#http-transport-limits).

> [!WARNING]
> **MCP Scripts run outside the agent sandbox and must only implement READ-ONLY operations.**
>
> Because MCP Scripts run on the runner host rather than in the isolated agent container, they can reach the runner's file system, network, and environment without sandbox constraints. **Write operations** (creating files, pushing commits, calling mutating APIs) bypass the audit trail and approval gates that protect your repository.
>
> - ✅ **Use MCP Scripts for**: reading data, querying APIs, fetching information, performing calculations.
> - ❌ **Do not use MCP Scripts for**: writing files, creating issues/PRs, modifying repository content, or any other mutating action.
>
> For write operations, use [Safe Output Jobs](/gh-aw/reference/safe-outputs/) or [Custom Safe Output Jobs](/gh-aw/reference/custom-safe-outputs/), which run in a separate, auditable step.

## Quick Start

```yaml wrap
mcp-scripts:
  greet-user:
    description: "Greet a user by name"
    inputs:
      name:
        type: string
        required: true
    script: |
      return { message: `Hello, ${name}!` };
```

The agent can now call `greet-user` with a `name` parameter.

## HTTP Transport Limits

Generated workflows create a per-run API key and configure the MCP gateway to send it verbatim in the `Authorization` header. The HTTP server requires `GH_AW_MCP_SCRIPTS_API_KEY` at startup and rejects MCP requests with missing or incorrect credentials with HTTP 401.

Requests with an `Origin` header return HTTP 403 before method or authentication checks. Without one, `GET /health` needs no authentication and `OPTIONS` returns HTTP 405.

Request bodies are limited to 1 MiB, including chunked uploads. Oversized requests return HTTP 413; malformed JSON returns HTTP 400. Headers and body uploads each have a 30-second timeout. The upload deadline does not limit tool execution time.

## Tool Definition

Each mcp-script tool requires a unique name and configuration:

```yaml wrap
mcp-scripts:
  tool-name:
    description: "What the tool does"  # Required
    inputs:                            # Optional parameters
      param1:
        type: string
        required: true
        description: "Parameter description"
      param2:
        type: number
        default: 10
    script: |                          # JavaScript implementation
      // Your code here
    env:                               # Environment variables
      API_KEY: "${{ secrets.API_KEY }}"
    timeout: 120                       # Optional: timeout in seconds (default: 60)
```

Each tool requires `description:` and exactly one of `script:`, `run:`, `py:`, or `go:`.

## JavaScript Tools (`script:`)

JavaScript tools wrap your `script:` in `async function execute(inputs)` with inputs destructured. Access secrets via `process.env`:

```yaml wrap
mcp-scripts:
  fetch-data:
    description: "Fetch data from API"
    inputs:
      endpoint:
        type: string
        required: true
    script: |
      const apiKey = process.env.API_KEY;
      const response = await fetch(`https://api.example.com/${endpoint}`, {
        headers: { Authorization: `Bearer ${apiKey}` }
      });
      return await response.json();
    env:
      API_KEY: "${{ secrets.API_KEY }}"
```

## Shell Tools (`run:`)

Shell scripts execute in bash with inputs as environment variables (e.g., `repo` → `INPUT_REPO`):

```yaml wrap
mcp-scripts:
  list-prs:
    description: "List pull requests"
    inputs:
      repo:
        type: string
        required: true
      state:
        type: string
        default: "open"
    run: |
      gh pr list --repo "$INPUT_REPO" --state "$INPUT_STATE" --json number,title
    env:
      GH_TOKEN: "${{ secrets.GITHUB_TOKEN }}"
```

**Shared gh CLI Tool**: Import `shared/gh.md` for a reusable gh tool that accepts any CLI command via args parameter.

## Python Tools (`py:`)

Python tools execute using `python3` with inputs available as a dictionary. Access inputs via `inputs.get('name')`, secrets via `os.environ`, and return results by printing JSON to stdout:

```yaml wrap
mcp-scripts:
  analyze-data:
    description: "Analyze data with Python"
    inputs:
      numbers:
        type: string
        description: "Comma-separated numbers"
        required: true
    py: |
      import json

      numbers = [float(x) for x in inputs.get('numbers', '').split(',') if x.strip()]
      print(json.dumps({"count": len(numbers), "sum": sum(numbers)}))
```

Python 3.10+ is available with standard library modules. For third-party packages, use the `dependencies:` field with exact version pins (for example, `requests==2.32.3`) so gh-aw installs them before first tool invocation.

## Go Tools (`go:`)

Go tools execute using `go run` with inputs provided as a `map[string]any` parsed from stdin. Standard library imports (`encoding/json`, `fmt`, `io`, `os`) are automatically included:

```yaml wrap
mcp-scripts:
  calculate:
    description: "Perform calculations with Go"
    inputs:
      a:
        type: number
        required: true
      b:
        type: number
        required: true
    go: |
      a := inputs["a"].(float64)
      b := inputs["b"].(float64)
      result := map[string]any{
          "sum": a + b,
          "product": a * b,
      }
      json.NewEncoder(os.Stdout).Encode(result)
```

Your code receives `inputs map[string]any` from stdin, writes JSON to stdout, and is wrapped in a `package main` with a generated `main()`. Read secrets via `os.Getenv("VAR_NAME")` (see [Environment Variables](#environment-variables-env)).

## Input Parameters

Define typed parameters with validation:

```yaml wrap
mcp-scripts:
  example-tool:
    description: "Example with array and enum inputs"
    inputs:
      args:
        type: array
        items:
          type: string
        description: "An array of argument strings"
      choice-param:
        type: string
        enum: ["option1", "option2", "option3"]
        description: "Limited to specific values"
```

An `items: { type: ... }` declaration on an `array` parameter validates every element.
Supported item types are `string`, `number`, `boolean`, `array`, and `object`; only `type` is allowed.
Omitting `items` leaves element types unrestricted.

## Timeout Configuration

Set `timeout:` (in seconds, default 60) to bound a tool's execution. It is enforced for shell (`run:`) and Python (`py:`) tools; JavaScript (`script:`) tools run in-process without timeout enforcement.

## Environment Variables (`env:`)

Pass secrets and configuration via `env:` (available in JavaScript via `process.env`, shell via `$VAR_NAME`). Secrets using `${{ secrets.* }}` are masked in logs.

Each invocation receives only its own declared bindings. Tools can reuse a name such as `API_KEY` with different secrets without exposing each other's values. The compiler maps each binding to a distinct server-side transport name that handlers never see, and bindings reach only the server startup step, not the agent or gateway.

Handlers also retain ordinary runtime variables: `PATH`, `HOME`, `TMPDIR`, `TMP`, `TEMP`, `LANG`, `LC_ALL`, `LC_CTYPE`, `TZ`, `GITHUB_WORKSPACE`, `RUNNER_TEMP`, `GOROOT`, `GOPATH`, `GOCACHE`, and `GOMODCACHE`. Other ambient variables, including job-level credentials and interpreter startup options, are not inherited.

**Compatibility change:** handlers no longer inherit ambient proxy, TLS, registry, or GitHub metadata configuration. Variables such as `HTTPS_PROXY`, `NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `PYTHONPATH`, `PIP_INDEX_URL`, `NPM_CONFIG_REGISTRY`, `GOPROXY`, `GITHUB_REPOSITORY`, `GITHUB_SERVER_URL`, `GITHUB_API_URL`, and `GITHUB_RUN_ID` require explicit entries in each tool's `env:` block. For example:

```aw wrap
mcp-scripts:
  corporate-fetch:
    description: "Read an internal endpoint"
    script: |
      return await (await fetch("https://service.example.com/status")).json();
    env:
      NODE_EXTRA_CA_CERTS: "/etc/company-ca.pem"
      GITHUB_REPOSITORY: "${{ github.repository }}"
```

Dependency installers use a separate allowlist, never tool bindings or server credentials. In addition to ordinary runtime variables, they retain these ambient installer settings:

| Configuration | Variables |
| --- | --- |
| Proxy | `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY`, and their lowercase equivalents |
| Registry | `PIP_INDEX_URL`, `PIP_EXTRA_INDEX_URL`, `NPM_CONFIG_REGISTRY`, `npm_config_registry`, `GOPROXY` |
| CA paths | `NODE_EXTRA_CA_CERTS`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, `REQUESTS_CA_BUNDLE`, `CURL_CA_BUNDLE`, `PIP_CERT`, `NPM_CONFIG_CAFILE`, `npm_config_cafile` |

Installer URLs must use HTTP or HTTPS (proxies also support SOCKS5 and SOCKS5H), without userinfo, query strings, or fragments. `PIP_EXTRA_INDEX_URL` accepts space-separated URLs; `GOPROXY` accepts comma- or pipe-separated URLs and `direct`/`off`. Unsafe or malformed settings fail installation with a diagnostic naming only the variable, not its value. All forwarded settings must be non-secret; URL validation cannot identify arbitrary credentials embedded in endpoint paths. Credential-bearing URLs and credential-file overrides such as `PIP_CONFIG_FILE` or `NPM_CONFIG_USERCONFIG` are not supported by this environment forwarding mechanism.

Recompile existing workflows to generate the per-tool transport bindings. Environment filtering is not a filesystem or network sandbox: trusted tools still run on the runner host and must not inspect other processes or credential files.

## Large Output Handling

When output exceeds 500 characters, it's saved to a file. The agent receives the file path, size, and JSON schema preview (if applicable).

## Importing MCP Scripts

Import tools from shared workflows using `imports:`. Local tool definitions override imported ones on name conflicts:

```yaml wrap
imports:
  - shared/github-tools.md
```

## Security Considerations

Tools run on the runner host, outside the agent container. They can reach the runner's file system and environment, but only declared `env:` bindings are forwarded, each tool runs in a separate process, and only predefined tools are exposed to agents. Large outputs are saved to files.

Arguments are withheld from server logs, step summaries, and recent-tool-call diagnostics. Output payloads and error details are withheld from server logs because they may echo arguments. Handlers still receive the original inputs, and tool responses are unchanged. Do not return secrets to the agent.

## Troubleshooting

- **Tool Not Found**: The agent's tool name must exactly match the `mcp-scripts:` key (case-sensitive). Compare the agent's tool list in the run logs with your frontmatter.
- **Script Errors**: Check the tool's error response. The `MCP Scripts` step logs tool names and status but redacts payloads and error details.
- **Secret Not Available**: Confirm the secret in `env:` (for example `${{ secrets.API_KEY }}`) exists at repository or organization level under **Settings > Secrets and variables > Actions**, with an exact name match.
- **Large Output**: If the agent's response looks truncated, read the file path it received (see [Large Output Handling](#large-output-handling)).

## Learn More

- [MCP Scripts Specification](/gh-aw/specs/mcp-scripts-specification/) - Formal W3C-style specification
- [Tools](/gh-aw/reference/tools/) - Other tool configuration options
- [Imports](/gh-aw/reference/imports/) - Importing shared workflows
- [Safe Outputs](/gh-aw/reference/safe-outputs/) - Automated post-workflow actions
- [MCPs](/gh-aw/guides/mcps/) - External MCP server integration
- [Custom Safe Output Jobs](/gh-aw/reference/custom-safe-outputs/) - Post-workflow custom jobs
