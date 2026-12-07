---
"gh-aw": minor
---

Stop inheriting main-workflow network grants into inline and bundled threat detector sandboxes. Custom inference endpoints remain available through the AWF API proxy. Inline npm registry access is removed; use the bundled detector's opt-in npm lockfile metadata staging, whose runner-side network authorization is unchanged. Recompile workflows to apply the detector policy.
