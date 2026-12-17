#!/usr/bin/env bash
# Идемпотентная установка launchd-автозапуска headless-циклов ассистента
# (opencode + claude). После перезагрузки или падения цикла macOS сам
# перезапустит его (KeepAlive) — очередь задач разбирается непрерывно,
# независимо от интерактивных сессий ИИ-агентов.
#
#   bash scripts/install-loops.sh
set -euo pipefail
if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$1" != --server-only ]; }; then
  echo "Использование: bash scripts/install-loops.sh [--server-only]" >&2
  exit 2
fi
SERVER_ONLY=false
[ "${1:-}" = --server-only ] && SERVER_ONLY=true
cd "$(dirname "$0")"
mkdir -p ../state/logs ../state/runtime
LAUNCH_DIR="${ASSISTANT_LAUNCH_DIR:-$HOME/Library/LaunchAgents}"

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

if [ "$SERVER_ONLY" = true ]; then
  exit 0
fi

# Универсальный список агентов (25.10, владелец: claude/codex/opencode —
# любой набор; задачи берут только фактически работоспособные — probe-пинг
# в agent-loop.sh). Отсутствующий plist — пропускаем с предупреждением,
# а не падаем: агент без plist просто не держится launchd.
for agent in opencode claude codex; do
  plist="assistant.agent-loop.${agent}.plist"
  src="$(pwd)/${plist}"
  dst="${LAUNCH_DIR}/${plist}"
  if [ ! -f "$src" ]; then
    echo "⚠ нет $src — цикл $agent не устанавливается (это ок, если агент не используется)"
    continue
  fi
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

# рестарт-вотчдог (T1543): контролируемый рестарт при лаге деплоя —
# действует только с гейт-файлом state/meta/restart-watchdog.enabled
plist="restart-watchdog.plist"
src="$(pwd)/${plist}"
dst="${LAUNCH_DIR}/o3.assistant.restart-watchdog.plist"
if [ -f "$src" ]; then
  mkdir -p "$LAUNCH_DIR"
  cp -f "$src" "$dst"
  launchctl unload "$dst" 2>/dev/null || true
  launchctl load "$dst"
  # скрипт работает из scripts/ — гейт-файл ищем в корне репозитория
  ROOT="$(cd .. && pwd)"
  if [ -f "$ROOT/state/meta/restart-watchdog.enabled" ]; then
    echo "✔ restart-watchdog: launchd загружен, гейт-файл есть — АКТИВЕН"
  else
    echo "✔ restart-watchdog: launchd загружен, гейт-файла нет — спит (активация: touch state/meta/restart-watchdog.enabled)"
  fi
else
  echo "⚠ нет $src — рестарт-вотчдог не установлен"
fi

echo "Проверка:"
launchctl list 2>/dev/null | grep -E 'assistant\.(agent-loop|duty-watch|restart-watchdog)' || true
