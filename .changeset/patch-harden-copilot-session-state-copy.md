---
"gh-aw": patch
---

Harden post-agent host steps that copy agent-writable state so they never follow symbolic links planted in source or destination paths. A new shared `safe_copy.sh` helper validates every destination component, skips symlinked or special source entries, and publishes each file through an exclusively created staging file. It now backs the Copilot session state copy, the safe outputs and work-queue finish copies, ARC DinD artifact consolidation, threat detection firewall log copies, and Gemini client error files. Durable Copilot session capture and log trimming also refuse symlinked paths. The compiler threat detection specification (1.0.120) adds rule CTR-040 for this attack class and its countermeasures.
