#!/usr/bin/env bash
# Одноразовый принудительный рестарт сервера ассистента (25.10: фикс
# note_task/actor) — обходит идемпотентность start.sh («перезапуск не нужен»):
# stop.sh → ждём освобождения порта → start.sh → ждём health.
set -u
cd "$(dirname "$0")/.."
echo "[restart] stop..."
bash scripts/stop.sh || true
for i in $(seq 1 20); do
  if curl -sf -m 2 http://127.0.0.1:8700/api/health >/dev/null 2>&1; then
    # ещё жив — добиваем владельца порта
    OWNER="$(lsof -tnP -i :8700 -sTCP:LISTEN 2>/dev/null | head -1)"
    [ -n "$OWNER" ] && kill "$OWNER" 2>/dev/null || true
    sleep 1
  else
    break
  fi
done
curl -sf -m 2 http://127.0.0.1:8700/api/health >/dev/null 2>&1 && { echo "[restart] НЕ удалось остановить"; exit 1; }
echo "[restart] порт свободен — start..."
bash scripts/start.sh || exit 1
for i in $(seq 1 30); do
  sleep 1
  if curl -sf -m 2 http://127.0.0.1:8700/api/health >/dev/null 2>&1; then
    echo "[restart] сервер поднялся (iteration $i)"
    exit 0
  fi
done
echo "[restart] сервер не ответил за 30 с"
exit 1
