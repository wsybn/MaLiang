#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

(cd backend && go mod download)
pnpm -C frontend install

if [ -d ../screenshot-to-code-saas/backend ]; then
  if ! [ -x ~/.local/bin/poetry ]; then
    curl -sSL https://install.python-poetry.org | python3 -
  fi
  ~/.local/bin/poetry -C ../screenshot-to-code-saas/backend install --no-root
fi

if [ -d ../screenshot-to-code-saas/admin ]; then
  pnpm -C ../screenshot-to-code-saas/admin install
fi
