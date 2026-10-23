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
exec uv run uvicorn server.main:app --host 127.0.0.1 --port 8700
