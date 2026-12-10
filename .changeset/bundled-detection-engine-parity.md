---
"gh-aw": major
---

Bundled threat detection now uses the same engine as the main agent unless `safe-outputs.threat-detection.engine` explicitly overrides it. Gemini, Agy, and compatible imported harnesses join Copilot, Claude, Codex, and Pi on this path.

**Breaking change on recompilation:** provider-based and imported-definition fallback selection no longer applies to bundled detection. The definition-level `engine.detection-engine` field now affects only legacy inline detection. Unsupported combinations fail at compile time instead of silently selecting another engine. Pi, Gemini, and Agy cannot replace a different main engine. Bundled Claude, Codex, Gemini, and Agy detection reject nonempty `engine.command` values; clear the detector command explicitly to use its standard installation, or select another supported detector. Imported detectors must provide a harness, executable, isolated universal-LLM authentication, and valid model/setup prerequisites.

**Migration:** to retain your previous detector, set `safe-outputs.threat-detection.engine` to it explicitly (for example, `copilot`, `claude`, or `codex`) and configure its provider credentials. Direct-auth imported engines such as Cursor and Kiro need an explicit supported replacement. Workflows using Pi automatically use Pi detection and its provider configuration. Recompile and review the generated detection job before rollout. `features.gh-aw-detection: false` retains legacy selection behavior.
