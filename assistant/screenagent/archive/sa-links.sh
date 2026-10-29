#!/usr/bin/env bash
osascript - "$1" <<'AS' 2>&1
on run argv
  set theURL to item 1 of argv
  tell application "Safari"
    if (count of windows) = 0 then make new document with properties {URL:"about:blank"}
    tell front window
      set myTab to make new tab with properties {URL:theURL}
      set current tab to myTab
    end tell
    repeat 10 times
      delay 1
      set loadState to do JavaScript "String(document.readyState)" in myTab
      if loadState is "complete" then exit repeat
    end repeat
    delay 3
    set js to "(function(){var out=[];var as=document.links;for(var i=0;i<as.length;i++){var h=String(as[i].href);if(h.indexOf('admin.t.o3.ru')>-1 && h.indexOf('#')===-1){out.push(h);}}return Array.from(new Set(out)).slice(0,60).join(String.fromCharCode(10));})()"
    set r to do JavaScript js in myTab
    close myTab
    return r
  end tell
end run
AS
