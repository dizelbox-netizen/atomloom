#!/usr/bin/env bash
# docindex-crawl-space2.sh <space_key> [text_len] [outfile]
# Полный обход ОДНОГО пространства Confluence — поколение 2.
# Отличие от crawl-space.sh: вся пагинация живёт в ОДНОМ JS-цикле внутри вкладки
# Safari (ретраи батчей с AbortController и бэкоффом — глубокие офсеты CQL в
# больших пространствах отвечают минутами, AppleScript-таймауты их убивали).
# AppleScript только дренирует буфер window.__buf раз в 5 с и ждёт window.__done.
# Если задан outfile — JSONL сразу дописывается в файл (пространства по 40К+
# страниц не пролезают в строку AppleScript), stdout — только "N=<pages> ERR=<err>".
# Без outfile stdout: строка N= и JSONL перед ней.
# Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
KEY="${1:?usage: docindex-crawl-space2.sh <space_key> [text_len] [outfile]}"
TLEN="${2:-6000}"
MARK="${MARK:-M}"
OUTFILE="${3:-}"

osascript - "$KEY" "$TLEN" "$MARK" "$OUTFILE" <<'AS' 2>&1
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
  set outfile to item 4 of argv
  tell application "Safari"
    -- свою старую вкладку с этим маркером закрываем
    repeat with w in windows
      set toClose to {}
      repeat with t in tabs of w
        try
          if (URL of t) contains ("__docindex=" & mark) then set end of toClose to t
        end try
      end repeat
      repeat with t in toClose
        try
          close t
        end try
      end repeat
    end repeat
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
      set myTab to my findTab(mark)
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
    if not ok then return "N=0 ERR=TABNOTREADY"
    -- гейт аутентификации
    set authOk to false
    repeat 12 times
      set myTab to my findTab(mark)
      if myTab is missing value then exit repeat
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
    end repeat
    if not authOk then return "N=0 ERR=AUTH"
    -- главный JS-краулер: сам идёт по офсетам, сам ретраит батчи
    do JavaScript "
      window.__buf = '';
      window.__bn = 0;
      window.__bdone = 0;
      window.__berr = '';
      var KS = '" & keyName & "';
      var TL = " & tLen & ";
      (async function(){
        var total = 0;
        var start = 0;
        var LIM = 50;
        var LIVE = -1;
        // живой totalSize пространства: при троттлинге API отдаёт 200 с ПУСТЫМИ
        // results — без этой сверки пагинация молча заканчивается, и пространство
        // записывается как пройденное с парой батчей (бага 24.10)
        for (var va = 0; va < 6; va++) {
          try {
            var ctl0 = new AbortController();
            var to0 = setTimeout(function(){ ctl0.abort(); }, 45000);
            var cql0 = 'type=page AND space=\"' + KS + '\" ORDER BY lastmodified DESC';
            var r0 = await fetch('https://confluence.o3.ru/rest/api/content/search?cql=' + encodeURIComponent(cql0) + '&limit=0', {credentials:'include', signal: ctl0.signal});
            clearTimeout(to0);
            if (r0.ok) { LIVE = (await r0.json()).totalSize; break; }
          } catch(e) { await new Promise(function(res){ setTimeout(res, 30000); }); }
        }
        window.__bt = LIVE;
        if (LIVE < 0) { window.__berr = 'no-totalsize'; window.__bdone = 1; return; }
        if (LIVE === 0) { window.__berr = 'empty'; window.__bdone = 1; return; }
        while (true) {
          var got = 0;
          for (var attempt = 0; attempt < 10; attempt++) {
            try {
              var ctl = new AbortController();
              // висяк-батч: не даём ему съесть минуты — быстрый abort и ретрай
              var to = setTimeout(function(){ ctl.abort(); }, 45000);
              var cql = 'type=page AND space=\"' + KS + '\" ORDER BY lastmodified DESC';
              var u = 'https://confluence.o3.ru/rest/api/content/search?cql=' + encodeURIComponent(cql) + '&limit=' + LIM + '&start=' + start + '&expand=body.view,version,space';
              var r = await fetch(u, {credentials:'include', signal: ctl.signal});
              clearTimeout(to);
              if (!r.ok) { window.__berr = 'HTTP ' + r.status + ' at ' + start; window.__bdone = 1; return; }
              var j = await r.json();
              var rs = j.results || [];
              var lines = [];
              for (var i = 0; i < rs.length; i++) {
                var p = rs[i];
                var d = document.createElement('div');
                d.innerHTML = (p.body && p.body.view && p.body.view.value) || '';
                lines.push(JSON.stringify({id: p.id, space: (p.space && p.space.key) || '', title: p.title, url: 'https://confluence.o3.ru/pages/viewpage.action?pageId=' + p.id, updated: (p.version && p.version.when) || '', text: (d.textContent||'').replace(/\\s+/g,' ').trim().substring(0,TL)}));
              }
              got = rs.length;
              if (lines.length) window.__buf += lines.join('\\n') + '\\n';
              total += lines.length;
              window.__bn = total;
              break;
            } catch(e) {
              window.__berr = 'retry ' + attempt + ': ' + String(e).substring(0,120) + ' at ' + start;
              await new Promise(function(res){ setTimeout(res, 30000 + attempt*30000); });
            }
          }
          if (attempt >= 10) { window.__bdone = 1; return; }
          // ранний конец пагинации — валидируем против живого totalSize
          if (got === 0 || got < LIM) {
            if (total + start * 0 < LIVE - 5) {
              window.__berr = 'incomplete ' + total + '/' + LIVE;
            }
            window.__bdone = 1;
            return;
          }
          start += LIM;
          // пейсинг: Confluence троттлит частые поисковые запросы (проверено:
          // при ~1 запрсе/с поиск начинает висеть без ответа)
          await new Promise(function(res){ setTimeout(res, 8000); });
        }
      })();
      'ok'
    " in myTab
    -- дренируем буфер, пока JS не закончит. Если задан OUTFILE — чанки сразу
    -- дописываем в файл (большое пространство не влезает в строку AppleScript),
    -- наружу возвращается только строка N=.
    set allOut to ""
    repeat 20000 times
      delay 5
      set myTab to my findTab(mark)
      if myTab is missing value then
        if allOut is not "" then
          return allOut & "
N=? ERR=TABLOST"
        end if
        return "N=0 ERR=TABLOST"
      end if
      try
        set chunk to do JavaScript "(function(){var b=window.__buf||'';window.__buf='';return b;})()" in myTab
        if chunk is not "" and chunk is not "undefined" then
          if outfile is not "" then
            my appendFile(outfile, chunk)
          else
            set allOut to allOut & chunk
          end if
        end if
        set dn to do JavaScript "String(window.__bdone)" in myTab
        if dn is "1" then exit repeat
      on error e2
        -- таблост: вернуть что накопили
        if allOut is not "" then
          return allOut & "
N=? ERR=TABLOST"
        end if
        return "N=0 ERR=TABLOST"
      end try
    end repeat
    if allOut is "" and outfile is not "" then
      set en to do JavaScript "String(window.__berr)" in myTab
      set tn to do JavaScript "String(window.__bn)" in myTab
      return "N=" & tn & " ERR=" & en
    end if
    if allOut is "" then
      set en to do JavaScript "String(window.__berr)" in myTab
      return "N=0 ERR=" & en
    end if
    set tn to do JavaScript "String(window.__bn)" in myTab
    return allOut & "
N=" & tn & " ERR="
  end tell
end run

on appendFile(fpath, txt)
  set fd to open for access (POSIX file fpath) with write permission
  try
    set eof fd to (get eof fd)
    write txt to fd
  on error e
    close access fd
    error e
  end try
  close access fd
end appendFile

on findTab(mark)
  tell application "Safari"
    repeat with w in windows
      repeat with t in tabs of w
        try
          if URL of t contains ("__docindex=" & mark) then return t
        end try
      end repeat
    end repeat
  end tell
  return missing value
end findTab
AS
