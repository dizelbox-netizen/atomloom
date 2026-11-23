#!/usr/bin/env bash
# Метрики успеха ассистента (T524): краткий CLI-отчёт по 11 показателям.
# Работает без сервера: читает state напрямую. Использование:
#   scripts/metrics-success.sh            # текущие значения
#   scripts/metrics-success.sh --write-baseline  # зафиксировать baseline + цели
set -euo pipefail
cd "$(dirname "$0")/.."
exec .venv/bin/python -m server.success_metrics "$@"
