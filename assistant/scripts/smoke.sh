#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
BASE="http://127.0.0.1:${PORT:-8700}"

# python для разбора JSON: предпочитаем venv проекта, иначе системный
if [ -x .venv/bin/python ]; then PY=.venv/bin/python; else PY=python3; fi

echo "=== Smoke: создание задачи ==="
TASK=$(curl -sf -X POST "$BASE/api/tasks" \
  -H 'Content-Type: application/json' \
  -d '{"text":"Проверка ассистента: ответь одной строкой в stdout «Smoke OK». И кратко укажи, доступны ли у тебя MCP-серверы (например, chatzone) — да/нет.","importance":"normal","tags":["smoke"]}')
ID=$(echo "$TASK" | "$PY" -c "import sys,json; print(json.load(sys.stdin)['id'])")
echo "Задача: $ID"

echo "=== Smoke: запуск агента ==="
curl -sf -X POST "$BASE/api/tasks/$ID/run" >/dev/null

echo "=== Smoke: ожидание done (до 180 с) ==="
STATUS=""
for i in $(seq 1 90); do
  STATUS=$(curl -sf "$BASE/api/tasks/$ID" | "$PY" -c "import sys,json; print(json.load(sys.stdin)['status'])")
  if [ "$STATUS" = "done" ] || [ "$STATUS" = "blocked" ]; then break; fi
  sleep 2
done
if [ "$STATUS" != "done" ] && [ "$STATUS" != "blocked" ]; then
  echo "FAIL: задача не решена ($STATUS)" >&2
  exit 1
fi
echo "=== Smoke: результат ==="
curl -sf "$BASE/api/tasks/$ID" | "$PY" -c "
import sys, json
t = json.load(sys.stdin)
print('STATUS:', t['status'])
print('RESULT:', (t.get('result') or '')[:600])
print('OK')
"

# --- Мост инструментов (v2) ---
if curl -sf -m 3 "$BASE/api/bridge/tools" >/dev/null; then
  echo "OK: /api/bridge/tools"
else
  echo "FAIL: /api/bridge/tools недоступен" >&2
  exit 1
fi
if [ "$(curl -sf -m 10 -X POST "$BASE/api/bridge/exec" \
        -H 'Content-Type: application/json' \
        -d '{"cmd":"printf smoke-ok","timeout_s":10}' \
        | "$PY" -c 'import sys,json;print(json.load(sys.stdin)["stdout"])')" = "smoke-ok" ]; then
  echo "OK: /api/bridge/exec"
else
  echo "FAIL: /api/bridge/exec" >&2
  exit 1
fi
