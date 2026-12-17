#!/usr/bin/env bash
# docindex-ingest2.sh [interval_s]
# Постоянный цикл: подпитывает docindex.db из full2-w*.jsonl (offsets в
# _ingest2-offsets.json). Работает в фоне, пока жив краулер генерации 2.
# Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
INT="${1:-60}"
OFFS="$ASSISTANT_STATE_DIR/indexes/documents/_ingest2-offsets.json"
[ -f "$OFFS" ] || echo '{}' > "$OFFS"

while true; do
  # T442: быстрый выход — full2-корпуса не менялись, python не нужен.
  CUR=$(stat -f "%z" "$ASSISTANT_STATE_DIR"/indexes/documents/full2-w*.jsonl 2>/dev/null | tr '\n' ' ')
  PREV=$(cat "$ASSISTANT_STATE_DIR/indexes/documents/_ingest2-sizes.txt" 2>/dev/null || echo x)
  if [ -n "$CUR" ] && [ "$CUR" = "$PREV" ]; then
    sleep "$INT"
    continue
  fi
  [ -n "$CUR" ] && printf '%s' "$CUR" > "$ASSISTANT_STATE_DIR/indexes/documents/_ingest2-sizes.txt"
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
for path in sorted(glob.glob(os.environ['ASSISTANT_STATE_DIR'] + '/indexes/documents/full2-w*.jsonl')):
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
    print(f"{added} pages added", flush=True)
else:
    con.close()
PY
  sleep "$INT"
done
