#!/usr/bin/env bash
# docindex-spaces-full.sh — ПОЛНЫЙ список пространств Confluence (пагинация
# /rest/api/space батчами по 200, порционный протокол без состояния в вкладке).
# stdout: первая строка "N=<spaces> ERR=<err>", далее JSONL {key,name,type,status}.
# Через SSO Safari. Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
MARK="${MARK:-SP}"

osascript - "$MARK" <<'AS' 2>&1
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
  set mark to item 1 of argv
  tell application "Safari"
    my closeTab(mark)
    -- T445: своё окно агента (не front window владельца), миниатюризировано;
    -- window id в журнал — серверная уборка (safari-agent-windows-cleanup.sh) при крэше.
    set agentDoc to make new document
    delay 0.5
    set winId to id of (first window whose its document is agentDoc)
    set agentWin to window id winId
    set agentWinRef to agentWin -- T445: для обёртки closeAgentWin
    set myTab to make new tab at end of tabs of agentWin with properties {URL:"https://confluence.o3.ru/?__docindex=" & mark}
    try
      set visible of agentWin to false -- T4289: скрытое окно (не мелькает, не в Dock)
    end try
    do shell script "echo $(( $(date +%s) + 1800 )) " & winId & " >> state/logs/safari-agent-windows.log"
    set ok to false
    repeat 45 times
      delay 1
      try
        set u to URL of myTab
        set ls to do JavaScript "String(document.readyState)" in myTab
        if (u contains "confluence.o3.ru") and (ls is "complete") then
          set ok to true
          exit repeat
        end if
      end try
    end repeat
    if not ok then return "N=0 ERR=TABNOTREADY"

    set acc to ""
    set totalN to 0
    set startOff to (do shell script "echo ${START0:-0}")
    set startOff to startOff as integer
    set lastErr to ""
    repeat 200 times
      set bres to my doBatch(myTab, startOff)
      if bres is not "BATCH-OK" then
        set lastErr to bres
        exit repeat
      end if
      set bn to (do JavaScript "String(window.__bn)" in myTab) as integer
      set totalN to totalN + bn
      if bn > 0 then
        set acc to acc & (do JavaScript "window.__bd" in myTab) & "
"
      end if
      if bn < 200 then exit repeat
      set startOff to startOff + 200
    end repeat
    return "N=" & totalN & " ERR=" & lastErr & "
" & acc
  end tell
end run

on doBatch(myTab, startOff)
  tell application "Safari"
    try
      do JavaScript "
        window.__bn = -1;
        window.__bd = '';
        window.__be = '';
        (async function(){
          try {
            var u = 'https://confluence.o3.ru/rest/api/space?limit=200&start=" & startOff & "'
            var r = await fetch(u, {credentials:'include'});
            if (!r.ok) { window.__be = 'HTTP ' + r.status; window.__bn = -2; return; }
            var j = await r.json();
            var rs = j.results || [];
            var items = [];
            for (var i = 0; i < rs.length; i++) {
              items.push({key: rs[i].key, name: rs[i].name || '', type: rs[i].type || '', status: rs[i].status || ''});
            }
            window.__bn = items.length;
            window.__bd = items.map(function(x){return JSON.stringify(x)}).join('\\n');
          } catch(e) { window.__be = String(e); window.__bn = -2; }
        })();
        'ok'
      " in myTab
    on error e
      return "BATCH-ERR:TABLOST " & e
    end try
    repeat 90 times
      delay 1
      try
        set v to do JavaScript "String(window.__bn)" in myTab
      on error e2
        return "BATCH-ERR:TABLOST " & e2
      end try
      if v is not "-1" and v is not "undefined" then exit repeat
    end repeat
    if v is "-1" or v is "undefined" then return "BATCH-TIMEOUT"
    if v is "-2" then return "BATCH-ERR:" & (do JavaScript "String(window.__be)" in myTab)
    return "BATCH-OK"
  end tell
end doBatch

on closeTab(mark)
  tell application "Safari"
    repeat with w in windows
      set ti to (count of tabs of w)
      repeat while ti > 0
        try
          if URL of tab ti of w contains ("__docindex=" & mark) then close tab ti of w
        end try
        set ti to ti - 1
      end repeat
    end repeat
  end tell
end closeTab
AS
