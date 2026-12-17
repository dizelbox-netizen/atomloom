#!/usr/bin/env bash
# docindex-watchdog.sh — постоянный надзор за индексацией документации (T221).
# Каждые 3 минуты: супервизор/ingest живы? корпус растёт? При зависании >40 мин —
# рестарт воркеров (свежие вкладки). Раз в 30 мин — прогресс в чат задачи T221.
# Запускать ВНЕ песочницы: nohup bash scripts/docindex-watchdog.sh &
# После перезагрузки Mac — запустить заново той же командой.
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
DOC="$ASSISTANT_STATE_DIR/indexes/documents"
WLOG="$ASSISTANT_STATE_DIR/logs/docindex/_watchdog.log"
BASE="http://127.0.0.1:8700"
TASK="2026-10-23-T221"
STALL_MIN="${STALL_MIN:-240}"

say() { echo "$(date -u +%FT%TZ) $*" >> "$WLOG"; }

# T442: размер корпусов вместо wc -l — раньше каждые 3 минуты целиком
# читалось ~62 МБ jsonl ради счётчика строк; stat читает только inode.
corpus_size() { stat -f "%z" "$DOC"/full-w*.jsonl "$DOC"/full2-w*.jsonl 2>/dev/null | awk '{s+=$1} END {print s+0}'; }

last_change="$DOC/_watchdog.lastchange"
last_count="$DOC/_watchdog.lastcount"
last_note=0
prev_count="$(cat "$last_count" 2>/dev/null || echo 0)"
cur_count="$prev_count"
[ -f "$last_change" ] || date +%s > "$last_change"

say "watchdog запущен (корпус: $(corpus_size) байт)"

while true; do
  sleep 180

  # 1) супервизор
  if ! pgrep -f "docindex-supervisor.sh" >/dev/null 2>&1; then
    say "супервизор умер — поднимаю"
    nohup bash "$DIR/scripts/docindex-supervisor.sh" 2 >> "$ASSISTANT_STATE_DIR/logs/docindex/_supervisor.err" &
    sleep 5
  fi

  # 2) прогресс корпуса
  cur_count="$(corpus_size)"
  if [ "$cur_count" != "$prev_count" ]; then
    date +%s > "$last_change"
    prev_count="$cur_count"
    echo "$cur_count" > "$last_count"
  else
    age=$(( $(date +%s) - $(cat "$last_change" 2>/dev/null || echo 0) ))
    if [ "$age" -ge $(( STALL_MIN * 60 )) ]; then
      say "зависание ${STALL_MIN}+ мин (корпус: $cur_count) — рестарт воркеров (свежие вкладки)"
      date +%s > "$last_change"   # не спамить рестартами каждые 3 мин
      pkill -f "docindex-crawl-full.sh" 2>/dev/null
      sleep 2
      pkill -f "osascript -" 2>/dev/null
    fi
  fi

  # 3) прогресс в чат задачи раз в 30 мин
  now=$(date +%s)
  if [ $(( now - last_note )) -ge 1800 ]; then
    last_note=$now
    # T442: корпус не менялся с прошлого отчёта — python-замеры не нужны
    if [ "$cur_count" = "$(cat "$DOC/_watchdog.lastcount" 2>/dev/null)" ]; then
      say "прогресс: без изменений (корпус=$cur_count байт)"
      continue
    fi
    IDX=$(python3 "$DIR/scripts/docindex.py" stats 2>/dev/null | head -1 | grep -o '[0-9]\+' | head -1)
    DONE=$(python3 - <<PY
import json, glob
n = 0
for p in glob.glob('$DOC/_full-progress-w*.json'):
    try:
        d = json.load(open(p))
        n += sum(1 for v in d.values() if v.get('pages'))
    except Exception: pass
print(n)
PY
)
    # автоотчёты больше не публикуются в чат задачи (T221, 26.10): автоотчёты
    # воспринимались как «задача не решена» и переоткрывали её; прогресс
    # остаётся в _watchdog.log и автоинкременте индекса.
    say "прогресс: индекс=${IDX:-?} закрыто=${DONE:-?}/539 корпус=$cur_count байт"
  fi
done
