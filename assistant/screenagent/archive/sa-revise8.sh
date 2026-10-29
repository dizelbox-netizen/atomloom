#!/usr/bin/env bash
osascript - <<'AS' 2>&1
on run
  tell application "Safari"
    tell front window
      set myTab to make new tab with properties {URL:"https://admin.t.o3.ru/reviseCustomCreate"}
      set current tab to myTab
    end tell
    repeat 10 times
      delay 1
      set loadState to do JavaScript "String(document.readyState)" in myTab
      if loadState is "complete" then exit repeat
    end repeat
    delay 2
    set r1 to do JavaScript "(function(){var s=document.querySelectorAll('script:not([src])');var out=[];for(var i=0;i<s.length;i++){var t=s[i].textContent||'';if(t.indexOf('template')>-1||t.indexOf('customQuery')>-1||t.indexOf('CodeMirror')>-1)out.push(t.substring(0,3000));}return out.join('\\n====\\n').substring(0,6000);})()" in myTab
    close myTab
    return r1
  end tell
end run
AS
