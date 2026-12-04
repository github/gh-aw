---
# Trending Charts (Simple) - Version-pinned NumPy, Pandas, Matplotlib, Seaborn, SciPy
# Cache-memory integration for persistent trending data, automatic artifact upload

runtimes:
  uv: {}

tools:
  cache-memory:
    key: trending-data-${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}
  bash:
    - "*"

network:
  allowed:
    - defaults
    - python

safe-outputs:
  upload-asset:
    max: 5
    allowed-exts: [.png, .jpg, .jpeg, .svg]

steps:
  - name: Setup Python environment
    env:
      UV_PYTHON_INSTALL_DIR: /tmp/gh-aw/python/uv-python
    run: |
      set -euo pipefail
      mkdir -p /tmp/gh-aw/python/{data,charts,artifacts}
      # The agent sandbox cannot run the runner's CPython (glibc mismatch) and only ships
      # PyPy, which has no wheels for the chart libraries — installing them from inside the
      # sandbox builds NumPy/SciPy from source and exhausts the runner disk. Install a
      # portable uv-managed CPython plus the chart libraries under /tmp/gh-aw, which is
      # mounted read-write into the sandbox, so the agent can import them directly.
      # This must match shared/python-dataviz.md and shared/python-nlp.md so either import can
      # create the shared environment first; never recreate it, or a sibling import's packages
      # (for example the NLP libraries) would be discarded.
      if [ ! -d /tmp/gh-aw/python/venv ]; then
        uv venv --python 3.12 --python-preference only-managed --seed /tmp/gh-aw/python/venv
      fi
      # Install the complete dependency closure from hash-pinned Linux wheels (--no-deps: nothing is
      # resolved at run time). Shared packages must keep identical pins across python-dataviz.md,
      # python-nlp.md and trending-charts-simple.md because they install into the same venv.
      cat > /tmp/gh-aw/python/requirements-charts.txt <<'GH_AW_PY_REQUIREMENTS'
      contourpy==1.4.0 --hash=sha256:43c3ccbb32c6294b183dcc8e8c46dacf5ecef809497e3d48a5be298eef185ad0 --hash=sha256:875f42444c9cf48d56f724f2637e60d0f73b3b12c9041e1484580a233edf9591
      cycler==0.12.1 --hash=sha256:85cef7cff222d8644161529808465972e51340599459b8ac3ccbac5a854e0d30
      fonttools==4.69.1 --hash=sha256:1a5db60afd86a933a755e62bef2dcdd2156ea0d7b5c501ecfaf1fbf29d733b4a --hash=sha256:20e9dfac71694d9eeae48bb53c877bdf43b914794d69a769940728a1929cc835 --hash=sha256:b5d90b9fac1989a85661c3e4b2a9d482f98b62b7fdc817178f117a26e7329118
      kiwisolver==1.5.1 --hash=sha256:34633ecf50d16187ab8e5528b7a2530f2feb4e23f300db4672538b51cfc5cd38 --hash=sha256:d27c2123977cb9269c30a49ba45f03a4323017ef693e19db4ec9dbe1299a3002
      matplotlib==3.11.2 --hash=sha256:1b9a7ad579856284135e401ecc918c5f8a017ee30539298862a109f51b971710 --hash=sha256:df4f7784aca81a94f254c0a2767d592ee25f407e488f5fa7203e51093fb6ca27
      numpy==2.5.4 --hash=sha256:fbde6962867ee75b48b0ee29b2b9372ec5d617799dbaf38e82dc0596f2f7738a --hash=sha256:fe4d21ab149f15e4e6043dfb0de87e6e5f34ac176cde83060e9802981fca2ac2
      packaging==26.4 --hash=sha256:81383611a09c1bc0b08b76e0fd5829d7c6824c65b27a6aee339da133f4233ea2
      pandas==3.0.6 --hash=sha256:0704044b676496b8350e023b09f174a26772456c974a2b11c36bebb558c9490d --hash=sha256:e3dccb584123b399c07562ac4d62543e90ede49ddf8ce3c13ffc64cbe828c281
      pillow==13.0.0 --hash=sha256:42d63be3af4f9b951b199b0a9d23365d37ab14687e6d77b74940432c8515c4ca --hash=sha256:8bf295fe459343bc6093c8e5e0df60bfa189e0fcb775a22e2c2488fdeccc6c0d
      pyparsing==3.3.3 --hash=sha256:ece8c00a69cf01b45d0b1dedabb469c90d8caf996d4fda40f147627a122849a4
      python-dateutil==4.0.0 --hash=sha256:a5e246f79eb80475e691bf93862cead98decd8a498cf53ba0516fcdc0f50dc1c
      scipy==1.18.1 --hash=sha256:3c085faa2cfa879c5141df483f836f4d691045a078224a670fa570fa01612d89 --hash=sha256:f55fa87b6c612ecd6b058f167c53231b1d14e412efe361d3d6e38b3631c73218
      seaborn==0.13.2 --hash=sha256:636f8336facf092165e27924f223d3c62ca560b1f2bb5dff7ab7fad265361987
      tzdata==2026.6 --hash=sha256:0a10eec6e13ef16b627fabed9a5f2ba61a62b1c67f327305f4e7e412a70b4aec
      GH_AW_PY_REQUIREMENTS
      /tmp/gh-aw/python/venv/bin/pip install --quiet --require-hashes --no-deps --only-binary :all: -r /tmp/gh-aw/python/requirements-charts.txt
      echo "/tmp/gh-aw/python/venv/bin" >> "$GITHUB_PATH"
      /tmp/gh-aw/python/venv/bin/python -c "import numpy,pandas,matplotlib,seaborn,scipy;print('chart-libraries-ready')"

  - name: Upload source files and data
    if: always()
    uses: actions/upload-artifact@v7.0.2
    with:
      name: trending-source-and-data
      path: |
        /tmp/gh-aw/python/*.py
        /tmp/gh-aw/python/data/*
      if-no-files-found: warn
      retention-days: 30
---

# Python Environment Ready

Libraries: NumPy, Pandas, Matplotlib, Seaborn, SciPy
Directories: `/tmp/gh-aw/python/{data,charts,artifacts}`, `/tmp/gh-aw/cache-memory/`

**Always run chart scripts with `/tmp/gh-aw/python/venv/bin/python`** (for example
`/tmp/gh-aw/python/venv/bin/python script.py`). The sandbox `python3` on `PATH` is PyPy and
cannot import these libraries; do not try to `pip install` them from the agent shell.

## Store Historical Data (JSON Lines)

```python
import json
from datetime import datetime

# Append data point
with open('/tmp/gh-aw/cache-memory/trending/<metric>/history.jsonl', 'a') as f:
    f.write(json.dumps({"timestamp": datetime.now().isoformat(), "value": 42}) + '\n')
```

## Generate Charts

```python
import pandas as pd
import matplotlib.pyplot as plt
import seaborn as sns

df = pd.read_json('history.jsonl', lines=True)
df['date'] = pd.to_datetime(df['timestamp']).dt.date

sns.set_style("whitegrid")
fig, ax = plt.subplots(figsize=(12, 7), dpi=300)
df.groupby('date')['value'].mean().plot(ax=ax, marker='o')
ax.set_title('Trend', fontsize=16, fontweight='bold')
plt.xticks(rotation=45)
plt.tight_layout()
plt.savefig('/tmp/gh-aw/python/charts/trend.png', dpi=300, bbox_inches='tight')
```

## Upload Charts

Chart images are uploaded individually via the `upload_asset` safe-output tool. This returns a persistent asset URL for inline rendering in issues, discussions, and pull requests.

### Step 1: Generate Chart

```python
plt.savefig('/tmp/gh-aw/python/charts/trend.png', dpi=300, bbox_inches='tight')
```

### Step 2: Upload as Asset

Call the `upload_asset` tool for each chart image:

```json
{ "path": "/tmp/gh-aw/python/charts/trend.png" }
```

Omit `type`; the schema accepts only `path`, plus optional `secrecy` and `integrity`.

The tool returns a direct URL to the uploaded image.

### Step 3: Embed in Markdown

Use the returned asset URL to render the chart inline:

```markdown
![Trend Chart](ASSET_URL_FROM_UPLOAD)
```

> **Note**: Up to 5 chart images can be uploaded per run.

## Best Practices

- Use JSON Lines (`.jsonl`) for append-only storage
- Include ISO 8601 timestamps in all data points
- Implement 90-day retention: `df[df['timestamp'] >= cutoff_date]`
- Charts: 300 DPI, 12x7 inches, clear labels, seaborn style
