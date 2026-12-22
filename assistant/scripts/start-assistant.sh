#!/usr/bin/env bash
# Запуск ассистента одной командой для ИИ-агента в ответ на «запусти ассистента».
# 1) проверяет health; 2) если сервис мёртв — поднимает; 3) проверяет снова.
# Подробная инструкция агента — agent/start.md.
set -euo pipefail
cd "$(dirname "$0")/.."

source scripts/server-process.sh
BASE="http://127.0.0.1:8700"
alive() { curl -sf -m 3 "$BASE/api/health?live=1" >/dev/null 2>&1; }

if alive; then
  PID="$(assistant_listener)"
  echo "ассистент уже работает: $BASE${PID:+ (pid $PID)} — перезапуск не нужен."
  exit 0
fi

echo "сервис не отвечает ($BASE) — поднимаю…"
# Песочница агента может не дать фону сети; в этом случае start.sh поднимет
# процесс, но health может не ответить — увидим ниже и подскажем владельцу.
bash scripts/start.sh || exit 1

# Пересборка полнотекстового индекса может занять больше минуты.
for i in $(seq 1 240); do
  if alive; then
    PID="$(assistant_listener)"
    echo "ассистент запущен: $BASE${PID:+ (pid $PID)}."
    exit 0
  fi
  sleep 1
done

echo "✖ Сервис не ответил за 240 проверок — вероятно, запуск из песочницы (нет сети/доступа к \$HOME)."
echo "Выполните вручную в поле ввода:  ! bash scripts/fix-net.sh"
echo "(перезапустит сервер вне песочницы; см. agent/start.md)"
exit 1
