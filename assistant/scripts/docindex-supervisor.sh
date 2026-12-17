#!/usr/bin/env bash
# docindex-supervisor.sh [total_workers]
# Супервизор полного обхода: держит воркеры docindex-crawl-full.sh (1..N),
# цикл подпитки docindex-ingest.sh и caffeinate от засыпания Mac.
# Каждые 60 c проверяет живость и перезапускает умерших (чекпойнты делают
# перезапуск безопасным). Завершается, когда все 500 пространств в чекпойнтах.
# Запускать ВНЕ песочницы: POST /api/bridge/exec (nohup ... &).
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
N="${1:-3}"
LOG="$ASSISTANT_STATE_DIR/logs/docindex/_supervisor.log"

say() { echo "$(date -u +%FT%TZ) $*" >> "$LOG"; }

# caffeinate: не давать Mac уснуть во время обхода (24 ч)
if ! pgrep -f "caffeinate -i -t 86400" >/dev/null 2>&1; then
  nohup caffeinate -i -t 86400 >/dev/null 2>&1 &
  say "caffeinate started"
fi

while true; do
  # воркеры
  BT="$ASSISTANT_STATE_DIR/indexes/documents/_supervisor-restarts"
  mkdir -p "$BT"
  for w in $(seq 1 "$N"); do
    if ! pgrep -f "docindex-crawl-full.sh $w $N" >/dev/null 2>&1; then
      # завершён ли весь обход (все пространства в чекпойнте воркера)?
      LEFT=$(python3 - "$ASSISTANT_STATE_DIR/indexes/documents/_full-progress-w$w.json" "$w" "$N" "$DIR" <<'PY'
import json, sys
try:
    progress = json.load(open(sys.argv[1]))
except Exception:
    progress = {}
w = int(sys.argv[2]); total = int(sys.argv[3]); base = sys.argv[4]
# T442: считаем РОВНО как воркер (docindex-crawl-full.sh): та же база
# пространств (SPACES_FILE) и то же распределение crc32(key) % total.
# Прежний расчёт (top500 + i % total) расходился с воркером и давал
# фантомные 68/73 — supervisor перезапускал мёртвый цикл каждые 60 c
# (22962 перезапуска с 23.10, каждый — 2 bash + 2 python3 впустую).
import os as _os, zlib as _zlib
sf = _os.environ.get('SPACES_FILE', _os.environ['ASSISTANT_STATE_DIR'] + '/knowledge/doc-spaces-full.json')
d = json.load(open(_os.path.join(base, sf)))
left = sum(1 for s in d['spaces'] if _zlib.crc32(s['key'].encode()) % total == w - 1 and s['key'] not in progress)
print(left)
PY
)
      if [ "$LEFT" = "0" ]; then
        say "worker $w: всё пройдено"
      elif [ -f "$BT/$w" ] && [ $(( $(date +%s) - $(cat "$BT/$w" 2>/dev/null || echo 0) )) -lt ${WORKER_BACKOFF_S:-600} ]; then
        # T442: воркер перезапускался недавно и снова умер — бэкофф,
        # чтобы падающий воркер не перезапускался каждые 60 c
        say "worker $w не жив (осталось $LEFT) — бэкофф ${WORKER_BACKOFF_S:-600} c"
      else
        say "worker $w не жив (осталось $LEFT) — перезапуск"
        date +%s > "$BT/$w"
        nohup bash "$DIR/scripts/docindex-crawl-full.sh" "$w" "$N" \
          >/dev/null 2>>"$ASSISTANT_STATE_DIR/logs/docindex/_full-run-w$w.err" &
      fi
    fi
  done
  # подпитка индекса
  if ! pgrep -f "docindex-ingest.sh" >/dev/null 2>&1; then
    say "ingest не жив — перезапуск"
    nohup bash "$DIR/scripts/docindex-ingest.sh" 120 \
      >/dev/null 2>>"$ASSISTANT_STATE_DIR/logs/docindex/_ingest.err" &
  fi
  # подпитка индекса генерации 2 (T221)
  if ! pgrep -f "docindex-ingest2.sh" >/dev/null 2>&1; then
    say "ingest2 не жив — перезапуск"
    nohup bash "$DIR/scripts/docindex-ingest2.sh" 60 \
      >/dev/null 2>>"$ASSISTANT_STATE_DIR/logs/docindex/_ingest2.err" &
  fi
  sleep 60
done
