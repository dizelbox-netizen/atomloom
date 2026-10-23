#!/usr/bin/env bash
# Идемпотентная установка launchd-автозапуска headless-циклов ассистента
# (opencode + claude). После перезагрузки или падения цикла macOS сам
# перезапустит его (KeepAlive) — очередь задач разбирается непрерывно,
# независимо от интерактивных сессий ИИ-агентов.
#
#   bash scripts/install-loops.sh
set -euo pipefail
cd "$(dirname "$0")"
LAUNCH_DIR="$HOME/Library/LaunchAgents"

# сам сервер (o3.assistant.server) — тоже launchd: переживает сессии и перезагрузку
srv_plist="assistant.server.plist"
srv_src="$(pwd)/${srv_plist}"
srv_dst="${LAUNCH_DIR}/o3.assistant.server.plist"
if [ -f "$srv_src" ]; then
  mkdir -p "$LAUNCH_DIR"
  cp -f "$srv_src" "$srv_dst"
  launchctl unload "$srv_dst" 2>/dev/null || true
  launchctl load "$srv_dst"
  echo "✔ сервер: launchd загружен ($srv_dst)"
fi

for agent in opencode claude; do
  plist="assistant.agent-loop.${agent}.plist"
  src="$(pwd)/${plist}"
  dst="${LAUNCH_DIR}/${plist}"
  [ -f "$src" ] || { echo "✖ нет $src"; exit 1; }
  mkdir -p "$LAUNCH_DIR"
  cp -f "$src" "$dst"
  launchctl unload "$dst" 2>/dev/null || true
  launchctl load "$dst"
  echo "✔ $agent: launchd загружен ($dst)"
done

# вотч дежурства OMS: опрос новых тредов каждые 45 с (KeepAlive)
plist="assistant.duty-watch.plist"
src="$(pwd)/${plist}"
dst="${LAUNCH_DIR}/o3.assistant.duty-watch.plist"
if [ -f "$src" ]; then
  cp -f "$src" "$dst"
  launchctl unload "$dst" 2>/dev/null || true
  launchctl load "$dst"
  echo "✔ duty-watch: launchd загружен ($dst)"
else
  echo "⚠ нет $src — вотч дежурства не установлен"
fi

echo "Проверка:"
launchctl list 2>/dev/null | grep -E 'assistant\.(agent-loop|duty-watch)' || true
