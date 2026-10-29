#!/usr/bin/env bash
# docindex-supervisor.sh [total_workers]
# Супервизор полного обхода: держит воркеры docindex-crawl-full.sh (1..N),
# цикл подпитки docindex-ingest.sh и caffeinate от засыпания Mac.
# Каждые 60 c проверяет живость и перезапускает умерших (чекпойнты делают
# перезапуск безопасным). Завершается, когда все 500 пространств в чекпойнтах.
# Запускать ВНЕ песочницы: POST /api/bridge/exec (nohup ... &).
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
N="${1:-3}"
LOG="$DIR/state/knowledge/docindex/_supervisor.log"

say() { echo "$(date -u +%FT%TZ) $*" >> "$LOG"; }

# caffeinate: не давать Mac уснуть во время обхода (24 ч)
if ! pgrep -f "caffeinate -i -t 86400" >/dev/null 2>&1; then
  nohup caffeinate -i -t 86400 >/dev/null 2>&1 &
  say "caffeinate started"
fi

while true; do
  # воркеры
  for w in $(seq 1 "$N"); do
    if ! pgrep -f "docindex-crawl-full.sh $w $N" >/dev/null 2>&1; then
      # завершён ли весь обход (все пространства в чекпойнте воркера)?
      LEFT=$(python3 - "$DIR/state/knowledge/docindex/_full-progress-w$w.json" "$w" "$N" "$DIR" <<'PY'
import json, sys
try:
    progress = json.load(open(sys.argv[1]))
except Exception:
    progress = {}
w = int(sys.argv[2]); total = int(sys.argv[3]); base = sys.argv[4]
d = json.load(open(base + '/state/knowledge/doc-spaces-top500.json'))
left = sum(1 for i, s in enumerate(d['spaces']) if i % total == w - 1 and s['key'] not in progress)
print(left)
PY
)
      if [ "$LEFT" = "0" ]; then
        say "worker $w: всё пройдено"
      else
        say "worker $w не жив (осталось $LEFT) — перезапуск"
        nohup bash "$DIR/scripts/docindex-crawl-full.sh" "$w" "$N" \
          >/dev/null 2>>"$DIR/state/knowledge/docindex/_full-run-w$w.err" &
      fi
    fi
  done
  # подпитка индекса
  if ! pgrep -f "docindex-ingest.sh" >/dev/null 2>&1; then
    say "ingest не жив — перезапуск"
    nohup bash "$DIR/scripts/docindex-ingest.sh" 120 \
      >/dev/null 2>>"$DIR/state/knowledge/docindex/_ingest.err" &
  fi
  # подпитка индекса генерации 2 (T221)
  if ! pgrep -f "docindex-ingest2.sh" >/dev/null 2>&1; then
    say "ingest2 не жив — перезапуск"
    nohup bash "$DIR/scripts/docindex-ingest2.sh" 60 \
      >/dev/null 2>>"$DIR/state/knowledge/docindex/_ingest2.err" &
  fi
  sleep 60
done
