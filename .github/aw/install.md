---
description: Install and verify the gh-aw GitHub CLI extension with Bash, including in Codespaces.
---

# Install the gh-aw Extension

Run `gh aw version` first. If it reports a version, the extension is already
installed. If the extension is missing and installation is allowed, use the
Bash installer below.

In Codespaces, a SAML-scoped token can cause
`gh extension install github/gh-aw` to return HTTP 403. The Bash installer
downloads the public release without using the token or changing `gh` auth.

With `gh`, Bash, `curl`, and `sha256sum` or `shasum` installed, run:

```bash
(
  set -e
  installer="$(mktemp -t gh-aw-install.XXXXXX)"
  trap 'rm -f -- "$installer"' EXIT
  curl -fsSL https://raw.githubusercontent.com/github/gh-aw/main/install-gh-aw.sh -o "$installer"
  GH_TOKEN= bash "$installer"
  gh aw version
)
```

The script verifies the release checksum and installs the extension under
`~/.local/share/gh/extensions/gh-aw/`. To pin a release, pass its tag after
`"$installer"`. Do not pass `--gh-install` or `--skip-checksum` for this path.
If installation fails, report the error; don't bypass sandbox restrictions.
This only installs the extension. Repository operations still need authorization.
