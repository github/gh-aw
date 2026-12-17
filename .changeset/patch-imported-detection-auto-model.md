---
"gh-aw": patch
---

Resolve automatic models during bundled detection for imported harnesses using
the shared AWF selector, including Aider and OpenCode. Eligible `copilot/auto`
detectors now receive a concrete model and supported effort before launch,
preserving endpoint and provider constraints and main-agent model provenance.
