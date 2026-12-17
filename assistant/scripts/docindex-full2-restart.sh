#!/usr/bin/env bash
# Перезапуск воркеров full2 (T221): гасит ВСЕ старые воркеры full2 и их
# osascript-дрены, поднимает свежие 1 и 2. Запускать ВНЕ песочницы.
set -u
D="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$D/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
DOC="$ASSISTANT_STATE_DIR/indexes/documents"
# все bash-воркеры full2
for p in $(pgrep -f "docindex-crawl-full2.sh" 2>/dev/null); do
  kill "$p" 2>/dev/null || true
done
# все space3/osascript по маркерам M1/M2
pkill -f "docindex-crawl-space3.sh" 2>/dev/null || true
for w in 1 2; do
  pkill -f "6000 M$w" 2>/dev/null || true
done
sleep 3
nohup bash "$D/scripts/docindex-crawl-full2.sh" 1 2 >>"$ASSISTANT_STATE_DIR/logs/docindex/_full2-run-w1.err" 2>&1 &
echo $! > "$DOC/_full2-w1.pid"
nohup bash "$D/scripts/docindex-crawl-full2.sh" 2 2 >>"$ASSISTANT_STATE_DIR/logs/docindex/_full2-run-w2.err" 2>&1 &
echo $! > "$DOC/_full2-w2.pid"
sleep 3
echo "w1=$(cat "$DOC/_full2-w1.pid") w2=$(cat "$DOC/_full2-w2.pid")"
