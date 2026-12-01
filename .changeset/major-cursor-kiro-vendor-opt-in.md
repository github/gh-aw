---
"gh-aw": major
---

Make Cursor and Kiro vendor network access opt-in.

**⚠️ Breaking Change**: Cursor and Kiro API, authentication, and CLI download
hosts are no longer included in engine defaults.

**Migration guide:** Add the appropriate vendor set to every workflow that
imports one of these engines:

```yaml
network:
  allowed: [cursor-vendor] # Cursor
```

```yaml
network:
  allowed: [kiro-vendor] # Kiro
```

The vendor sets grant only the concrete hosts required by the corresponding
engine. This explicit opt-in replaces the previous default access; no
compatibility alias is available.
