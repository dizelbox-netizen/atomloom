#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
PIDFILE=state/runtime/server.pid
SVCLOCK=state/runtime/service.lock

# Мультиагентность: стоп — под тем же service.lock, что и старт (см. start.sh).
acquire_svc_lock() {
  for _ in $(seq 1 120); do
    if mkdir "$SVCLOCK" 2>/dev/null; then echo $$ > "$SVCLOCK/owner"; return 0; fi
    if [ -n "$(find "$SVCLOCK" -maxdepth 0 -mmin +2 2>/dev/null)" ]; then
      rm -rf "$SVCLOCK"; continue
    fi
    sleep 0.5
  done
  return 1
}
release_svc_lock() { rm -rf "$SVCLOCK" 2>/dev/null || true; }
trap release_svc_lock EXIT

if ! acquire_svc_lock; then
  echo "✖ сервис уже стартует/останавливается другим агентом (service.lock) — повторите позже"
  exit 1
fi

if [ ! -f "$PIDFILE" ]; then
  # pidfile может не совпадать с реальным владельцем порта — гасим и его
  OWNER="$(lsof -tnP -i :8700 -sTCP:LISTEN 2>/dev/null | head -1)"
  if [ -n "$OWNER" ]; then
    kill "$OWNER" 2>/dev/null || true
    echo "сервис остановлен (владелец порта 8700: pid $OWNER)"
  else
    echo "сервис не запущен (нет $PIDFILE)"
  fi
  exit 0
fi
PID="$(cat "$PIDFILE")"
kill "$PID" 2>/dev/null || true
rm -f "$PIDFILE"
# подстраховка: если порт всё ещё занят другим экземпляром — гасим его
sleep 0.5
OWNER="$(lsof -tnP -i :8700 -sTCP:LISTEN 2>/dev/null | head -1)"
[ -n "$OWNER" ] && [ "$OWNER" != "$PID" ] && kill "$OWNER" 2>/dev/null || true
echo "сервис остановлен (pid $PID)"
