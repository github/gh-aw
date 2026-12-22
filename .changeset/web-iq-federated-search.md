---
"gh-aw": patch
---

Add a keyless `search-federated` server to the `azure-web-iq` connector. It uses `azure-oidc` workload identity federation for `https://api.microsoft.ai/.default`, so workflows no longer need a stored, externally renewed `AZURE_WEB_IQ_READ_ACCESS_TOKEN`; the broker renews the short-lived token before expiry. Tenant and client IDs default to the `WEB_IQ_TENANT_ID` and `WEB_IQ_CLIENT_ID` variables. The compiler rejects selecting both `search` and `search-federated`. The existing `search` route is unchanged, but the imported connector hash changes, so recompile workflows that import `azure-web-iq`.
