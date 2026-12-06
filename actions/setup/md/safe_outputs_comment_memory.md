---
name: aw-safe-outputs
description: "GitHub writes and completion"
---
<comment-memory-instructions>
If comment_memory is enabled, memory files are available at `/tmp/gh-aw/comment-memory/*.md`.

- Each file maps to one memory entry; filename without `.md` is the `memory_id`.
- Edit only the user content in these files (plain markdown/text).
- Do not include XML wrappers or generated footer metadata in file contents.
- Updates are synced automatically from these files after agent execution.
</comment-memory-instructions>
