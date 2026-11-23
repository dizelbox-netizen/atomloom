#!/bin/bash
# Уборка зомби-серверов (T619, 08.11): uvicorn-инстансы server.main:app на
# портах, отличных от штатного :8700, остаются после жёстко убитых E2E/стендов
# (инцидент 06.11: два зомби с ~44 ч CPU каждый шарили state/ и писали
# бэкапы параллельно с основным сервером).
# Использование: kill-stale-uvicorn.sh [--kill]   (без --kill — только показать)
set -u
PORT_RE='server\.main:app'
MAIN_PORT="${ASSISTANT_PORT:-8700}"
ACT=0
[ "${1:-}" = "--kill" ] && ACT=1

found=0
while read -r pid; do
  [ -z "$pid" ] && continue
  # какой порт слушает этот процесс (если никакой — не сервер, пропускаем)
  port="$(lsof -nP -a -p "$pid" -iTCP -sTCP:LISTEN 2>/dev/null \
    | awk '/LISTEN/{print $9}' | grep -o '[0-9]*$' | head -1)"
  if [ -z "$port" ]; then
    echo "pid $pid: не слушает TCP — не сервер, пропускаю"
    continue
  fi
  if [ "$port" = "$MAIN_PORT" ]; then
    echo "pid $pid: порт $MAIN_PORT (основной) — не трогаю"
    continue
  fi
  found=$((found + 1))
  if [ "$ACT" = "1" ]; then
    echo "pid $pid: ЗОМБИ на порту $port — kill"
    kill "$pid" 2>/dev/null || true
  else
    echo "pid $pid: зомби на порту $port (dry-run, запуск с --kill для удаления)"
  fi
done < <(pgrep -f "$PORT_RE" | grep -v "^$$\$")

if [ "$found" = "0" ]; then
  echo "зомби-серверов нет (основной :$MAIN_PORT не тронут)"
fi
[ "$ACT" = "1" ] && sleep 1
exit 0
