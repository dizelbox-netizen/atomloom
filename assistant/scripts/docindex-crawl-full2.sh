#!/usr/bin/env bash
# docindex-crawl-full2.sh <worker_id> <total_workers>
# Генерация 2 (T221): глубокий обход НЕДОБРАННЫХ страниц крупных пространств
# (space-counts.total − записанные в _full-progress-* страницы) через
# docindex-crawl-space3.sh — пагинация живёт внутри вкладки Safari и не умирает
# на глубоких офсетах. Корпус: state/knowledge/docindex/full2-w<id>.jsonl.
# Чекпойнт: _full2-progress-w<id>.json. Инжест — прямо из воркера (offsets).
# Запускать ВНЕ песочницы: POST /api/bridge/exec (nohup ... &).
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
W="${1:-1}"
N="${2:-2}"
CORPUS="$DIR/state/knowledge/docindex/full2-w$W.jsonl"
PROGRESS="$DIR/state/knowledge/docindex/_full2-progress-w$W.json"
LOG="$DIR/state/knowledge/docindex/_full2-run-w$W.log"
OFFS="$DIR/state/knowledge/docindex/_ingest2-offsets.json"

touch "$CORPUS"
[ -f "$PROGRESS" ] || echo '{}' > "$PROGRESS"
[ -f "$OFFS" ] || echo '{}' > "$OFFS"

python3 - "$PROGRESS" "$W" "$N" "$DIR" > "$DIR/state/knowledge/docindex/_full2-queue-w$W.txt" <<'PY'
import json, sys, glob, zlib
prog_path, w, total, base = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4]
progress = {}
try:
    progress = json.load(open(prog_path))
except Exception:
    pass
for p in glob.glob(base + '/state/knowledge/docindex/_full-progress-*.json'):
    try:
        progress.update(json.load(open(p)))
    except Exception:
        pass
cnt = {}
for line in open(base + '/state/knowledge/docindex/space-counts.txt', errors='replace'):
    try:
        r = json.loads(line)
        if 'total' in r:
            cnt[r['key']] = r['total']
    except Exception:
        pass
gaps = []
for k, tot in cnt.items():
    v = progress.get(k, 0)
    done = v.get('pages', 0) if isinstance(v, dict) else v
    gap = tot - done
    if gap > 50:
        gaps.append((gap, k))
gaps.sort(reverse=True)
for gap, k in gaps:
    if zlib.crc32(k.encode()) % total == w - 1:
        print(k)
PY

ingest() {
  python3 - "$DIR" "$OFFS" <<'PY'
import json, sys, glob, os
base, offsp = sys.argv[1], sys.argv[2]
sys.path.insert(0, base + '/scripts')
import importlib.util
spec = importlib.util.spec_from_file_location("docindex", base + '/scripts/docindex.py')
di = importlib.util.module_from_spec(spec)
spec.loader.exec_module(di)
con = di.connect()
offs = json.load(open(offsp))
added = 0
for path in sorted(glob.glob(base + '/state/knowledge/docindex/full2-w*.jsonl')):
    key = os.path.basename(path)
    done = offs.get(key, 0)
    try:
        size = os.path.getsize(path)
    except OSError:
        continue
    if size <= done:
        continue
    n = 0
    with open(path, 'rb') as f:
        f.seek(done)
        for raw in f:
            done = f.tell()
            line = raw.decode('utf-8', 'replace').strip()
            if not line:
                continue
            try:
                di.upsert(con, json.loads(line))
                n += 1
            except Exception:
                pass
    offs[key] = done
    added += n
if added:
    con.commit()
    json.dump(offs, open(offsp, 'w'))
    print(f"ingest2 +{added}", flush=True)
else:
    con.close()
PY
}

ingest || true
TOTAL=$(wc -l < "$DIR/state/knowledge/docindex/_full2-queue-w$W.txt" | tr -d ' ')
echo "queue=$TOTAL $(date -u +%FT%TZ)" >> "$LOG"

while IFS= read -r KEY; do
  [ -z "$KEY" ] && continue
  echo "start $KEY $(date -u +%FT%TZ)" >> "$LOG"
  # страховка от «двойного дрена»: гасим оставшийся osascript по этому пространству
  pkill -f " $KEY 6000 M$W" 2>/dev/null || true
  sleep 1
  OUT=$(MARK="M$W" bash "$DIR/scripts/docindex-crawl-space3.sh" "$KEY" 6000)
  echo "raw $KEY: $(printf '%s\n' "$OUT" | tail -1 | head -c 200)" >> "$LOG"
  NPG=$(printf '%s\n' "$OUT" | tail -1 | sed -n 's/^N=\([0-9]*\).*/\1/p')
  ERR=$(printf '%s\n' "$OUT" | tail -1 | sed -n 's/^N=[0-9]* ERR=/ERR=/p')
  [ -z "$NPG" ] && NPG=0
  if [ "$NPG" -gt 0 ]; then
    printf '%s\n' "$OUT" | tail -n +2 | grep -v '^$' >> "$CORPUS"
  fi
  ingest >> "$LOG" 2>&1
  if [ -n "$ERR" ] && [ "$ERR" != "ERR=" ]; then
    echo "skip-failed $KEY pages=$NPG $ERR $(date -u +%FT%TZ)" >> "$LOG"
    continue
  fi
  python3 - "$PROGRESS" "$KEY" "$NPG" <<'PY'
import json, sys, datetime
p, key, n = sys.argv[1], sys.argv[2], int(sys.argv[3])
try:
    d = json.load(open(p))
except Exception:
    d = {}
d[key] = {"pages": n, "err": "", "at": datetime.datetime.utcnow().isoformat() + "Z"}
json.dump(d, open(p, "w"), ensure_ascii=False, indent=1)
PY
  echo "done $KEY pages=$NPG $(date -u +%FT%TZ)" >> "$LOG"
  sleep 1
done < "$DIR/state/knowledge/docindex/_full2-queue-w$W.txt"

echo "WORKER $W DONE $(date -u +%FT%TZ)" >> "$LOG"
