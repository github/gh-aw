---
# Python NLP Environment - scikit-learn, NLTK, TextBlob, WordCloud
# Version-pinned libraries for TF-IDF vectorization, clustering, sentiment analysis, and NLP

tools:
  bash:
    - "*"

network:
  allowed:
    - python

steps:
  - name: Setup Python NLP environment
    env:
      UV_PYTHON_INSTALL_DIR: /tmp/gh-aw/python/uv-python
    run: |
      mkdir -p /tmp/gh-aw/python/{data,charts,artifacts}
      # Create a virtual environment for proper package isolation (avoids --break-system-packages)
      # Use /tmp/gh-aw/python/venv to avoid polluting the agent artifact upload path (/tmp/gh-aw/agent/)
      # Use uv-managed CPython so the interpreter works inside the agent sandbox (runner CPython needs a newer GLIBC).
      # This must match shared/python-dataviz.md so either import can create the shared environment first.
      if [ ! -d /tmp/gh-aw/python/venv ]; then
        uv venv --python 3.12 --python-preference only-managed --seed /tmp/gh-aw/python/venv
      fi
      echo "/tmp/gh-aw/python/venv/bin" >> "$GITHUB_PATH"
      # Install the complete dependency closure from hash-pinned Linux wheels (--no-deps: nothing is
      # resolved at run time). Shared packages must keep identical pins across python-dataviz.md,
      # python-nlp.md and trending-charts-simple.md because they install into the same venv.
      cat > /tmp/gh-aw/python/requirements-nlp.txt <<'GH_AW_PY_REQUIREMENTS'
      click==8.5.1 --hash=sha256:8bb5376d2006950386f8c6427613334a2acadc5f559cb80e638d00b4df957e37
      cloudpickle==3.1.3 --hash=sha256:1654f4f18e416447210a63c5c25a135d65a292156aa5fa519dfa4baf7726dddb
      contourpy==1.4.0 --hash=sha256:43c3ccbb32c6294b183dcc8e8c46dacf5ecef809497e3d48a5be298eef185ad0 --hash=sha256:875f42444c9cf48d56f724f2637e60d0f73b3b12c9041e1484580a233edf9591
      cycler==0.12.1 --hash=sha256:85cef7cff222d8644161529808465972e51340599459b8ac3ccbac5a854e0d30
      defusedxml==0.7.1 --hash=sha256:a352e7e428770286cc899e2542b6cdaedb2b4953ff269a210103ec58f6198a61
      fonttools==4.69.1 --hash=sha256:1a5db60afd86a933a755e62bef2dcdd2156ea0d7b5c501ecfaf1fbf29d733b4a --hash=sha256:20e9dfac71694d9eeae48bb53c877bdf43b914794d69a769940728a1929cc835 --hash=sha256:b5d90b9fac1989a85661c3e4b2a9d482f98b62b7fdc817178f117a26e7329118
      joblib==1.6.0 --hash=sha256:3dbbf9f6e4b592a2357b854608e980fe6390d131d7a82f011a377ef2ebef7aba
      kiwisolver==1.5.1 --hash=sha256:34633ecf50d16187ab8e5528b7a2530f2feb4e23f300db4672538b51cfc5cd38 --hash=sha256:d27c2123977cb9269c30a49ba45f03a4323017ef693e19db4ec9dbe1299a3002
      matplotlib==3.11.2 --hash=sha256:1b9a7ad579856284135e401ecc918c5f8a017ee30539298862a109f51b971710 --hash=sha256:df4f7784aca81a94f254c0a2767d592ee25f407e488f5fa7203e51093fb6ca27
      narwhals==2.29.0 --hash=sha256:1c69b3dc30240f6e848c5a673cafc86affa44184ecce721e25b7194663ad10dc
      nltk==3.10.3 --hash=sha256:ff9598a8e20518ee0d557745890cc4435b9578489e2dcbc69c4f81fa060caf7c
      numpy==2.5.4 --hash=sha256:fbde6962867ee75b48b0ee29b2b9372ec5d617799dbaf38e82dc0596f2f7738a --hash=sha256:fe4d21ab149f15e4e6043dfb0de87e6e5f34ac176cde83060e9802981fca2ac2
      packaging==26.4 --hash=sha256:81383611a09c1bc0b08b76e0fd5829d7c6824c65b27a6aee339da133f4233ea2
      pillow==13.0.0 --hash=sha256:42d63be3af4f9b951b199b0a9d23365d37ab14687e6d77b74940432c8515c4ca --hash=sha256:8bf295fe459343bc6093c8e5e0df60bfa189e0fcb775a22e2c2488fdeccc6c0d
      pyparsing==3.3.3 --hash=sha256:ece8c00a69cf01b45d0b1dedabb469c90d8caf996d4fda40f147627a122849a4
      python-dateutil==4.0.0 --hash=sha256:a5e246f79eb80475e691bf93862cead98decd8a498cf53ba0516fcdc0f50dc1c
      regex==2026.11.25 --hash=sha256:036ae3dd8d501bd3b4daa47b17a2c1e4450b9707bf8e44b0a9b57d25ddd4c1b0 --hash=sha256:d3c40add70ae031f1b4922f30c4ecdc32db3adaa80f4c1ea1129fe1f43e881df
      scikit-learn==1.9.1 --hash=sha256:e4c20a6c017d820faa7ac8c783e3d0c6a9a2e297bf9f55332ca17cdf7fd4d04d --hash=sha256:e5d7b18a5b9dca241a74695f3275fa4c895a9dadc72b3d8df5fa9d1083c9b83e
      scipy==1.18.1 --hash=sha256:3c085faa2cfa879c5141df483f836f4d691045a078224a670fa570fa01612d89 --hash=sha256:f55fa87b6c612ecd6b058f167c53231b1d14e412efe361d3d6e38b3631c73218
      textblob==0.20.1 --hash=sha256:f957699169a3e7b9a03a504883111b7b6973679496b9af959db2f74ee2449977
      threadpoolctl==3.8.0 --hash=sha256:f1b49c82704d50f13ffae019c727b0fa4f6791a58f48f06a09c45face1be66da
      tqdm==4.70.1 --hash=sha256:c293e525e6fef9c20e8728fd4612df02a0aa31bb5fe91ecd93e123b1b7bffa73
      tzdata==2026.6 --hash=sha256:0a10eec6e13ef16b627fabed9a5f2ba61a62b1c67f327305f4e7e412a70b4aec
      wordcloud==1.9.6 --hash=sha256:5fce2f0fb0469623db85e1e974ea64f51e78758c4d8e84ed0b4344530d1ba8ab --hash=sha256:f534204038811676890bc91c10bcca0b04c6933011c250b4b09323d2a0b0a8c1
      GH_AW_PY_REQUIREMENTS
      /tmp/gh-aw/python/venv/bin/pip install --quiet --require-hashes --no-deps --only-binary :all: -r /tmp/gh-aw/python/requirements-nlp.txt

      # Download required NLTK corpora
      /tmp/gh-aw/python/venv/bin/python3 -c "
      import nltk
      for corpus in ['punkt_tab', 'stopwords', 'vader_lexicon', 'averaged_perceptron_tagger_eng']:
          nltk.download(corpus, quiet=True)
      print('NLTK corpora ready')
      "

      /tmp/gh-aw/python/venv/bin/python3 -c "import sklearn; print(f'scikit-learn {sklearn.__version__}')"
---

## Python NLP Environment Ready

Libraries: scikit-learn, NLTK, TextBlob, WordCloud
Directories: `/tmp/gh-aw/python/{data,charts,artifacts}`

### TF-IDF + K-means Clustering Pattern

```python
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.cluster import KMeans
import numpy as np

# Vectorize text
vectorizer = TfidfVectorizer(max_features=500, stop_words='english', ngram_range=(1, 2))
X = vectorizer.fit_transform(texts)

# Find optimal k using elbow method
inertias = []
k_range = range(2, min(11, len(texts)))
for k in k_range:
    km = KMeans(n_clusters=k, random_state=42, n_init=10)
    km.fit(X)
    inertias.append(km.inertia_)

# Fit final model
optimal_k = 5  # or determine from elbow
kmeans = KMeans(n_clusters=optimal_k, random_state=42, n_init=10)
labels = kmeans.fit_predict(X)

# Label clusters by top TF-IDF terms
feature_names = vectorizer.get_feature_names_out()
for cluster_id in range(optimal_k):
    center = kmeans.cluster_centers_[cluster_id]
    top_terms = [feature_names[i] for i in center.argsort()[-10:][::-1]]
    print(f"Cluster {cluster_id}: {', '.join(top_terms)}")
```

### Sentiment Analysis Pattern (TextBlob / VADER)

```python
from textblob import TextBlob
from nltk.sentiment.vader import SentimentIntensityAnalyzer

# TextBlob polarity (-1 negative, +1 positive)
blob = TextBlob(text)
polarity = blob.sentiment.polarity

# VADER compound score (-1 to +1)
sia = SentimentIntensityAnalyzer()
scores = sia.polarity_scores(text)
compound = scores['compound']  # >= 0.05 positive, <= -0.05 negative
```

### Text Preprocessing

```python
import re
from nltk.corpus import stopwords

stop_words = set(stopwords.words('english'))

def clean_text(text):
    text = re.sub(r'```.*?```', '', text, flags=re.DOTALL)  # Remove code blocks
    text = re.sub(r'http\S+', '', text)                      # Remove URLs
    text = re.sub(r'[^a-zA-Z\s]', ' ', text)                # Keep only letters
    tokens = text.lower().split()
    return ' '.join(t for t in tokens if t not in stop_words and len(t) > 2)
```

### Best Practices

- Use JSON Lines (`.jsonl`) for append-only historical storage
- Cache vectorizers to avoid re-fitting on the same data
- Label clusters by top TF-IDF terms
- Use VADER for short social text; TextBlob for longer prose
