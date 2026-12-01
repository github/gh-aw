---
"gh-aw": major
---

Reject minute and hour intervals that do not divide their cron period evenly.

**⚠️ Breaking Change**: Previously accepted expressions such as `every 90
minutes`, `every 5h`, and `every 7m` now fail compilation.

**Migration guide:**

- Replace `every 90 minutes` with `every 60 minutes` or `every 30 minutes`.
- Replace `every 5h` with `every 4h` or `every 6h`.
- Replace other minute intervals with one of `5m`, `6m`, `10m`, `12m`, `15m`,
  `20m`, `30m`, or `60m`.
- Replace other hour intervals with one of `1h`, `2h`, `3h`, `4h`, `6h`, `8h`,
  `12h`, or `24h`.

Use an external scheduler when the required elapsed-time cadence is not
representable by a cron step.
