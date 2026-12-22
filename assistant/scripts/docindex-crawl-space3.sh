#!/usr/bin/env bash
# docindex-crawl-space3.sh <space_key> [text_len] [outfile]
# Поколение 3 (T221): обход БОЛЬШИХ пространств без глубоких офсеттов CQL.
# Вместо одной пагинации по всему пространству — интервальная декомпозиция по
# lastmodified: если в интервале больше 5000 страниц, он делится пополам
# (до 32 подынтервалов), каждый обходится с offset=0. Внутри интервала —
# ретраи с бэкоффом и сверка с totalSize (как в space2).
# stdout — только "N=<pages> ERR=<err>"; JSONL дописывается в outfile.
# Запускать ВНЕ песочницы: POST /api/bridge/exec.
set -uo pipefail
KEY="${1:?usage: docindex-crawl-space3.sh <space_key> [text_len] [outfile]}"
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
    do JavaScript "
      window.__buf = '';
      window.__bn = 0;
      window.__bdone = 0;
      window.__berr = '';
      (async function(){
        var KS = '" & keyName & "';
        var TL = " & tLen & ";
        var LIM = 50;
        var MAXB = 5000;
        var BASE = 'https://confluence.o3.ru/rest/api/content/search?';
        function sleep(ms){ return new Promise(function(res){ setTimeout(res, ms); }); }
        async function api(cql, start){
          for (var a = 0; a < 8; a++) {
            try {
              var ctl = new AbortController();
              var to = setTimeout(function(){ ctl.abort(); }, 45000);
              var u = BASE + 'cql=' + encodeURIComponent(cql) + '&limit=' + LIM + '&start=' + start + '&expand=body.view,version,space';
              var r = await fetch(u, {credentials:'include', signal: ctl.signal});
              clearTimeout(to);
              if (!r.ok) { window.__berr = 'HTTP ' + r.status + ' at ' + start; return null; }
              return await r.json();
            } catch(e) {
              window.__berr = 'retry ' + a + ': ' + String(e).substring(0,80) + ' at ' + start;
              await sleep(20000 + a*20000);
            }
          }
          return null;
        }
        async function sizeOf(cql){
          for (var a = 0; a < 8; a++) {
            try {
              var ctl = new AbortController();
              var to = setTimeout(function(){ ctl.abort(); }, 45000);
              var u = BASE + 'cql=' + encodeURIComponent(cql) + '&limit=0';
              var r = await fetch(u, {credentials:'include', signal: ctl.signal});
              clearTimeout(to);
              if (!r.ok) { window.__berr = 'HTTP ' + r.status + ' size'; return -1; }
              return (await r.json()).totalSize;
            } catch(e) { await sleep(20000 + a*20000); }
          }
          return -1;
        }
        function cqlFor(from, to){
          return 'type=page AND space=\"' + KS + '\" AND lastmodified > \"' + from + '\" AND lastmodified <= \"' + to + '\" ORDER BY lastmodified DESC';
        }
        function isoDay(d){ return d.toISOString().substring(0,10); }
        function pushLine(p){
          var d = document.createElement('div');
          d.innerHTML = (p.body && p.body.view && p.body.view.value) || '';
          window.__buf += JSON.stringify({id: p.id, space: (p.space && p.space.key) || '', title: p.title, url: 'https://confluence.o3.ru/pages/viewpage.action?pageId=' + p.id, updated: (p.version && p.version.when) || '', text: (d.textContent||'').replace(/\\s+/g,' ').trim().substring(0,TL)}) + '\\n';
          window.__bn++;
        }
        async function crawl(cql){
          var s = await sizeOf(cql);
          if (s < 0) return false;
          if (s === 0) return true;
          var start = 0;
          while (true) {
            var j = await api(cql, start);
            if (!j) return false;
            var rs = j.results || [];
            var got = rs.length;
            for (var i = 0; i < got; i++) pushLine(rs[i]);
            if (got === 0 || start + got >= s) break;
            start += got;
            await sleep(8000);
          }
          return true;
        }
        var queue = [['2014-01-01','2027-01-01',5]];
        while (queue.length) {
          var iv = queue.shift();
          var from = iv[0], to = iv[1], level = iv[2];
          var cql = cqlFor(from, to);
          var s = await sizeOf(cql);
          if (s < 0) { window.__berr = 'size fail ' + from + '..' + to; window.__bdone = 1; return; }
          if (s === 0) continue;
          if (s > MAXB && level > 0) {
            var a0 = new Date(from + 'T00:00:00Z').getTime();
            var b0 = new Date(to + 'T00:00:00Z').getTime();
            var mid = isoDay(new Date(Math.floor((a0 + b0) / 2)));
            queue.push([from, mid, level - 1]);
            queue.push([mid, to, level - 1]);
            continue;
          }
          var ok = await crawl(cql);
          if (!ok) { window.__berr = 'crawl fail ' + from + '..' + to; window.__bdone = 1; return; }
        }
        window.__bdone = 1;
      })();
      'ok'
    " in myTab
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
          if (URL of t) contains ("__docindex=" & mark) then return t
        end try
      end repeat
    end repeat
  end tell
  return missing value
end findTab
AS
