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
pids="$(lsof -nP -ti tcp:8700 2>/dev/null || true)"
[ -n "$pids" ] && kill $pids 2>/dev/null || true
for _ in $(seq 1 10); do
  port="$(lsof -nP -ti tcp:8700 2>/dev/null || true)"
  if { [ -z "$P" ] || ! kill -0 "$P" 2>/dev/null; } && [ -z "$port" ]; then
    break
  fi
  sleep 1
done
# не умер за 10 с (graceful shutdown завис на фоновых задачах) — добиваем
port="$(lsof -nP -ti tcp:8700 2>/dev/null || true)"
{ [ -n "$P" ] && kill -0 "$P" 2>/dev/null; } && kill -9 "$P" 2>/dev/null || true
[ -n "$port" ] && kill -9 $port 2>/dev/null || true
rm -f "$PIDFILE"

# --- 2/2 старт сервера -------------------------------------------------------
echo "== стартую сервер ассистента =="
bash "$ROOT/scripts/start.sh" || true

echo
echo "== Итог =="
echo "Ассистент: http://127.0.0.1:8700 (health: $(curl -s -m 3 http://127.0.0.1:8700/api/health || echo 'нет'))"
