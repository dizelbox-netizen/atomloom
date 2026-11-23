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

if [ -x .venv/bin/uvicorn ]; then
  exec .venv/bin/uvicorn server.main:app --host 127.0.0.1 --port 8700
fi
exec uv run uvicorn server.main:app --host 127.0.0.1 --port 8700
