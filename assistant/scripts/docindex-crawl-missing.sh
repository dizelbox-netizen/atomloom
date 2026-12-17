#!/usr/bin/env bash
# docindex-crawl-missing.sh [worker_id] [total_workers]
# Повторный проход T221 по пространствам с недобором (_verify-missing.txt —
# результат сверки CQL totalSize против собранного). Воркеры берут пространства
# по модулю, от самых крупных. Корпус: full-w<3+id>.jsonl (попадает в глоб
# docindex-ingest.sh), чекпойнт: _missing-progress-w<id>.json.
# Краулер пространства: docindex-crawl-space2.sh (JS-пагинация с ретраями).
# Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
DX="$ASSISTANT_STATE_DIR/indexes/documents"
W="${1:-1}"
N="${2:-1}"
CORPUS="$DX/full-w$((W+3)).jsonl"
PROGRESS="$DX/_missing-progress-w$W.json"
LOG="$ASSISTANT_STATE_DIR/logs/docindex/_missing-run-w$W.log"

touch "$CORPUS"
[ -f "$PROGRESS" ] || echo '{}' > "$PROGRESS"

# очередь: пространства из _verify-missing.txt, которых ещё нет в чекпойнте,
# сортировка по totalSize по убыванию (крупные — первыми)
python3 - "$PROGRESS" "$W" "$N" "$DX" > "$DX/_missing-queue-w$W.txt" <<'PY'
import json, sys
prog, w, n, dx = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4]
done = set(json.load(open(prog)))
rows = []
for line in open(dx + '/_verify-missing.txt'):
    parts = line.rstrip('\n').split('\t')
    if len(parts) < 2:
        continue
    k, ts = parts[0], int(parts[1] or 0)
    if k not in done:
        rows.append((ts, k))
rows.sort(reverse=True)
for i, (ts, k) in enumerate(rows):
    if i % n == w - 1:
        print(k)
PY

TOTAL=$(wc -l < "$DX/_missing-queue-w$W.txt" | tr -d ' ')
echo "queue=$TOTAL $(date -u +%FT%TZ)" >> "$LOG"

while IFS= read -r KEY; do
  [ -z "$KEY" ] && continue
  echo "start $KEY $(date -u +%FT%TZ)" >> "$LOG"
  # JSONL сразу дописывается в корпус воркера (space2 с outfile), наружу — N=
  OUT=$(MARK="M$W" bash "$DIR/scripts/docindex-crawl-space2.sh" "$KEY" 6000 "$CORPUS" 2>/dev/null)
  NPG=$(printf '%s\n' "$OUT" | grep '^N=' | tail -1 | sed -n 's/^N=\([0-9]*\).*/\1/p')
  ERR=$(printf '%s\n' "$OUT" | grep '^N=' | tail -1 | sed -n 's/^N=[0-9]* ERR=//p')
  # в чекпойнт — только чисто собранные (без ошибок): с ошибками пространство
  # вернётся в очередь при следующем запуске воркера
  if [ -n "$NPG" ] && [ "$NPG" -gt 0 ] && [ -z "$ERR" ]; then
    python3 - "$PROGRESS" "$KEY" "$NPG" <<'PY'
import json, sys, datetime
p, key, n = sys.argv[1], sys.argv[2], sys.argv[3]
try:
    d = json.load(open(p))
except Exception:
    d = {}
d[key] = {"pages": int(n), "at": datetime.datetime.utcnow().isoformat() + "Z"}
json.dump(d, open(p, "w"), ensure_ascii=False, indent=1)
PY
    echo "done $KEY pages=$NPG $(date -u +%FT%TZ)" >> "$LOG"
  else
    echo "fail $KEY N=${NPG:-0} ERR=$ERR $(date -u +%FT%TZ)" >> "$LOG"
  fi
  sleep 1
done < "$DX/_missing-queue-w$W.txt"

echo "WORKER $W DONE $(date -u +%FT%TZ)" >> "$LOG"
