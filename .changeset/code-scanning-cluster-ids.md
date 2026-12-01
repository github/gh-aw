---
"gh-aw": patch
---

Code scanning fixer Work and pull request markers now use versioned cluster IDs such as `code-scanning-cluster-v1-<sha256>` instead of Base64 keys that secret scanning flagged as passwords. Queued Work and open pull requests that still carry the earlier keys keep blocking their cluster.
