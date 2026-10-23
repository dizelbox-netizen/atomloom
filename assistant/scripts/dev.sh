#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
uv run uvicorn server.main:app --host 127.0.0.1 --port 8700 &
UVPID=$!
trap 'kill $UVPID 2>/dev/null || true' EXIT
cd web
npm run dev
