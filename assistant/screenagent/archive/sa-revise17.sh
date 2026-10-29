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
    set r1 to do JavaScript "(function(){var t=String(document.body.innerText);var i=t.indexOf('Текст ошибки');return t.substring(0,300)+' ::: ERRORS: '+t.substring(i,i+1200);})()" in myTab
    return r1
  end tell
end run
AS
