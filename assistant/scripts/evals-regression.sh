#!/usr/bin/env bash
# Регресс-прогон эталонов (assistant-005, T739): изолированный replay
# без реальных задач и внешних действий.
#
# Использование:
#   scripts/evals-regression.sh <label> [dev|control|all] [--case A-05 ...]
#
# Отчёт: state/meta/evals-runs.jsonl (JSONL, один отчёт на прогон).
# Сравнение версий: .venv/bin/python -m server.evals_replay compare <old> <new>.
set -euo pipefail
cd "$(dirname "$0")/.."
LABEL="${1:?укажите label версии, напр. v43}"
shift || true
PY="$(command -v .venv/bin/python || command -v python3)"
exec "$PY" -m server.evals_replay run "$LABEL" "$@"
