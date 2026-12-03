#!/bin/sh
# Exercise Compose's effective container environment with and without frontend/.env.local.
set -eu
cd "$(dirname "$0")/.."
project=$(mktemp -d)
trap 'rm -rf "$project"' EXIT
mkdir "$project/frontend"
cp docker-compose.yml "$project/"
touch "$project/.env"
compose_config() {
  if [ -n "${COMPOSE_BIN:-}" ]; then
    "$COMPOSE_BIN" -f "$project/docker-compose.yml" config --format json
  else
    docker compose -f "$project/docker-compose.yml" config --format json
  fi
}
check() {
  compose_config > "$project/config.json"
  node -e '
    const assert = require("node:assert/strict");
    const env = require(process.argv[1]).services.frontend.environment;
    assert.equal(env.VITE_HTTP_BACKEND_URL || "", process.argv[2]);
    assert.equal(env.VITE_WS_BACKEND_URL || "", process.argv[3]);
    assert.ok(env.PROXY_CODEGEN_BACKEND);
  ' "$project/config.json" "$1" "$2"
}
check "" ""
http=http://example.test:7101
ws=ws://example.test:7102
printf 'VITE_HTTP_BACKEND_URL=%s\nVITE_WS_BACKEND_URL=%s\n' "$http" "$ws" > "$project/frontend/.env.local"
check "$http" "$ws"
