---
title: Network Configuration Guide
description: Common network configurations for package registries, CDNs, and development tools
sidebar:
  order: 450
---

Practical examples for configuring network access in GitHub Agentic Workflows while maintaining security.

## Quick Start

Configure network access by adding ecosystem identifiers to the `network.allowed` list. Always include `defaults` for basic infrastructure:

```yaml
network:
  allowed:
    - defaults      # Required: Basic infrastructure
    - python        # PyPI, conda (for Python projects)
    - node          # npm, yarn, pnpm (for Node.js projects)
    - go            # Go module proxy (for Go projects)
    - containers    # Docker Hub, GHCR (for container projects)
```

## Available Ecosystems

See the [Ecosystem Identifiers reference](/gh-aw/reference/network/#ecosystem-identifiers) for each identifier's domains. The source is [`ecosystem_domains.json`](https://github.com/github/gh-aw/blob/main/pkg/workflow/data/ecosystem_domains.json).

## Common Configuration Patterns

| Project type | `network.allowed` |
|---|---|
| Python with containers | `defaults`, `python`, `containers` |
| Full-stack web development | `defaults`, `node`, `playwright`, `github` |
| DevOps automation | `defaults`, `terraform`, `containers`, `github` |

## Custom Domains

Add specific domains for your services. Both base domains and wildcard patterns are supported:

```yaml
network:
  allowed:
    - defaults
    - python
    - "api.example.com"        # Matches api.example.com and subdomains
    - "*.cdn.example.com"      # Wildcard: matches any subdomain of cdn.example.com
```

**Wildcards:** `*.example.com` matches `sub.example.com`, `deep.nested.example.com`, and `example.com`. Only one leading wildcard is supported, so `*.*.example.com` is invalid.

> [!TIP]
> A bare `example.com` already matches subdomains. Use a wildcard only to document that subdomain access is intended.

## Protocol-Specific Filtering

Restrict domains to specific protocols for enhanced security (Copilot engine with AWF firewall):

```yaml
engine: copilot
network:
  allowed:
    - defaults
    - "https://secure.api.example.com"   # HTTPS-only
    - "http://legacy.internal.com"       # HTTP-only
    - "example.org"                      # Both protocols (default)
sandbox:
  agent: awf  # Firewall enabled
```

**Validation:** Invalid protocols (e.g., `ftp://`) are rejected at compile time.

See [Network Permissions - Protocol-Specific Filtering](/gh-aw/reference/network/#protocol-specific-domain-filtering) for complete details.

## Strict Mode and Ecosystem Identifiers

[Strict mode](/gh-aw/reference/frontmatter/#strict-mode-strict) is on by default. Individual domains (including ecosystem members such as `pypi.org`) and custom hostnames are allowed. An ecosystem identifier such as `python` can grant access to more hosts. Only the catch-all `*` is rejected. See [Wildcard Domain Patterns](/gh-aw/reference/network/#wildcard-domain-patterns) and [Strict Mode Validation](/gh-aw/reference/network/#strict-mode-validation).

**Security Note:** Custom domains bypass ecosystem validation, so review each hostname before adding it to `network.allowed`.

## Security Best Practices

1. **Start minimal and add incrementally** - Begin with `defaults` and add only the domains or ecosystems you use, as firewall denials require
2. **Review ecosystem identifiers** - They can allow more hosts than individual domains

## Troubleshooting Firewall Blocking

View firewall activity with `gh aw logs --run-id <run-id>` to identify blocked domains:

```text
🔥 Firewall Log Analysis
Blocked Domains:
  ✗ registry.npmjs.org:443 (3 requests)
  ✗ pypi.org:443 (2 requests)
```

Common mappings: npm/Node.js → `node`, PyPI/Python → `python`, Docker → `containers`, Go modules → `go`.

## Advanced Options

Disable all external network access (engine communication still allowed):

```yaml
network: {}
```

## Learn More

- [Network Permissions Reference](/gh-aw/reference/network/) - Complete network configuration reference
- [Runner HTTP proxy settings](/gh-aw/reference/self-hosted-runners/#runner-http-proxy-settings) - Proxy configuration for self-hosted runners
- [Playwright Reference](/gh-aw/reference/playwright/) - Browser automation and network requirements
- [Security Guide](/gh-aw/introduction/architecture/) - Security best practices
- [Troubleshooting](/gh-aw/troubleshooting/common-issues/) - Common issues and solutions
