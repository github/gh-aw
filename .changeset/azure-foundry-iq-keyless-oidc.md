---
"gh-aw": patch
---

The `azure-foundry-iq` connector adds an Azure OIDC `knowledge-base-federated` server. Select `tools.azure-foundry-iq: {knowledge-base-federated: [knowledge_base_retrieve]}` to exchange each run's GitHub OIDC token for a short-lived Entra token for `https://search.azure.com/.default` instead of storing and renewing `FOUNDRY_IQ_SEARCH_ACCESS_TOKEN`. Tenant and client IDs default to the `FOUNDRY_IQ_TENANT_ID` and `FOUNDRY_IQ_CLIENT_ID` variables. Workflows that keep selecting `knowledge-base` keep the same stored-token wiring, but recompile them because the connector's imported frontmatter hash changes. Selecting both servers is rejected.
