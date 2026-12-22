#!/bin/bash
# Внешний вотчдог сервиса ассистента (T427/P0-1).
# Запускается launchd каждые 5 мин (см. service-watchdog.plist) ВНЕ сервера:
# сервер, который сам себя не может оживить, вотчдогом быть не может.
#
# Логика:
#   health ok        -> счётчик сбрасывается, выход 0
#   1-й сбой         -> молча ждём (мог быть короткий рестарт)
#   2-й сбой подряд  -> пробуем поднять: bash scripts/start.sh (под service.lock)
#   3-й сбой подряд  -> голос «требуется действие по сервису» + повтор подъёма
#
# Установка (вручную, вне песочницы):
#   cp scripts/service-watchdog.plist ~/Library/LaunchAgents/ozon.assistant.watchdog.plist
#   launchctl load ~/Library/LaunchAgents/ozon.assistant.watchdog.plist
# Проверка: launchctl list | grep assistant

set -u
BASE_URL="${ASSISTANT_BASE_URL:-http://127.0.0.1:8700}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
STATE="$ROOT/state/runtime/watchdog.state"
LOG="$ROOT/state/logs/watchdog.log"

log() { printf '%s %s\n' "$(date -u +%FT%TZ)" "$*" >> "$LOG"; }

fails=0
[ -f "$STATE" ] && fails="$(cat "$STATE" 2>/dev/null || echo 0)"
fails=$(( fails + 0 ))

if curl -sf -m 10 "$BASE_URL/api/health?live=1" >/dev/null 2>&1; then
  if [ "$fails" -gt 0 ]; then
    log "recover: health ok после $fails сбоев"
  fi
  echo 0 > "$STATE"
  exit 0
fi

fails=$(( fails + 1 ))
echo "$fails" > "$STATE"
log "fail#$fails: health недоступен ($BASE_URL)"

if [ "$fails" -ge 2 ]; then
  log "attempt: поднимаю сервис (scripts/start.sh)"
  ( cd "$ROOT" && bash scripts/start.sh >> "$LOG" 2>&1 )
  sleep 20
  if curl -sf -m 10 "$BASE_URL/api/health?live=1" >/dev/null 2>&1; then
    log "recover: сервис поднят вотчдогом"
    echo 0 > "$STATE"
    exit 0
  fi
fi

if [ "$fails" -ge 3 ]; then
  log "alert: голосовое оповещение владельца"
  # голос только на машине владельца; ошибка не страшна
  say -r 220 "Требуется действие по сервису ассистента. Вотчдог не смог поднять сервис автоматически." 2>>"$LOG" || true
fi
exit 1
