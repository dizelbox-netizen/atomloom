#!/usr/bin/env bash
# docindex-verify.sh — сверка полноты индекса T221.
# Для каждого пространства из state/knowledge/doc-spaces-full.json запрашивает
# живой CQL totalSize (вкладка Safari, чанки по 80 запросов внутри страницы) и
# сравнивает с числом страниц, собранных краулером (_full-progress-w*.json).
# Результат: _verify.tsv (KEY \t totalSize \t crawled),
#            _verify-missing.txt (KEY \t totalSize \t crawled) — недобор.
# Воркеры тоже создают вкладки, поэтому своя вкладка — по маркеру ?__docindex=VERIFY,
# пересоздаётся на каждый чанк (индексы вкладок съезжают, ссылка протухает).
# Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
DX="$ASSISTANT_STATE_DIR/indexes/documents"

python3 - "$DX" > "$DX/_verify-spaces.txt" <<'PY'
import json, sys
dx = sys.argv[1]
d = json.load(open(dx + '/../doc-spaces-full.json'))
crawled = {}
for w in (1, 2, 3):
    try:
        p = json.load(open(f'{dx}/_full-progress-w{w}.json'))
        for k, v in p.items():
            crawled[k] = crawled.get(k, 0) + int(v.get('pages', 0) or 0)
    except Exception:
        pass
for s in d['spaces']:
    k = s['key']
    print(k, crawled.get(k, 0), sep='\t')
PY
TOTAL=$(wc -l < "$DX/_verify-spaces.txt" | tr -d ' ')
echo "проверяю $TOTAL пространств $(date -u +%FT%TZ)"
: > "$DX/_verify.tsv"

CHUNK=80
LINES=$(wc -l < "$DX/_verify-spaces.txt" | tr -d ' ')
CHUNKS=$(( (LINES + CHUNK - 1) / CHUNK ))
for ((c=0; c<CHUNKS; c++)); do
  sed -n "$((c*CHUNK+1)),$(( (c+1)*CHUNK ))p" "$DX/_verify-spaces.txt" | cut -f1 > "$DX/_verify-chunk.txt"
  RES=$(osascript - "$DX" <<'AS' 2>&1
property agentWinRef : missing value

on run argv
  try
    set __res to my runInner(argv)
  on error e number n
    my closeAgentWin()
    error e number n
  end try
  my closeAgentWin()
  return __res
end run

on closeAgentWin()
  try
    if agentWinRef is not missing value then
      -- T4289: фоновый Safari молча игнорирует close — activate -> close -> вернуть фокус
      set prevApp to ""
      try
        tell application "System Events" to set prevApp to name of first application process whose frontmost is true
      end try
      tell application "Safari"
        activate
        delay 0.2
        close (every window whose id is (id of agentWinRef)) -- T617: рабочая форма
      end tell
      if prevApp is not "" and prevApp is not "Safari" then
        try
          tell application "System Events" to set frontmost of application process prevApp to true
        end try
      end if
      set agentWinRef to missing value
    end if
  end try
end closeAgentWin

on runInner(argv)
  set dx to item 1 of argv
  set ks to paragraphs of (do shell script "cat " & quoted form of (dx & "/_verify-chunk.txt"))
  set qarr to my qjoin(ks)
  tell application "Safari"
    -- закрыть свою старую вкладку по маркеру, создать свежую
    try
      repeat with w in windows
        set toClose to {}
        repeat with t in tabs of w
          try
            if (URL of t) contains "__docindex=VERIFY" then set end of toClose to t
          end try
        end repeat
        repeat with t in toClose
          try
            close t
          end try
        end repeat
      end repeat
    end try
    -- T445: своё окно агента (не front window владельца), миниатюризировано;
    -- window id в журнал — серверная уборка (safari-agent-windows-cleanup.sh) при крэше.
    set agentDoc to make new document
    delay 0.5
    set winId to id of (first window whose its document is agentDoc)
    set agentWin to window id winId
    set agentWinRef to agentWin -- T445: для обёртки closeAgentWin
    set myTab to make new tab at end of tabs of agentWin with properties {URL:"https://confluence.o3.ru/?__docindex=VERIFY"}
    try
      set visible of agentWin to false -- T4289: скрытое окно (не мелькает, не в Dock)
    end try
    do shell script "echo $(( $(date +%s) + 1800 )) " & winId & " >> state/logs/safari-agent-windows.log"
    set ok to false
    repeat 45 times
      delay 1
      -- вкладку каждый раз ищем по маркеру: воркеры вставляют вкладки в то же
      -- окно, и индексная ссылка (tab 64 of window 122) протухает
      set myTab to my findTab()
      if myTab is not missing value then
        try
          set u to URL of myTab
          set ls to do JavaScript "String(document.readyState)" in myTab
          if (u contains "confluence.o3.ru") and (ls is "complete") then
            set ok to true
            exit repeat
          end if
        end try
      end if
    end repeat
    if not ok then return "VERIFY-TABNOTREADY"
    do JavaScript "
      window.__vr = 'pending';
      var __ks = " & qarr & ";
      (async function(){
        var out = [];
        for (var i = 0; i < __ks.length; i++) {
          var k = __ks[i];
          try {
            var cql = 'type=page AND space=\"' + k + '\"';
            var r = await fetch('https://confluence.o3.ru/rest/api/content/search?cql=' + encodeURIComponent(cql) + '&limit=0', {credentials:'include'});
            var j = await r.json();
            out.push(k + '\\t' + j.totalSize);
          } catch(e) { out.push(k + '\\tERR'); }
        }
        window.__vr = out.join('\\n');
      })();
      'ok'
    " in (my findTab())
    set pv to "pending"
    repeat 300 times
      delay 2
      set ct to my findTab()
      if ct is missing value then exit repeat
      set pv to do JavaScript "String(window.__vr)" in ct
      if pv is not "pending" and pv is not "undefined" then exit repeat
    end repeat
    if pv is "pending" or pv is "undefined" then return "VERIFY-TIMEOUT"
    return pv
  end tell
end run

on findTab()
  tell application "Safari"
    repeat with w in windows
      repeat with t in tabs of w
        try
          if (URL of t) contains "__docindex=VERIFY" then return t
        end try
      end repeat
    end repeat
  end tell
  return missing value
end findTab

on qjoin(ks)
  set qs to {}
  repeat with k in ks
    set end of qs to "\"" & (contents of k) & "\""
  end repeat
  -- NB: без апострофов в этом heredoc — bash ломается на них внутри $()
  set text item delimiters of AppleScript to ","
  return "[" & (qs as text) & "]"
end qjoin
AS
)
  case "$RES" in
    VERIFY-*)
      echo "$RES — чанк $((c+1))/$CHUNK не прошёл" >&2
      printf '%s\n' "$RES" >> "$DX/_verify.tsv"
      ;;
    *)
      # склеить с числом собранных страниц (RES — во временный файл: macOS awk
      # молча не читает stdin/herestring вторым входом)
      printf '%s\n' "$RES" > "$DX/_verify-res.tmp"
      awk -F'\t' 'NR==FNR{c[$1]=$2; next}{print $1"\t"$2"\t"(($1 in c)?c[$1]:"?")}' \
        "$DX/_verify-spaces.txt" "$DX/_verify-res.tmp" >> "$DX/_verify.tsv"
      ;;
  esac
  echo "чанк $((c+1))/$CHUNK готов $(date -u +%FT%TZ)" >&2
  sleep 2
done

# недобор: у Confluence больше страниц, чем собрали
awk -F'\t' '$2 !~ /ERR/ && $2+0 > $3+0' "$DX/_verify.tsv" > "$DX/_verify-missing.txt" || true
DONE=$(grep -cv $'\tERR' "$DX/_verify.tsv" || true)
MISS=$(wc -l < "$DX/_verify-missing.txt" | tr -d ' ')
echo "сверка завершена: проверено $DONE/$LINES, расхождений: $MISS $(date -u +%FT%TZ)"
