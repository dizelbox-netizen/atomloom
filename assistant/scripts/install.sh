#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
uv sync --dev
(cd web && npm install && npm run build)
echo "Установлено. Запуск: ./scripts/run.sh"
