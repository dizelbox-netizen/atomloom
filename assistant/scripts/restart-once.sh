#!/usr/bin/env bash
# Штатное обновление в перерыве между задачами. Если исполнители заняты,
# stop.sh вернёт 75 без отправки сигналов. Можно повторить позже.
set -euo pipefail
cd "$(dirname "$0")/.."

managed=false
if command -v launchctl >/dev/null && launchctl print "gui/$(id -u)/o3.assistant.server" >/dev/null 2>&1; then
  managed=true
fi

# --wait 300 оставляет циклы на связи и даёт исполнителям пять минут
# закончить уже взятую работу. Пауза не меняет настройки агента и не
# влияет на выбор проверяющего. Мёртвый процесс новых задач не задержит.
# Explicit opt-in to refresh the server's launchd scheduling policy.
# Only stop.sh can do this, under the service lock after the idle check.
stop_args=(--if-idle)
if [ "${1:-}" = --refresh-launchd ]; then
  if [ "$managed" != true ]; then
    echo "[restart] служба launchd не установлена"
    exit 1
  fi
  stop_args+=(--refresh-launchd)
  shift
fi
wait_s=0
if [ "$#" -ne 0 ]; then
  if [ "$#" -ne 2 ] || [ "$1" != "--wait" ] || ! [[ "$2" =~ ^[1-9][0-9]{0,3}$ ]]; then
    echo "Использование: bash scripts/restart-once.sh [--refresh-launchd] [--wait секунды]"
    exit 2
  fi
  wait_s="$2"
fi
# Refresh the private host from the same local library as Studio. Finish the
# build before pausing the queue, and keep the running server on build failure.
check_host=0
if [ -f state/atomloom/managed-host ] && [ -z "${ASSISTANT_ATOMLOOM+x}" ] &&
   [ -z "${ASSISTANT_ATOMLOOM_SOCKET+x}" ] &&
   [ -f "${ATOMLOOM_LIB:-$HOME/go/src/github.com/dizelbox-netizen/atomloom}/go.mod" ] &&
   command -v go >/dev/null; then
  bash scripts/build-atomloom.sh --if-changed
  check_host=1
fi
if [ "$wait_s" -gt 0 ]; then
  mkdir -p state/runtime
  pending=state/runtime/service-restart.pending
  deadline=$(( $(date +%s) + wait_s ))
  if [ -s "$pending" ] && read -r owner until < "$pending" &&
      [[ "$owner" =~ ^[0-9]+$ && "$until" =~ ^[0-9]+$ ]] &&
      { [ "$(date +%s)" -ge "$until" ] || ! kill -0 "$owner" 2>/dev/null; }; then
    rm -f "$pending"
  fi
  if ! (set -C; echo "$$ $deadline" > "$pending") 2>/dev/null; then
    echo "[restart] другой процесс уже ждёт обновления"
    exit 75
  fi
  clear_pending() {
    if [ "$(cat "$pending" 2>/dev/null)" = "$$ $deadline" ]; then rm -f "$pending"; fi
  }
  trap clear_pending EXIT
  trap 'exit 130' INT TERM HUP
  echo "[restart] жду завершения текущих задач, до ${wait_s} с"
fi
while true; do
  if ASSISTANT_CHECK_HOST="$check_host" bash scripts/stop.sh "${stop_args[@]}"; then break; else status=$?; fi
  # Sources can change while another worker owns a lease. Compile outside
  # service.lock, then recheck idle state before switching the service.
  if [ "$status" -eq 76 ] && [ "$check_host" -eq 1 ] && [ "$wait_s" -gt 0 ] &&
     [ "$(date +%s)" -lt "$deadline" ]; then
    bash scripts/build-atomloom.sh --if-changed
    if [ "$(date +%s)" -ge "$deadline" ]; then exit 75; fi
    continue
  fi
  if [ "$status" -ne 75 ] || [ "$wait_s" -eq 0 ] || [ "$(date +%s)" -ge "$deadline" ]; then
    exit "$status"
  fi
  sleep 3
done
if [ "$managed" = true ]; then
  # KeepAlive подхватит порт. Параллельный start.sh здесь поднимает
  # второй экземпляр с теми же сборщиками почты и сообщений.
  echo "[restart] жду сервер под управлением launchd"
else
  for _ in $(seq 1 60); do
    lsof -nP -tiTCP:8700 -sTCP:LISTEN >/dev/null 2>&1 || break
    sleep 0.5
  done
  if lsof -nP -tiTCP:8700 -sTCP:LISTEN >/dev/null 2>&1; then
    echo "[restart] порт по-прежнему занят"
    exit 1
  fi
  bash scripts/start.sh
fi

# Холодная сборка большого индекса может занять несколько минут. Предыдущий процесс может
# ещё отвечать во время остановки, поэтому сверяем и версию кода.
for i in $(seq 1 240); do
  sleep 1
  if curl -sf -m 3 http://127.0.0.1:8700/api/health | python3 -c '
import json, sys
d = json.load(sys.stdin)
sys.exit(0 if d.get("ok") and d.get("code", {}).get("restart_needed") is False else 1)
' 2>/dev/null; then
    echo "[restart] обновлённый сервер готов, проверка $i"
    exit 0
  fi
done
echo "[restart] за 240 проверок сервер не подтвердил запуск новой версии"
exit 1
