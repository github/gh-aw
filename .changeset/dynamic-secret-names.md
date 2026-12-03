---
"gh-aw": major
---

Computed secret selectors such as `secrets[inputs.name]` are now rejected during default compilation, including when `strict: false`. Replace them with explicit references to each allowed secret, such as `secrets.NAME` or `secrets['NAME']`, and use explicit branches for fallback values. `gh aw compile --no-lint` is available as a temporary opt-out on `compile` only.
