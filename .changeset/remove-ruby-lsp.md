---
"gh-aw": minor
---

Removed built-in Ruby (Solargraph) LSP support. `tools.lsp.languages: [ruby]` is no longer accepted because Solargraph can execute checkout-controlled code (Gemfile, gemspecs, plugins and RuboCop configuration).
