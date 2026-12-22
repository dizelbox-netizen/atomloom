#!/usr/bin/env bash
# docindex-crawl-batch.sh <cql> [max_pages] [text_len]
# Краулер Confluence через SSO-сессию Safari (REST API, same-origin fetch).
# stdout: JSONL страниц. Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
CQL="${1:?usage: docindex-crawl-batch.sh <cql> [max_pages] [text_len]}"
MAX="${2:-50}"
TLEN="${3:-6000}"

osascript - "$CQL" "$MAX" "$TLEN" <<'AS' 2>&1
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
  set cql to item 1 of argv
  set maxP to (item 2 of argv) as integer
  set tLen to (item 3 of argv) as integer
  tell application "Safari"
    -- T445: своё окно агента (не front window владельца), миниатюризировано;
    -- window id в журнал — серверная уборка (safari-agent-windows-cleanup.sh) при крэше.
    set agentDoc to make new document
    delay 0.5
    set winId to id of (first window whose its document is agentDoc)
    set agentWin to window id winId
    set agentWinRef to agentWin -- T445: для обёртки closeAgentWin
    set myTab to make new tab at end of tabs of agentWin with properties {URL:"https://confluence.o3.ru"}
    try
      set visible of agentWin to false -- T4289: скрытое окно (не мелькает, не в Dock)
    end try
    do shell script "echo $(( $(date +%s) + 1800 )) " & winId & " >> state/logs/safari-agent-windows.log"
    repeat 20 times
      delay 1
      set ls to do JavaScript "String(document.readyState)" in myTab
      if ls is "complete" then exit repeat
    end repeat
    delay 1
    do JavaScript "
      window.__pages = [];
      window.__done = false;
      window.__err = '';
      (async function(){
        for (var start = 0; start < " & (maxP as string) & "; start += 50) {
          try {
            var u = 'https://confluence.o3.ru/rest/api/content/search?cql=' + encodeURIComponent('" & cql & "') + '&limit=50&start=' + start + '&expand=body.view,version,space';
            var r = await fetch(u, {credentials:'include'});
            if (!r.ok) { window.__err = 'HTTP ' + r.status; break; }
            var j = await r.json();
            var rs = j.results || [];
            for (var i = 0; i < rs.length; i++) {
              var p = rs[i];
              var d = document.createElement('div');
              d.innerHTML = (p.body && p.body.view && p.body.view.value) || '';
              window.__pages.push({id: p.id, space: (p.space && p.space.key) || '', title: p.title, url: 'https://confluence.o3.ru/pages/viewpage.action?pageId=' + p.id, updated: (p.version && p.version.when) || '', text: (d.textContent||'').replace(/\\s+/g,' ').trim().substring(0," & (tLen as string) & ")});
            }
            if (rs.length < 50) break;
          } catch(e) { window.__err = String(e); break; }
        }
        window.__done = true;
      })();
    " in myTab
    repeat 90 times
      delay 2
      set dn to do JavaScript "String(window.__done)" in myTab
      if dn is "true" then exit repeat
    end repeat
    set total to (do JavaScript "String(window.__pages.length)" in myTab) as integer
    set err to do JavaScript "String(window.__err)" in myTab
    set acc to ""
    set i to 0
    repeat while i < total
      set j2 to i + 2
      if j2 > total - 1 then set j2 to total - 1
      set acc to acc & (do JavaScript "window.__pages.slice(" & i & "," & (j2 + 1) & ").map(function(p){return JSON.stringify(p)}).join('\\n')" in myTab) & "
"
      set i to j2 + 1
    end repeat
    -- T445 (уточнение 2): закрываем ОКНО агента целиком (JS window.close()
    -- закрывает только вкладку — окно-пустышка favorites:// оставалось висеть
    -- миниатюризированным, владелец видел его часами).
    try
      close (every window whose id is (id of agentWin)) -- T617: рабочая форма
    end try
    return "N=" & total & " ERR=" & err & "
" & acc
  end tell
end run
AS
