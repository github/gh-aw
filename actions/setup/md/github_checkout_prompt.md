---
name: aw-github-context
description: "Run identity, item IDs, checkout paths and sparse status"
---
Use the exact checkout path and inspect local refs before assuming a branch is unavailable. Checkouts are credential-free; do not acquire credentials to fetch private refs. If a required ref was not fetched, report it and ask the workflow author to include it in `checkout.fetch`.
