#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
read -r config < "$root/server-config"
state="$(mktemp -d "${TMPDIR:-/tmp}/gh-aw-jdtls.XXXXXX")"
unset CLIENT_PORT CLIENT_HOST JAVA_TOOL_OPTIONS JDK_JAVA_OPTIONS _JAVA_OPTIONS

exec "$root/jdk/bin/java" \
  -Djava.awt.headless=true -Xmx1g \
  -Dosgi.checkConfiguration=true "-Dosgi.sharedConfiguration.area=$root/server/$config" \
  -Dosgi.sharedConfiguration.area.readOnly=true -Dosgi.configuration.cascaded=true \
  --add-modules=ALL-SYSTEM --add-opens=java.base/java.util=ALL-UNNAMED --add-opens=java.base/java.lang=ALL-UNNAMED \
  -jar "$root/server/plugins/org.eclipse.equinox.launcher_1.8.0.v20260804-1928.jar" \
  -configuration "$state/configuration" -data "$state/workspace"
