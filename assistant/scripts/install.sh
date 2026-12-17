#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
uv sync --dev
if [ -z "${ASSISTANT_STATE_DIR:-}" ]; then
  .venv/bin/python scripts/data-layout.py --apply
fi
(cd web && npm install && npm run build)
echo "Установлено. Запуск: ./scripts/run.sh"
