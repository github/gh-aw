---
"gh-aw": major
---

Make Cursor and Kiro vendor network access opt-in.

**⚠️ Breaking Change**: Cursor and Kiro API, authentication, and CLI download
hosts are no longer included in engine defaults.

**Migration guide:** Append the appropriate vendor set to the existing
`network.allowed` list in every workflow that imports one of these engines.
Preserve `defaults` and all other existing ecosystems and hosts. If no list
exists, create one that retains the `defaults` baseline:

```yaml
network:
  allowed: [defaults, cursor-vendor] # Cursor
```

```yaml
network:
  allowed: [defaults, kiro-vendor] # Kiro
```

The vendor sets grant only the concrete hosts required by the corresponding
engine. This explicit opt-in replaces the previous default access; no
compatibility alias is available.
