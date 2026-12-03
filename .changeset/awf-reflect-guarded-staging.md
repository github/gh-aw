---
"gh-aw": patch
---

Stage the AWF reflect payload with symlink-safe I/O. The host-side summary step now reads one guarded snapshot of the sandbox-written `awf-reflect.json`, refusing symlinks and hard links, and writes it to the firewall artifact path without following a symlinked destination or parent directory.
