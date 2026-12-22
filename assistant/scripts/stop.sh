#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/server-process.sh
PIDFILE=state/runtime/server.pid
SVCLOCK=state/runtime/service.lock
mkdir -p state/runtime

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
release_svc_lock() {
  if [ "$(cat "$SVCLOCK/owner" 2>/dev/null)" = "$$" ]; then
    rm -f "$SVCLOCK/owner"
    rmdir "$SVCLOCK" 2>/dev/null || true
  fi
}

if ! acquire_svc_lock; then
  echo "✖ сервис уже стартует/останавливается другим агентом (service.lock) — повторите позже"
  exit 1
fi
trap release_svc_lock EXIT

# Проверяем занятость уже под замком, после ожидания других операций.
if [ "${1:-}" = "--if-idle" ]; then
  if ! curl -fsS -m 5 http://127.0.0.1:8700/api/health | python3 -c '
import json, sys
d = json.load(sys.stdin)
sys.exit(0 if d.get("ok") and d.get("running") == 0 and d.get("in_progress") == 0
         and (d.get("search_index") or {}).get("status") not in ("warming", "warming_context", "error")
         and d.get("leases") == {} else 1)'; then
    echo "Сервер занят или не подтвердил готовность к остановке"
    exit 75
  fi
  if [ "${ASSISTANT_CHECK_HOST:-0}" = 1 ] && ! bash scripts/build-atomloom.sh --check; then
    echo "За время ожидания изменился AtomLoom. Продолжаю работу без остановки сервера."
    exit 76
  fi
fi

# Между ответом health и остановкой launchd может сменить процесс.
# Работаем только с одним подтверждённым слушателем. Переходить на
# другой PID после отправки сигнала нельзя.
PID="$(assistant_listener)"
if [ -z "$PID" ]; then
  if [ "${1:-}" = "--if-idle" ]; then
    echo "Сервер сменился после проверки готовности"
    exit 75
  fi
  PID="$(cat "$PIDFILE" 2>/dev/null || true)"
  if ! assistant_process "$PID"; then
    echo "Сервис не запущен"
    exit 0
  fi
elif ! assistant_process "$PID"; then
  echo "Не удалось подтвердить владельца порта 8700. Остановка отменена"
  exit 1
fi
if [ "${1:-}" = --if-idle ] && [ "${2:-}" = --refresh-launchd ]; then
  launchctl print "gui/$(id -u)/o3.assistant.server" >/dev/null 2>&1 || exit 1
  # Loading the updated plist replaces the process. A separate kill would
  # race KeepAlive, potentially starting a second server.
  bash scripts/install-loops.sh --server-only
  exit $?
fi
kill "$PID" || exit 1
rm -f "$PIDFILE"
echo "Сервис завершает работу (pid $PID)"
