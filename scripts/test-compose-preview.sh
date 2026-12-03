#!/bin/sh
# Run against a running Compose stack, using the project's Go toolchain on the host.
set -eu
cd "$(dirname "$0")/.."

docker compose exec -T frontend node --input-type=module <<'JS'
import assert from "node:assert/strict";

for (const origin of [process.env.PROXY_CODEGEN_BACKEND, "http://127.0.0.1:5173"]) {
  const url = new URL("/api/capabilities", origin);
  const response = await fetch(url, {signal: AbortSignal.timeout(10000)});
  assert.equal(response.status, 200, url.href);
  assert.equal((await response.json()).screenshot_preview, true, url.href);
}
JS

image=$(docker compose images -q backend)
arch=$(docker image inspect --format '{{.Architecture}}' "$image")
binary=$(mktemp "${TMPDIR:-/tmp}/stc-preview.XXXXXX")
trap 'rm -f "$binary"' EXIT
(cd backend && GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go test -c -o "$binary" ./internal/preview)

docker compose exec -T backend sh -ec '
  bin=$(mktemp /tmp/stc-preview.XXXXXX)
  trap "rm -f $bin" EXIT
  cat > "$bin"
  chmod 700 "$bin"
  STC_REQUIRE_CHROMIUM=1 "$bin" -test.run="^TestChromiumViewports$" -test.v -test.timeout=90s
' < "$binary"
