---
"gh-aw": patch
---

Write the imported LangGraph detector's trajectory and AWF reflection snapshot
to its private working directory instead of the read-only main-agent evidence
directory. Recompile workflows importing the shared LangGraph definition to
adopt the fix; main-agent trajectory collection is unchanged.
