#!/usr/bin/env bash
# docindex-crawl-batch.sh <out.jsonl> <cql> [max_pages]
# Краулер документации Confluence через SSO-сессию Safari (REST API).
# Батчи по 50 страниц: CQL-поиск + body.view, текст вычищается в JS.
# Запускать ВНЕ песочницы (osascript): POST /api/bridge/exec.
set -uo pipefail
OUT="${1:?usage: docindex-crawl-batch.sh <out.jsonl> <cql> [max_pages]}"
CQL="${2:?need cql}"
MAX="${3:-50}"
BASE="https://confluence.o3.ru"

osascript - "$CQL" "$MAX" "$BASE" <<'AS' 2>&1
on run argv
  set cql to item 1 of argv
  set maxP to (item 2 of argv) as integer
  set baseUrl to item 3 of argv
  tell application "Safari"
    if (count of windows) = 0 then make new document with properties {URL:"about:blank"}
    tell front window
      set myTab to make new tab with properties {URL:baseUrl}
      set current tab to myTab
    end tell
    repeat 20 times
      delay 1
      set ls to do JavaScript "String(document.readyState)" in myTab
      if ls is "complete" then exit repeat
    end repeat
    delay 1
    do JavaScript "
      window.__pages = [];
      window.__done = false;
      (async function(){
        var enc = encodeURIComponent('" & cql & "');
        for (var start = 0; start < " & maxP & "; start += 50) {
          var u = baseUrl + '/rest/api/content/search?cql=' + enc +
                  '&limit=50&start=' + start +
                  '&expand=body.view,version,space';
          try {
            var r = await fetch(u, {credentials:'include'});
            if (!r.ok) break;
            var j = await r.json();
            var rs = j.results || [];
            for (var i = 0; i < rs.length; i++) {
              var p = rs[i];
              var txt = (p.body && p.body.view && p.body.view.value) || '';
              var d = document.createElement('div');
              d.innerHTML = txt;
              txt = (d.textContent || '').replace(/\\s+/g, ' ').trim();
              window.__pages.push({
                id: p.id,
                space: (p.space && p.space.key) || '',
                title: p.title || '',
                url: baseUrl + '/pages/viewpage.action?pageId=' + p.id,
                updated: (p.version && p.version.when) || '',
                text: txt.substring(0, 12000)
              });
            }
            if (rs.length < 50) break;
          } catch (e) { break; }
        }
        window.__done = true;
      })();
    " in myTab
    repeat 60 times
      delay 2
      set dn to do JavaScript "String(window.__done)" in myTab
      if dn is "true" then exit repeat
    end repeat
    set out to do JavaScript "JSON.stringify(window.__pages)" in myTab
    do JavaScript "window.close()" in myTab
    return out
  end tell
end run
AS
