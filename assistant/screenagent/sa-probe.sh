#!/usr/bin/env bash
cl="$1"
osascript - "https://kafka-ui.o3.ru/ui/$cl/topic/oms-postings-events" <<'AS' 2>&1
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
    set js to "(function(){var t=document.body.innerText;var ok=t.indexOf('Partitions')>-1;var err=t.indexOf('Internal Server Error')>-1||t.indexOf('does not host')>-1;return 'ok='+ok+' err='+err+' | '+t.substring(0,100).split(String.fromCharCode(10)).join('|');})()"
    set r to do JavaScript js in myTab
    close myTab
    return r
  end tell
end run
AS
