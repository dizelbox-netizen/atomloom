#!/usr/bin/env bash
# E2E-набор ассистента одной командой (задача T455).
#
# Что проверяет:
#   1. Python E2E (tests/test_e2e_functional.py): живой uvicorn-подпроцесс на
#      свободном порту с изолированным state/ (ASSISTANT_STATE_DIR), реальный
#      HTTP/WebSocket, заглушка OpenAI-совместимого LLM для движка. 16 сценариев:
#      жизненный цикл задачи, очередь/аренды/sweep, движок (decompose ->
#      подзадачи -> finish -> агрегация), навыки, планировщик, знания, агенты,
#      настройки, bridge, upload, бэкап, WebSocket, итоговое здоровье.
#   2. Vitest веб-морды (web/): юнит-тесты компонентов.
#   3. Прод-сборка фронта (tsc -b && vite build).
#
# Запуск: bash scripts/e2e.sh            # всё
#         bash scripts/e2e.sh --api      # только python E2E
#         bash scripts/e2e.sh --web      # только vitest + сборка
# Запускать из корня assistant/. Требует .venv и web/node_modules.
set -euo pipefail
cd "$(dirname "$0")/.."

mode=both
case "${1:-}" in
  --api) mode=api ;;
  --web) mode=web ;;
  "") mode=both ;;
  *) echo "использование: scripts/e2e.sh [--api|--web]" >&2; exit 2 ;;
esac

fail=0

if [[ "$mode" != web ]]; then
  echo "== Python E2E: живой сервер + изолированный state/ =="
  if [[ ! -x .venv/bin/pytest ]]; then
    echo "нет .venv/bin/pytest — создайте окружение (uv sync)" >&2
    exit 1
  fi
  .venv/bin/pytest -q tests/test_e2e_functional.py || fail=1
fi

if [[ "$mode" != api ]]; then
  echo "== Vitest: компоненты веб-морды =="
  if [[ ! -d web/node_modules ]]; then
    echo "нет web/node_modules — установите зависимости (npm ci в web/)" >&2
    exit 1
  fi
  (cd web && npx vitest run) || fail=1

  echo "== Прод-сборка фронта =="
  (cd web && npm run build) || fail=1
fi

if [[ "$fail" != 0 ]]; then
  echo "E2E: ЕСТЬ ПРОВАЛЫ" >&2
  exit 1
fi
echo "E2E: всё зелёное"
