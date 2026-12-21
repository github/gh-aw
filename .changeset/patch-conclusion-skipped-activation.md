---
"gh-aw": patch
---

The conclusion job no longer downloads the workflow metadata and work queue activation artifacts when the activation job was skipped, and it summarizes work queue activity only when the activation snapshot was downloaded. Runs that skip activation, such as a work queue dispatcher whose pool is not drained, no longer log "Artifact not found" or "Failed to summarize work queue activity" errors.
