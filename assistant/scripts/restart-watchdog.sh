#!/bin/bash
# Управляемый рестарт-вотчдог сервера ассистента (T1543, 30.11).
# Дополняет service-watchdog.sh (тот поднимает УПАВШИЙ сервер; этот делает
# КОНТРОЛИРУЕМЫЙ рестарт живого сервера, когда на диске накопились правки,
# которых нет в рантайме). Запускается launchd каждые 5 мин ВНЕ сервера и
# ВНЕ песочницы агентов (сервер, который сам себя не может оживить,
# вотчдогом быть не может; агентам рестарт запрещён правилами цикла).
#
# Рестарт выполняется ТОЛЬКО при одновременном выполнении всех условий:
#   1) активационный гейт: существует state/meta/restart-watchdog.enabled
#      (создаётся только по решению владельца; без файла вотчдог спит);
#   2) /api/health: code.restart_needed = true;
#   3) лаг деплоя (code.newest_mtime − code.proc_started) > ASSISTANT_RESTART_LAG_S
#      (по умолчанию 24 ч — грант владельца от 30.11: «агент рестартует сам
#      при лаге >1 суток», clarify-ответ в T1435);
#   4) очередь пуста: in_progress = 0 и живых аренд нет — рестарт не убьёт
#       решаемые задачи;
#   5) прямо перед рестартом условие 4 перепроверяется (гонка с новым claim);
#   6) захват mkdir-лока (один вотчдог за раз, защита от зависшего прошлого
#      прогона — протухший лок старше 15 мин сносится).
#
# Сам рестарт — bash scripts/fix-net.sh (stop + launchctl kickstart + ожидание
# health). После — проверка постусловия: health отвечает и restart_needed
# сбросился. Не получилось — голосовой алерт владельцу (как в service-watchdog).
#
# Установка (идемпотентно, входит в install-loops.sh):
#   bash scripts/install-loops.sh
# Активация (решение владельца):
#   mkdir -p state/meta && touch state/meta/restart-watchdog.enabled
# Отключение: rm state/meta/restart-watchdog.enabled
# Проверка: launchctl list | grep restart-watchdog

set -u
BASE_URL="${ASSISTANT_BASE_URL:-http://127.0.0.1:8700}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENABLE_FLAG="$ROOT/state/meta/restart-watchdog.enabled"
LAG_S="${ASSISTANT_RESTART_LAG_S:-86400}"
DRY_RUN="${ASSISTANT_RESTART_DRY_RUN:-0}"
LOCK="$ROOT/state/runtime/restart-watchdog.lock"
LOG="$ROOT/state/runtime/restart-watchdog.log"

log() { printf '%s %s\n' "$(date -u +%FT%TZ)" "$*" >> "$LOG"; }

# 1) без гейт-файла вотчдог спит (молча — чтобы не шуметь каждые 5 мин)
[ -f "$ENABLE_FLAG" ] || exit 0

# 6) однопоточность: mkdir-лок, протухший (старше 15 мин) сносим
if ! mkdir "$LOCK" 2>/dev/null; then
  if [ -n "$(find "$LOCK" -maxdepth 0 -mmin +15 2>/dev/null)" ]; then
    log "stale lock: сношу протухший лок прошлого прогона"
    rm -rf "$LOCK"
    mkdir "$LOCK" 2>/dev/null || exit 0
  else
    exit 0
  fi
fi
trap 'rm -rf "$LOCK"' EXIT

# 2-4) состояние из health
H="$(curl -sf -m 10 "$BASE_URL/api/health" 2>/dev/null)" || { log "skip: health недоступен"; exit 0; }
read -r restart_needed in_progress leases lag_s <<EOF
$(python3 -c '
import json, sys
from datetime import datetime, timezone
h = json.load(sys.stdin)
code = h.get("code") or {}
def ts(v):
    if not v:
        return None
    try:
        return datetime.strptime(v, "%Y-%m-%dT%H:%M:%S").replace(tzinfo=timezone.utc)
    except ValueError:
        return None
newest, started = ts(code.get("newest_mtime")), ts(code.get("proc_started"))
lag = int((newest - started).total_seconds()) if newest and started else -1
print(int(bool(code.get("restart_needed"))), h.get("in_progress", 0),
      len(h.get("leases") or {}), lag)
' <<< "$H")
EOF

if [ "$restart_needed" != "1" ]; then
  exit 0  # правок нет — тихо, без шума в логе
fi
if [ "$lag_s" -le "$LAG_S" ]; then
  log "skip: лаг ${lag_s}с ≤ порога ${LAG_S}с — жду (правка ждёт в рантайме недолго)"
  exit 0
fi
if [ "$in_progress" != "0" ] || [ "$leases" != "0" ]; then
  log "skip: очередь занята (in_progress=$in_progress, leases=$leases) — рестарт отложен"
  exit 0
fi

# 5) перепроверка пустой очереди прямо перед действием (гонка с новым claim)
sleep 3
H2="$(curl -sf -m 10 "$BASE_URL/api/health" 2>/dev/null)" || { log "skip: health пропал перед рестартом"; exit 0; }
busy="$(python3 -c '
import json, sys
h = json.load(sys.stdin)
print(int(h.get("in_progress", 0) or 0) + len(h.get("leases") or {}))
' <<< "$H2")"
if [ "$busy" != "0" ]; then
  log "skip: очередь занялась между проверками (busy=$busy) — рестарт отложен"
  exit 0
fi

log "decision: лаг ${lag_s}с > ${LAG_S}с, очередь пуста, restart_needed=1 — рестартую"
if [ "$DRY_RUN" = "1" ]; then
  log "dry-run: рестарт не выполнялся (ASSISTANT_RESTART_DRY_RUN=1)"
  exit 0
fi

# service.lock (тот же протокол, что в start.sh): не рестартить параллельно
# с другим держателем лока (человек, service-watchdog); протухший старше 2 мин
# сносим. Ждём до 60 с, дальше — пропуск до следующего запуска.
SVCLOCK="$ROOT/state/runtime/service.lock"
SVC_ACQUIRED=0
for _ in $(seq 1 12); do
  if mkdir "$SVCLOCK" 2>/dev/null; then echo $$ > "$SVCLOCK/owner"; SVC_ACQUIRED=1; break; fi
  if [ -n "$(find "$SVCLOCK" -maxdepth 0 -mmin +2 2>/dev/null)" ]; then
    rm -rf "$SVCLOCK"; continue
  fi
  sleep 5
done
if [ "$SVC_ACQUIRED" != "1" ]; then
  log "skip: service.lock занят живым процессом 60 с — рестарт отложен"
  exit 0
fi

# ВАЖНО (кросс-ревью T1547, F003): лок отпускаем ДО вызова fix-net.sh —
# его fallback-ветка зовёт start.sh, который берёт service.lock сам; держа
# лок, вотчдог гарантированно уронил бы этот путь. Взаимное исключение с
# человеком обеспечивает сам start.sh (атомарный mkdir внутри).
rm -rf "$SVCLOCK"
( cd "$ROOT" && bash scripts/fix-net.sh >> "$LOG" 2>&1 )
sleep 5
H3="$(curl -sf -m 10 "$BASE_URL/api/health" 2>/dev/null)" || H3=""
rn="$(python3 -c '
import json, sys
try:
    print(int(bool((json.load(sys.stdin).get("code") or {}).get("restart_needed"))))
except Exception:
    print(1)
' <<< "${H3:-}")"
if [ -n "$H3" ] && [ "$rn" = "0" ]; then
  log "done: сервер перезапущен, restart_needed сброшен — правки в рантайме"
else
  log "FAILED: после рестарта health не отвечает или restart_needed остался (rn=$rn) — алерт владельцу"
  say -r 220 "Рестарт-вотчдог не смог обновить сервер ассистента. Требуется ручное действие." 2>>"$LOG" || true
  exit 1
fi
