---
"gh-aw": patch
---

The conclusion job no longer downloads the workflow metadata and work queue activation artifacts, or summarizes work queue activity, when the activation job was skipped. Runs that skip activation, such as a work queue dispatcher whose pool is not drained, no longer log "Artifact not found" or "Failed to summarize work queue activity" errors. When activation ran, a missing snapshot is still reported.
