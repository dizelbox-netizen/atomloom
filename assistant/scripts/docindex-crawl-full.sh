#!/usr/bin/env bash
# docindex-crawl-full.sh [worker_id] [total_workers]
# Полный обход ВСЕХ страниц ВСЕХ пространств из doc-spaces-top500.json (порядок по n).
# Параллельные воркеры: worker_id 1..total (по умолчанию 1 1). Пространства
# распределяются по модулю (rank % total == worker_id-1).
# Корпус воркера: state/indexes/documents/full-w<id>.jsonl (append).
# Чекпойнт воркера: _full-progress-w<id>.json — можно останавливать и возобновлять.
# Запускать ВНЕ песочницы: POST /api/bridge/exec (лучше под caffeinate -i).
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
W="${1:-1}"
N="${2:-1}"
CORPUS="$ASSISTANT_STATE_DIR/indexes/documents/full-w$W.jsonl"
PROGRESS="$ASSISTANT_STATE_DIR/indexes/documents/_full-progress-w$W.json"
LOG="$ASSISTANT_STATE_DIR/logs/docindex/_full-run-w$W.log"

touch "$CORPUS"
[ -f "$PROGRESS" ] || echo '{}' > "$PROGRESS"

python3 - "$PROGRESS" "$W" "$N" "$DIR" > "$ASSISTANT_STATE_DIR/indexes/documents/_full-queue-w$W.txt" <<'PY'
import json, os, sys
progress = json.load(open(sys.argv[1]))
w = int(sys.argv[2]); total = int(sys.argv[3]); base = sys.argv[4]
sf = os.environ.get('SPACES_FILE', os.environ['ASSISTANT_STATE_DIR'] + '/knowledge/doc-spaces-full.json')
d = json.load(open(os.path.join(base, sf)))
# счётчик страниц: крупные пространства в начало очереди
cnt = {}
try:
    for line in open(os.environ['ASSISTANT_STATE_DIR'] + '/indexes/documents/space-counts.txt', errors='replace'):
        r = json.loads(line)
        if 'total' in r: cnt[r['key']] = r['total']
except OSError:
    pass
left = [(cnt.get(s['key'], 0), s['key']) for s in d['spaces'] if s['key'] not in progress]
left.sort(key=lambda x: -x[0])
import zlib
for c, k in left:
    if zlib.crc32(k.encode()) % total == w - 1:
        print(k)
PY

TOTAL=$(wc -l < "$ASSISTANT_STATE_DIR/indexes/documents/_full-queue-w$W.txt" | tr -d ' ')
echo "queue=$TOTAL $(date -u +%FT%TZ)" >> "$LOG"

while IFS= read -r KEY; do
  [ -z "$KEY" ] && continue
  echo "start $KEY $(date -u +%FT%TZ)" >> "$LOG"
  # watchdog: пространство не может идти дольше SPACETIMEOUT (hang Safari/сети);
  # по таймауту убиваем и osascript (его argv содержит ключ пространства)
  TMP=$(mktemp "$ASSISTANT_STATE_DIR/indexes/documents/.tmp-space.XXXXXX")
  ( MARK="W$W" bash "$DIR/scripts/docindex-crawl-space.sh" "$KEY" 6000 > "$TMP" 2>/dev/null ) & CPID=$!
  ( sleep "${SPACETIMEOUT:-600}"; kill "$CPID" 2>/dev/null; pkill -f "osascript - $KEY" 2>/dev/null ) & KPID=$!
  wait "$CPID" 2>/dev/null
  kill "$KPID" 2>/dev/null
  pkill -f "osascript - $KEY" 2>/dev/null
  OUT=$(cat "$TMP" 2>/dev/null || echo "N=0 ERR=watchdog")
  rm -f "$TMP"
  # одна повторная попытка ТОЛЬКО если совсем ничего не собрали
  case "$OUT" in
    ""|"N=0 "*)
      echo "retry $KEY $(date -u +%FT%TZ)" >> "$LOG"
      sleep 5
      OUT=$(MARK="W$W" bash "$DIR/scripts/docindex-crawl-space.sh" "$KEY" 6000)
      ;;
  esac
  NPG=$(printf '%s\n' "$OUT" | head -1 | sed -n 's/^N=\([0-9]*\).*/\1/p')
  ERR=$(printf '%s\n' "$OUT" | head -1 | sed -n 's/^N=[0-9]* ERR=/ERR=/p')
  if [ -n "$NPG" ] && [ "$NPG" -gt 0 ]; then
    printf '%s\n' "$OUT" | tail -n +2 | grep -v '^$' >> "$CORPUS"
  fi
  # пространство с ошибкой НЕ считаем пройденным (даже с частичным корпусом) —
  # вернётся в очередь при следующем цикле воркера; страницы уже в корпусе,
  # индекс дедуплицирует по page_id
  if [ -n "$ERR" ] && [ "$ERR" != "ERR=" ]; then
    echo "skip-failed $KEY pages=${NPG:-0} $ERR $(date -u +%FT%TZ)" >> "$LOG"
    continue
  fi
  python3 - "$PROGRESS" "$KEY" "${NPG:-0}" "$ERR" <<'PY'
import json, sys, datetime
p = sys.argv[1]; key = sys.argv[2]; n = sys.argv[3]; err = sys.argv[4]
try:
    d = json.load(open(p))
except Exception:
    d = {}
d[key] = {"pages": int(n or 0), "err": err.replace("ERR=", "") or "", "at": datetime.datetime.utcnow().isoformat() + "Z"}
json.dump(d, open(p, "w"), ensure_ascii=False, indent=1)
PY
  echo "done $KEY pages=${NPG:-0} $ERR $(date -u +%FT%TZ)" >> "$LOG"
  sleep 1
done < "$ASSISTANT_STATE_DIR/indexes/documents/_full-queue-w$W.txt"

echo "WORKER $W DONE $(date -u +%FT%TZ)" >> "$LOG"
