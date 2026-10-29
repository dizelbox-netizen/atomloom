#!/usr/bin/env bash
# Перезапуск watchdog индексации с увеличенным порогом зависания (T221).
set -u
D="$(cd "$(dirname "$0")/.." && pwd)"
pkill -f "docindex-watchdog.sh" 2>/dev/null || true
sleep 2
nohup env STALL_MIN=240 bash "$D/scripts/docindex-watchdog.sh" >/dev/null 2>&1 &
sleep 2
echo "watchdog pid=$(pgrep -f "docindex-watchdog.sh" | head -1)"
