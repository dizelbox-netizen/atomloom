#!/bin/bash
# netzone-watchdog.sh — держит VPN Netzone подключённым.
# Логика (каждые 60 c):
#   1. Найти unix-сокет службы Netzone (netzone.sock в $TMPDIR/netzone-*).
#   2. GET /state — если не "connected" ИЛИ GET /ping недоступен 2 раза подряд —
#      POST /connect (тот же вызов, что кнопка Connect в приложении).
#   3. Лог: state/logs/netzone-watchdog.log (ротация не нужна: строки короткие).
set -u
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
LOG="${ASSISTANT_STATE_DIR:-$ROOT/state}/logs/netzone-watchdog.log"
mkdir -p "$(dirname "$LOG")"
PING_FAILS=0
log() { printf '%s %s\n' "$(date '+%F %T')" "$1" >> "$LOG"; }

find_sock() {
  for s in $(ls -t /private/var/folders/*/*/T/netzone-*/netzone.sock 2>/dev/null); do
    if curl -s -m 3 --unix-socket "$s" http://localhost/state | grep -q state; then
      echo "$s"; return 0
    fi
  done
  return 1
}

while true; do
  SOCK=$(find_sock)
  if [ -z "${SOCK:-}" ]; then
    log "WARN: сокет Netzone не найден (приложение не запущено?) — открываю Netzone.app"
    open -a Netzone 2>/dev/null
    sleep 30; continue
  fi
  STATE=$(curl -s -m 5 --unix-socket "$SOCK" http://localhost/state 2>/dev/null | sed -n 's/.*"state":"\([a-z_]*\)".*/\1/p')
  RTT=$(curl -s -m 5 --unix-socket "$SOCK" http://localhost/ping 2>/dev/null)
  if [ "$STATE" = "connected" ] && echo "$RTT" | grep -q rtt; then
    PING_FAILS=0
    log "OK: connected ($RTT)"
  else
    PING_FAILS=$((PING_FAILS+1))
    log "WARN: state=$STATE ping=$RTT (fail #$PING_FAILS) — переподключаю"
    curl -s -m 30 --unix-socket "$SOCK" -X POST http://localhost/connect >/dev/null 2>&1
    sleep 15
    STATE2=$(curl -s -m 5 --unix-socket "$SOCK" http://localhost/state 2>/dev/null)
    log "INFO: после /connect: $STATE2"
    if ! echo "$STATE2" | grep -q connected; then
      log "ERROR: не удалось переподключиться (возможно, истекла сессия — нужна ручная авторизация в Netzone)"
    fi
  fi
  sleep 60
done
