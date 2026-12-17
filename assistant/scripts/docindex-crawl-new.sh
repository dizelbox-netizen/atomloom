#!/usr/bin/env bash
# docindex-crawl-new.sh — разовый обход 24 новых пространств, найденных
# сканом пабликов чатзона (state/indexes/documents/chatzone-scan/).
# Корпус — full-w9.jsonl (его подхватывает штатный docindex-ingest.sh).
# MARK=NEW, чтобы не пересекаться по вкладке с воркерами W1/W2.
# Запускать ВНЕ песочницы: POST /api/bridge/exec (nohup ... &).
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
DOC="$ASSISTANT_STATE_DIR/indexes/documents"
CORPUS="$DOC/full-w9.jsonl"
LOG="$ASSISTANT_STATE_DIR/logs/docindex/_new-spaces.log"

KEYS="CORPIT FTO IDM ITDOC MAPS METAZON NHL OG OZONID PAY QCMP RMSLOG SMA SMAR SOMOP SOXP TARS TMSX TravelHotel VIDEO WMSA"

for KEY in $KEYS; do
  echo "start $KEY $(date -u +%FT%TZ)" >> "$LOG"
  TMP=$(mktemp "$ASSISTANT_STATE_DIR/indexes/documents/.tmp-new.XXXXXX")
  # таймаут на пространство (как в crawl-full): Safari вешается намертво,
  # синхронный вызов без таймаута стоял всю ночь на CORPIT
  ( MARK="NEW" bash "$DIR/scripts/docindex-crawl-space.sh" "$KEY" 6000 > "$TMP" 2>/dev/null ) & CPID=$!
  ( sleep 1800; kill "$CPID" 2>/dev/null; pkill -f "osascript - $KEY" 2>/dev/null ) & KPID=$!
  wait "$CPID" 2>/dev/null
  kill "$KPID" 2>/dev/null
  pkill -f "osascript - $KEY" 2>/dev/null
  NPG=$(head -1 "$TMP" | sed -n 's/^N=\([0-9]*\).*/\1/p')
  ERR=$(head -1 "$TMP" | sed -n 's/^N=[0-9]* ERR=/ERR=/p')
  if [ -n "$NPG" ] && [ "$NPG" -gt 0 ]; then
    tail -n +2 "$TMP" | grep -v '^$' >> "$CORPUS"
  fi
  rm -f "$TMP"
  echo "done $KEY pages=${NPG:-0} ${ERR:-} $(date -u +%FT%TZ)" >> "$LOG"
  sleep 1
done
echo "ALL DONE $(date -u +%FT%TZ)" >> "$LOG"
