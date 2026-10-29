#!/usr/bin/env bash
osascript - <<'AS' 2>&1
on run
  tell application "Safari"
    set found to false
    repeat with w in windows
      repeat with tb in tabs of w
        if URL of tb contains "revise/43726" then
          set myTab to tb
          set found to true
          exit repeat
        end if
      end repeat
      if found then exit repeat
    end repeat
    if not found then
      tell front window
        set myTab to make new tab with properties {URL:"https://admin.t.o3.ru/revise/43726"}
        set current tab to myTab
      end tell
      repeat 10 times
        delay 1
        set loadState to do JavaScript "String(document.readyState)" in myTab
        if loadState is "complete" then exit repeat
      end repeat
    end if
    do JavaScript "location.reload()" in myTab
    repeat 10 times
      delay 1
      set loadState to do JavaScript "String(document.readyState)" in myTab
      if loadState is "complete" then exit repeat
    end repeat
    delay 2
    set r1 to do JavaScript "(function(){var t=String(document.body.innerText);var st=(t.match(/Статус\\n([^\\n]+)/)||[])[1]||'?';var m=t.match(/\"FileURL\":\"([^\"]+)\"/);var tot=(t.match(/\"total\":(\\d+)/)||[])[1]||'?';return 'STATUS='+st+' TOTAL='+tot+' FILE='+(m?m[1]:'none');})()" in myTab
    return r1
  end tell
end run
AS
