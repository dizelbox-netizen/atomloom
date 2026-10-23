#!/usr/bin/env bash
# Запуск ассистента одной командой для ИИ-агента в ответ на «запусти ассистента».
# 1) проверяет health; 2) если сервис мёртв — поднимает; 3) проверяет снова.
# Подробная инструкция агента — agent/start.md.
set -euo pipefail
cd "$(dirname "$0")/.."

BASE="http://127.0.0.1:8700"
alive() { curl -sf "$BASE/api/health" >/dev/null 2>&1; }

if alive; then
  PID="$(cat state/runtime/server.pid 2>/dev/null || echo '?')"
  echo "ассистент уже работает: $BASE (pid $PID) — перезапуск не нужен."
  exit 0
fi

echo "сервис не отвечает ($BASE) — поднимаю…"
# Песочница агента может не дать фону сети; в этом случае start.sh поднимет
# процесс, но health может не ответить — увидим ниже и подскажем владельцу.
bash scripts/start.sh || true

# ждём до 8 секунд ответа
for i in $(seq 1 16); do
  if alive; then
    PID="$(cat state/runtime/server.pid 2>/dev/null || echo '?')"
    echo "ассистент запущен: $BASE (pid $PID)."
    echo "Шлюз: $(curl -sf -m 2 -o /dev/null http://127.0.0.1:20128/v1/models && echo 'OmniRoute жив' || echo 'OmniRoute не отвечает')"
    exit 0
  fi
  sleep 0.5
done

echo "✖ Сервис не поднялся за 8 c — вероятно, запуск из песочницы (нет сети/доступа к \$HOME)."
echo "Выполните вручную в поле ввода:  ! bash scripts/fix-net.sh"
echo "(перезапустит сервер и шлюз вне песочницы; см. agent/start.md)"
exit 1
