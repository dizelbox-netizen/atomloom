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
  # T442: быстрый выход — корпуса не менялись с прошлого тика, python
  # не запускаем (спавн python3 + импорт модуля + коннект к sqlite
  # каждые 120 c при пустом обходе — чистый расход впустую).
  CUR=$(stat -f "%z" "$DIR"/state/knowledge/docindex/full-w*.jsonl \
    "$DIR"/state/knowledge/docindex/raw.jsonl 2>/dev/null | tr '\n' ' ')
  PREV=$(cat "$DIR/state/knowledge/docindex/_ingest-sizes.txt" 2>/dev/null || echo x)
  if [ -n "$CUR" ] && [ "$CUR" = "$PREV" ]; then
    bash "$DIR/scripts/close-stale-sso-tabs.sh" >/dev/null 2>&1
    sleep "$INT"
    continue
  fi
  [ -n "$CUR" ] && printf '%s' "$CUR" > "$DIR/state/knowledge/docindex/_ingest-sizes.txt"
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
  # T442: чистка застрявших SSO-вкладок нужна только пока жив краулер
  # (вкладки открывает он); без краулера osascript к Safari каждые
  # 120 c — пустой расход. Раз в час всё же проходим — страховка.
  NOW_S=$(date +%s)
  LAST_SSO=$(cat "$DIR/state/knowledge/docindex/_sso-cleanup.last" 2>/dev/null || echo 0)
  if pgrep -f "docindex-crawl" >/dev/null 2>&1 || [ $(( NOW_S - LAST_SSO )) -ge 3600 ]; then
    bash "$DIR/scripts/close-stale-sso-tabs.sh" >/dev/null 2>&1
    date +%s > "$DIR/state/knowledge/docindex/_sso-cleanup.last"
  fi
  sleep "$INT"
done
