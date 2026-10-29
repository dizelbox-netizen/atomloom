#!/usr/bin/env bash
# docindex-ingest.sh [interval_s]
# Постоянный цикл: подпитывает docindex.db новыми строками корпусов
# full-w*.jsonl (офсеты в _ingest-offsets.json). Работает в фоне, пока жив краулер.
# Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
INT="${1:-120}"
OFFS="$DIR/state/knowledge/docindex/_ingest-offsets.json"
[ -f "$OFFS" ] || echo '{}' > "$OFFS"

while true; do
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
for path in sorted(glob.glob(base + '/state/knowledge/docindex/full-w*.jsonl')) + \
            [base + '/state/knowledge/docindex/raw.jsonl']:
    key = os.path.basename(path)
    done = offs.get(key, 0)
    try:
        size = os.path.getsize(path)
    except OSError:
        continue
    if size <= done:
        continue
    n = 0
    # бинарное чтение с errors='replace': офсет мог попасть в середину
    # многобайтового символа (краш цикла → индекс навсегда замирал, T221)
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
  # Страховка от накопления SSO-вкладок (25.10): гасим только ЗАСТРЯВШИЕ
  # вкладки sso.o3.ru (старше 5 минут —	close-stale-sso-tabs.sh). Вкладку
  # владельца, проходящую SSO-редирект (живёт секунды), не трогаем — иначе
  # «открываю вкладки в сафари, а они автоматом закрываются».
  bash "$DIR/scripts/close-stale-sso-tabs.sh" >/dev/null 2>&1
  sleep "$INT"
done
