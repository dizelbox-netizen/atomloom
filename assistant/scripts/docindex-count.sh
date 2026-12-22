#!/usr/bin/env bash
# docindex-count.sh — счёт страниц по всем пространствам из doc-spaces-top500.json
# Через SSO-сессию Safari (REST /rest/api/search, totalSize). stdout: JSONL {key,total}
# Одна постоянная вкладка с маркером ?__docindex в URL (переживает потерю ссылки
# на вкладку — ищется заново по маркеру). Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
DIR="$(cd "$(dirname "$0")/.." && pwd)"
export ASSISTANT_STATE_DIR="${ASSISTANT_STATE_DIR:-$DIR/state}"
mkdir -p "$ASSISTANT_STATE_DIR/indexes/documents" "$ASSISTANT_STATE_DIR/logs/docindex"
CHUNK="${CHUNK:-100}"
OUT="${1:-}"

# Ключи одним JS-массивом
KEYS_JS=$(python3 -c "
import json, os
d = json.load(open(os.environ['ASSISTANT_STATE_DIR'] + '/knowledge/doc-spaces-top500.json'))
print(json.dumps([s['key'] for s in d['spaces']], ensure_ascii=False))
")

run_chunk() {  # $1 = JSON-массив ключей
osascript - "$1" <<'AS' 2>&1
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
  set keysJS to item 1 of argv
  tell application "Safari"
    set myTab to my findTab()
    if myTab is missing value then
      -- T445: своё окно агента (не front window владельца), миниатюризировано;
      -- window id в журнал — серверная уборка (safari-agent-windows-cleanup.sh) при крэше.
      set agentDoc to make new document
      delay 0.5
      set winId to id of (first window whose its document is agentDoc)
      set agentWin to window id winId
      set agentWinRef to agentWin -- T445: для обёртки closeAgentWin
      set myTab to make new tab at end of tabs of agentWin with properties {URL:"https://confluence.o3.ru/?__docindex=1"}
      try
        set visible of agentWin to false -- T4289: скрытое окно (не мелькает, не в Dock)
      end try
      do shell script "echo $(( $(date +%s) + 1800 )) " & winId & " >> state/logs/safari-agent-windows.log"
      repeat 30 times
        delay 1
        try
          set ls to do JavaScript "String(document.readyState)" in myTab
          if ls is "complete" then exit repeat
        end try
      end repeat
      delay 1
    end if
    set r1 to do JavaScript "
      window.__res = [];
      window.__done = false;
      (async function(){
        var keys = " & keysJS & ";
        for (var i = 0; i < keys.length; i++) {
          try {
            var u = 'https://confluence.o3.ru/rest/api/search?cql=' + encodeURIComponent('type=page AND space=\"' + keys[i] + '\"') + '&limit=0';
            var r = await fetch(u, {credentials:'include'});
            if (!r.ok) { window.__res.push({key: keys[i], err: 'HTTP ' + r.status}); }
            else {
              var j = await r.json();
              window.__res.push({key: keys[i], total: (j.totalSize != null ? j.totalSize : (j.size || 0))});
            }
          } catch(e) { window.__res.push({key: keys[i], err: String(e)}); }
          await new Promise(function(res){ setTimeout(res, 120); });
        }
        window.__done = true;
      })();
      'started'
    " in myTab
    if r1 is "TABLOST" then return "TABLOST"
    repeat 900 times
      delay 2
      set dn to do JavaScript "String(window.__done)" in myTab
      if dn is "true" then exit repeat
    end repeat
    set total to (do JavaScript "String(window.__res.length)" in myTab) as integer
    set acc to ""
    set i to 0
    repeat while i < total
      set j2 to i + 19
      if j2 > total - 1 then set j2 to total - 1
      set acc to acc & (do JavaScript "window.__res.slice(" & i & "," & (j2 + 1) & ").map(function(x){return JSON.stringify(x)}).join('\\n')" in myTab) & "
"
      set i to j2 + 1
    end repeat
    return acc
  end tell
end run

on findTab()
  tell application "Safari"
    repeat with w in windows
      try
        repeat with t in tabs of w
          try
            if URL of t contains "__docindex" then return t
          end try
        end repeat
      end try
    end repeat
  end tell
  return missing value
end findTab
AS
}

# Разбить ключи на чанки по $CHUNK и пройти все; каждый чанк — свой вызов osascript
python3 -c "
import json
keys = json.loads('''$KEYS_JS''')
c = int('$CHUNK')
for i in range(0, len(keys), c):
    print(json.dumps(keys[i:i+c], ensure_ascii=False))
" > "$ASSISTANT_STATE_DIR/indexes/documents/_count-chunks.txt"

while IFS= read -r CH; do
  [ -z "$CH" ] && continue
  RES=$(run_chunk "$CH")
  # TABLOST/ошибка: одна повторная попытка
  case "$RES" in
    TABLOST*|*execution\ error*) RES=$(run_chunk "$CH") ;;
  esac
  case "$RES" in
    TABLOST*|*execution\ error*) echo "CHUNKFAIL $CH" >&2; continue ;;
  esac
  if [ -n "$OUT" ]; then printf '%s\n' "$RES" >> "$OUT"; else printf '%s\n' "$RES"; fi
done < "$ASSISTANT_STATE_DIR/indexes/documents/_count-chunks.txt"

# закрыть вкладку краулера
osascript <<'AS' 2>/dev/null
tell application "Safari"
  repeat with w in windows
    set idxs to {}
    set ti to (count of tabs of w)
    repeat while ti > 0
      try
        if URL of tab ti of w contains "__docindex" then close tab ti of w
      end try
      set ti to ti - 1
    end repeat
  end repeat
end tell
AS
