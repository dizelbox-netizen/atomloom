#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
# Защита от песочницы: из неё запись в $HOME запрещена, headless-агенты
# работать не смогут — отказываемся (см. start.sh и scripts/fix-net.sh)
PROBE="$HOME/.local/share/opencode/log/.rw-probe-$$"
if ! { mkdir -p "${PROBE%/*}" 2>/dev/null && ( : > "$PROBE" ) 2>/dev/null; }; then
  echo "✖ запуск из песочницы агента — попросите владельца выполнить:  ! bash scripts/fix-net.sh" >&2
  exit 1
fi
rm -f "$PROBE" 2>/dev/null || true
# Движок решает ТОЛЬКО подзадачи распараллеленных больших задач; очередь
# разбирают локальные агенты (claude/opencode/codex). Автопилот подзадач:
# ASSISTANT_AUTOPILOT_POLL_S (сек, 0 — выключить).
export ASSISTANT_EXECUTOR="${ASSISTANT_EXECUTOR:-engine}"
export ASSISTANT_AUTOPILOT_POLL_S="${ASSISTANT_AUTOPILOT_POLL_S:-5}"

# launchd не загружает настройки интерактивного shell.
PATH="$HOME/.local/bin:$PATH"
for node_bin in "$HOME"/.nvm/versions/node/*/bin; do
  [ -d "$node_bin" ] && PATH="$node_bin:$PATH"
done
export PATH

# Шторм 17.11 06:33 (46 стартов за 9 мин, все «address already in use»):
# launchd KeepAlive перезапускал run.sh по троттлу ~10 с, пока порт :8700
# держал другой экземпляр, а macOS SO_REUSEADDR допускал двойной бинд
# (два uvicorn «успешно» стартовали -> telegram getUpdates 409).
# Вместо долбёжки бинда — тихо ждём освобождения порта; launchd видит
# живой процесс и не плодит новые попытки.
if nc -z 127.0.0.1 8700 2>/dev/null; then
  echo "порт 8700 занят другим экземпляром — жду освобождения перед стартом uvicorn"
  while nc -z 127.0.0.1 8700 2>/dev/null; do sleep 5; done
  echo "порт 8700 свободен — стартую uvicorn"
fi

# Шторм 19.12 10:34 (39 стартов за 7 мин): легаси-файл валил lifespan
# (data_layout RuntimeError до бинда - порт свободен, guard порта не помогал),
# launchd KeepAlive долбил перезапуски по троттлу ~10 с. Лечим сам цикл:
# если предыдущий старт был меньше 30 с назад - считаем быстрые рестарты
# подряд и наращиваем паузу (30-300 с), чтобы launchd видел живой процесс
# и не плодил попытки. Штамп перезаписывается на каждом старте, счётчик
# сбрасывается сам, как только сервер прожил больше 30 с.
STAMP="state/runtime/.run-start-stamp"
NOW_TS=$(date +%s)
PREV_TS=0; RAPID=0
if [ -f "$STAMP" ]; then
  PREV_TS=$(awk 'NR==1 {print $1}' "$STAMP" 2>/dev/null)
  RAPID=$(awk 'NR==1 {print $2}' "$STAMP" 2>/dev/null)
fi
# битый/пустой штамп не должен валить run.sh под set -e
case "$PREV_TS" in ''|*[!0-9]*) PREV_TS=0;; esac
case "$RAPID" in ''|*[!0-9]*) RAPID=0;; esac
if [ "$((NOW_TS - PREV_TS))" -lt 30 ]; then
  RAPID=$((RAPID + 1))
else
  RAPID=0
fi
mkdir -p "$(dirname "$STAMP")"
printf '%s %s\n' "$NOW_TS" "$RAPID" > "$STAMP"
if [ "$RAPID" -ge 3 ]; then
  PAUSE=$(( (RAPID - 2) * 30 )); [ "$PAUSE" -gt 300 ] && PAUSE=300
  echo "crash-loop guard: $RAPID быстрых стартов подряд - пауза ${PAUSE}s (вероятно, старт падает - см. server.log)"
  sleep "$PAUSE"
fi

if [ -x .venv/bin/uvicorn ]; then
  exec .venv/bin/uvicorn server.main:app --host 127.0.0.1 --port 8700
fi
exec uv run uvicorn server.main:app --host 127.0.0.1 --port 8700
