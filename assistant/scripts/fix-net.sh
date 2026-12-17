#!/usr/bin/env bash
# Перезапуск сервера ассистента ВНЕ песочницы (запускать в терминале
# владельца, а не из песочницы агента: там закрыт egress/DNS).
#
# Что делает:
#  1) останавливает старые процессы на :8700;
#  2) поднимает сервер ассистента (scripts/start.sh).
# OmniRoute-шлюз удалён (2026-11-01, T350): провайдеры подключаются напрямую.
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
mkdir -p state/runtime || exit 1
source scripts/server-process.sh

# Защита от гонки двух одновременных перезапусков (12.12, T3664: два
# «Started server process» в 3 с + Errno 48 bind + 10x telegram getUpdates
# Conflict). Lock аналогичен service.lock из start.sh; протухший (старше
# 10 мин — рестарт укладывается в ~90 с) считаем мёртвым и забираем.
FNETLOCK="$ROOT/state/runtime/fix-net.lock"
if ! mkdir "$FNETLOCK" 2>/dev/null; then
  if [ -n "$(find "$FNETLOCK" -maxdepth 0 -mmin +10 2>/dev/null)" ]; then
    rmdir "$FNETLOCK" 2>/dev/null
    mkdir "$FNETLOCK" 2>/dev/null || { echo "✖ fix-net.lock занят — повторите позже"; exit 1; }
  else
    echo "✖ уже выполняется другой fix-net.sh — выхожу"
    exit 0
  fi
fi
trap 'rmdir "$FNETLOCK" 2>/dev/null' EXIT

SERVICE_TARGET="gui/$(id -u)/o3.assistant.server"
USE_LAUNCHD=false
if command -v launchctl >/dev/null 2>&1 && launchctl print "$SERVICE_TARGET" >/dev/null 2>&1; then
  USE_LAUNCHD=true
fi

# launchd сам заменяет только свой процесс. Повторный kill по порту
# после остановки мог оборвать уже прогревающийся новый экземпляр.
echo "== перезапускаю сервер ассистента =="
if [ "$USE_LAUNCHD" = true ]; then
  if ! launchctl kickstart -k "$SERVICE_TARGET"; then
    echo "✖ launchd не смог перезапустить сервис: $SERVICE_TARGET"
    exit 1
  fi
  rm -f state/runtime/server.pid
else
  P="$(assistant_listener)"
  [ -n "$P" ] || P="$(cat state/runtime/server.pid 2>/dev/null || true)"
  bash "$ROOT/scripts/stop.sh" || exit 1
  for _ in $(seq 1 30); do
    assistant_process "$P" || break
    sleep 1
  done
  if assistant_process "$P"; then
    echo "Старый экземпляр ещё завершает работу. Второй не запущен"
    exit 1
  fi
  bash "$ROOT/scripts/start.sh" || exit 1
fi

echo
# Время холодного старта зависит от размера поискового индекса.
echo "== жду готовности сервера =="
HEALTH='нет'
for _ in $(seq 1 120); do
  HEALTH="$(curl -sf -m 3 http://127.0.0.1:8700/api/health)" && break
  sleep 2
done
echo "== Итог =="
echo "Ассистент: http://127.0.0.1:8700 (health: ${HEALTH:-нет})"
if [ -z "$HEALTH" ] || [ "$HEALTH" = 'нет' ]; then
  echo "✖ health не отвечает после перезапуска"
  exit 1
fi
PID="$(assistant_listener)"
[ -z "$PID" ] || echo "Сервер слушает порт 8700 (pid $PID)"
