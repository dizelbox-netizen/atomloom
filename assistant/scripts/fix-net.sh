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

SERVICE_TARGET="gui/$(id -u)/o3.assistant.server"
USE_LAUNCHD=false
if command -v launchctl >/dev/null 2>&1 && launchctl print "$SERVICE_TARGET" >/dev/null 2>&1; then
  USE_LAUNCHD=true
fi

listener_pids() { lsof -nP -tiTCP:8700 -sTCP:LISTEN 2>/dev/null || true; }

# --- 1/2 остановить старый сервер --------------------------------------------
# ВАЖНО: uvicorn при SIGTERM закрывает порт сразу, но умирает ещё 30+ с
# (graceful shutdown ждёт фоновые задачи). Если ждать только освобождения
# порта, start.sh увидит живой pidfile и выйдет с «сервис уже запущен» —
# рестарт «срабатывал» лишь с 5-6-й попытки (бага 04.11). Поэтому: убиваем и
# по pidfile, и по порту, ждём СМЕРТИ процесса до 10 с, потом SIGKILL.
echo "== останавливаю процессы :8700 =="
PIDFILE="$ROOT/state/runtime/server.pid"
P=""
[ -f "$PIDFILE" ] && P="$(cat "$PIDFILE" 2>/dev/null)"
[ -n "$P" ] && kill "$P" 2>/dev/null || true
pids="$(listener_pids)"
[ -n "$pids" ] && kill $pids 2>/dev/null || true
for _ in $(seq 1 10); do
  port="$(listener_pids)"
  if { [ -z "$P" ] || ! kill -0 "$P" 2>/dev/null; } && [ -z "$port" ]; then
    break
  fi
  sleep 1
done
# не умер за 10 с (graceful shutdown завис на фоновых задачах) — добиваем
port="$(listener_pids)"
{ [ -n "$P" ] && kill -0 "$P" 2>/dev/null; } && kill -9 "$P" 2>/dev/null || true
[ -n "$port" ] && kill -9 $port 2>/dev/null || true
rm -f "$PIDFILE"

# --- 2/2 старт сервера -------------------------------------------------------
echo "== стартую сервер ассистента =="
if [ "$USE_LAUNCHD" = true ]; then
  if ! launchctl kickstart -k "$SERVICE_TARGET"; then
    echo "✖ launchd не смог перезапустить сервис: $SERVICE_TARGET"
    exit 1
  fi
else
  bash "$ROOT/scripts/start.sh" || exit 1
fi

echo
# 11.11: uvicorn стартует 9-30 с («Waiting for application startup»), а
# проверка ниже била один раз с таймаутом 3 с — гонка, «health: нет» при
# рабочем сервере. Ждём готовности до 40 с.
echo "== жду health (до 40 с) =="
HEALTH='нет'
for _ in $(seq 1 20); do
  HEALTH="$(curl -sf -m 3 http://127.0.0.1:8700/api/health)" && break
  sleep 2
done
echo "== Итог =="
echo "Ассистент: http://127.0.0.1:8700 (health: ${HEALTH:-нет})"
if [ -z "$HEALTH" ] || [ "$HEALTH" = 'нет' ]; then
  echo "✖ health не отвечает после перезапуска"
  exit 1
fi
