---
# Python Data Visualization Setup
# Shared configuration for Python-based data visualization workflows
#
# Usage:
#   imports:
#     - shared/python-dataviz.md
#
# This import provides:
# - Python environment setup with directory structure
# - Version-pinned scientific libraries (NumPy, Pandas, Matplotlib, Seaborn, SciPy)
# - Automatic artifact upload for charts and source files
# - Upload asset capability via safe-outputs (upload-asset)
# - Instructions on data visualization best practices including artifact uploads
#
# Note: This configuration ensures data separation by enforcing external data storage.

tools:
  cache-memory: true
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
    network:
      allowed: []
    run: |
      # Create working directory for Python scripts
      mkdir -p /tmp/gh-aw/python
      mkdir -p /tmp/gh-aw/python/data
      mkdir -p /tmp/gh-aw/python/charts
      mkdir -p /tmp/gh-aw/python/artifacts
      
      echo "Python environment setup complete"
      echo "Working directory: /tmp/gh-aw/python"
      echo "Data directory: /tmp/gh-aw/python/data"
      echo "Charts directory: /tmp/gh-aw/python/charts"
      echo "Artifacts directory: /tmp/gh-aw/python/artifacts"

  - name: Install Python scientific libraries
    env:
      UV_PYTHON_INSTALL_DIR: /tmp/gh-aw/python/uv-python
    run: |
      # Create a virtual environment for proper package isolation (avoids --break-system-packages)
      # Use /tmp/gh-aw/python/venv to avoid polluting the agent artifact upload path (/tmp/gh-aw/agent/)
      # Use uv-managed CPython so the interpreter works inside the agent sandbox (runner CPython needs a newer GLIBC).
      # This must match shared/python-nlp.md so either import can create the shared environment first.
      if [ ! -d /tmp/gh-aw/python/venv ]; then
        uv venv --python 3.12 --python-preference only-managed --seed /tmp/gh-aw/python/venv
      fi
      echo "/tmp/gh-aw/python/venv/bin" >> "$GITHUB_PATH"
      # Install the complete dependency closure from hash-pinned Linux wheels (--no-deps: nothing is
      # resolved at run time). Shared packages must keep identical pins across python-dataviz.md,
      # python-nlp.md and trending-charts-simple.md because they install into the same venv.
      cat > /tmp/gh-aw/python/requirements-dataviz.txt <<'GH_AW_PY_REQUIREMENTS'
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
      /tmp/gh-aw/python/venv/bin/pip install --quiet --require-hashes --no-deps --only-binary :all: -r /tmp/gh-aw/python/requirements-dataviz.txt
      
      # Verify installations
      /tmp/gh-aw/python/venv/bin/python3 -c "import numpy; print(f'NumPy {numpy.__version__} installed')"
      /tmp/gh-aw/python/venv/bin/python3 -c "import pandas; print(f'Pandas {pandas.__version__} installed')"
      /tmp/gh-aw/python/venv/bin/python3 -c "import matplotlib; print(f'Matplotlib {matplotlib.__version__} installed')"
      /tmp/gh-aw/python/venv/bin/python3 -c "import seaborn; print(f'Seaborn {seaborn.__version__} installed')"
      /tmp/gh-aw/python/venv/bin/python3 -c "import scipy; print(f'SciPy {scipy.__version__} installed')"
      
      echo "All scientific libraries installed successfully"

  - name: Upload source files and data
    if: always()
    uses: actions/upload-artifact@v7.0.2
    with:
      name: python-source-and-data
      path: |
        /tmp/gh-aw/python/*.py
        /tmp/gh-aw/python/data/*
      if-no-files-found: warn
      retention-days: 30
---

# Python Data Visualization

Dirs: `/tmp/gh-aw/python/` (scripts), `/tmp/gh-aw/python/data/` (inputs), `/tmp/gh-aw/python/charts/` (outputs).

**Data**: Never inline data. Write to `/tmp/gh-aw/python/data/` and load with `pd.read_csv()`/`pd.read_json()`.

**Charts**: `fig, ax = plt.subplots(figsize=(10,6), dpi=300)` + `sns.set_style("whitegrid")`, save PNG to `/tmp/gh-aw/python/charts/`, DPI ≥ 300, `bbox_inches='tight'`.

**Upload**:
1. `plt.savefig('/tmp/gh-aw/python/charts/my_chart.png', dpi=300, bbox_inches='tight')`
2. `{ "path": "/tmp/gh-aw/python/charts/my_chart.png" }` — omit `type`; the schema accepts only `path`, plus optional `secrecy` and `integrity`.
3. `![Description](ASSET_URL_FROM_UPLOAD)` in report

Up to 5 uploads per run; PNG, JPG, JPEG, SVG allowed.
