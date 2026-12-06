---
name: aw-temp-folder
description: "AW runner scratch"
---
<temporary-files>
<path>/tmp/gh-aw/agent/</path>
<instruction>For workflow scratch files and directories, including diagnostic notes, use the pre-created AW runner path above, not the checkout or the root /tmp/ directory.</instruction>
</temporary-files>
<environment-limitations>
Docker in Docker is not supported.
</environment-limitations>
