#!/usr/bin/env bash
# docindex-crawl-space.sh <space_key> [text_len]
# Полный обход ОДНОГО пространства Confluence (все страницы) через SSO-сессию Safari.
# stdout: первая строка "N=<pages> ERR=<err>", далее JSONL страниц.
# Протокол: БЕЗ долговременного состояния в вкладке — каждый батч (50 страниц)
# это отдельный «запустил async → дождался → забрал результат»; батч повторяем,
# вкладка пересоздаётся по маркеру ?__docindex=<MARK> в любой момент.
# Вкладку закрывает docindex-cleanup.sh. Запускать ВНЕ песочницы.
set -uo pipefail
KEY="${1:?usage: docindex-crawl-space.sh <space_key> [text_len]}"
TLEN="${2:-6000}"
MARK="${MARK:-W1}"

# Залетевшие SSO-вкладки гасим ДО AppleScript-блока — только застрявшие
# (старше 5 минут), вкладку владельца на редиректе не трогаем (25.10).
bash "$(cd "$(dirname "$0")" && pwd)/close-stale-sso-tabs.sh" >/dev/null 2>&1

osascript - "$KEY" "$TLEN" "$MARK" <<'AS' 2>&1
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
  set keyName to item 1 of argv
  set tLen to (item 2 of argv) as integer
  set mark to item 3 of argv
  tell application "Safari"
    -- Вкладку с маркером ПЕРЕИСПОЛЬЗУЕМ (25.10, владелец: «открыто очень
    -- много вкладок sso.o3.ru — закрой и больше не открывай так много»):
    -- прежнее «свежая вкладка на каждое пространство» оставляло после SSO-
    -- редиректов по одной висящей вкладке sso.o3.ru на пространство — за
    -- сутки набежало 228 шт. Теперь: нашли живую вкладку с маркером —
    -- работаем в ней; застрявшие SSO-вкладки гасит bash-обёртка выше
    -- (close-stale-sso-tabs.sh, только старше 5 минут — вкладку владельца
    -- на редиректе не трогаем).
    set myTab to my findTab(mark)
    if myTab is missing value then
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
    end if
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
    -- гейт аутентификации: страница должна подтвердить сессию тестовым запросом
    -- (свежая вкладка может быть в середине SSO-редиректов)
    set authOk to false
    repeat 12 times
      try
        do JavaScript "
          window.__auth = -1;
          (async function(){
            try {
              var r = await fetch('https://confluence.o3.ru/rest/api/user/current', {credentials:'include'});
              window.__auth = r.status;
            } catch(e) { window.__auth = -2; }
          })();
          'ok'
        " in myTab
        repeat 20 times
          delay 1
          set av to do JavaScript "String(window.__auth)" in myTab
          if av is not "-1" and av is not "undefined" then exit repeat
        end repeat
        if av is "200" then
          set authOk to true
          exit repeat
        end if
      end try
      delay 5
    end repeat
    if not authOk then return "N=0 ERR=AUTHGATE status=" & av

    set acc to ""
    set totalN to 0
    set startOff to 0
    set lastErr to ""
    repeat 8000 times
      set bres to my doBatch(myTab, keyName, startOff, tLen)
      if bres starts with "BATCH-ERR:TABLOST" then
        -- ссылка на вкладку умерла: переприобретаем по маркеру и пробуем снова
        set reTab to my findTab(mark)
        if reTab is not missing value then
          set myTab to reTab
          set bres to my doBatch(myTab, keyName, startOff, tLen)
        end if
      end if
      if bres starts with "BATCH-ERR:" then
        set lastErr to text 10 thru -1 of bres
        exit repeat
      end if
      if bres is "BATCH-TIMEOUT" then
        -- повтор батча: вкладка могла быть занята долгой отдачей
        delay 10
        set bres to my doBatch(myTab, keyName, startOff, tLen)
      end if
      if bres is "BATCH-TIMEOUT" then
        delay 10
        set bres to my doBatch(myTab, keyName, startOff, tLen)
      end if
      if bres is "BATCH-TIMEOUT" then
        set lastErr to "batch timeout at " & startOff
        exit repeat
      end if
      set bn to (do JavaScript "String(window.__bn)" in myTab) as integer
      set totalN to totalN + bn
      if bn > 0 then
        set acc to acc & (do JavaScript "window.__bd" in myTab) & "
"
      end if
      if bn < 25 then exit repeat
      set startOff to startOff + 25
    end repeat
    if totalN = 0 and lastErr is "" then
      return "N=0 ERR=empty-no-error"
    end if
    return "N=" & totalN & " ERR=" & lastErr & "
" & acc
  end tell
end run

-- один батч 50 страниц: async fetch → poll → вернуть JSONL
on doBatch(myTab, keyName, startOff, tLen)
  tell application "Safari"
    try
      do JavaScript "
        window.__bn = -1;
        window.__bd = '';
        window.__be = '';
        (async function(){
          try {
            var cql = 'type=page AND space=\"' + '" & keyName & "' + '\" ORDER BY lastmodified DESC';
            var u = 'https://confluence.o3.ru/rest/api/content/search?cql=' + encodeURIComponent(cql) + '&limit=25&start=" & startOff & "&expand=body.view,version,space';
            var r = await fetch(u, {credentials:'include'});
            window.__bdbg = {status: r.status, cql: cql};
            if (!r.ok) { window.__be = 'HTTP ' + r.status; window.__bn = -2; return; }
            var j = await r.json();
            var rs = j.results || [];
            var items = [];
            for (var i = 0; i < rs.length; i++) {
              var p = rs[i];
              var d = document.createElement('div');
              d.innerHTML = (p.body && p.body.view && p.body.view.value) || '';
              items.push({id: p.id, space: (p.space && p.space.key) || '', title: p.title, url: 'https://confluence.o3.ru/pages/viewpage.action?pageId=' + p.id, updated: (p.version && p.version.when) || '', text: (d.textContent||'').replace(/\\s+/g,' ').trim().substring(0," & tLen & ")});
            }
            window.__bn = items.length;
            window.__bd = items.map(function(p){return JSON.stringify(p)}).join('\\n');
          } catch(e) { window.__be = String(e); window.__bn = -2; }
        })();
        'ok'
      " in myTab
    on error e
      return "BATCH-ERR:TABLOST " & e
    end try
    repeat 240 times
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
    return "BATCH-OK n=" & v
  end tell
end doBatch

on findTab(mark)
  tell application "Safari"
    repeat with w in windows
      try
        repeat with t in tabs of w
          try
            if URL of t contains ("__docindex=" & mark) then return t
          end try
        end repeat
      end try
    end repeat
  end tell
  return missing value
end findTab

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
