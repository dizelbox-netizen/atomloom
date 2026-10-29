#!/usr/bin/env bash
osascript - <<'AS' 2>&1
on run
  tell application "Safari"
    if (count of windows) = 0 then make new document with properties {URL:"about:blank"}
    tell front window
      set myTab to make new tab with properties {URL:"https://admin.t.o3.ru/reviseCustomCreate"}
      set current tab to myTab
    end tell
    repeat 10 times
      delay 1
      set loadState to do JavaScript "String(document.readyState)" in myTab
      if loadState is "complete" then exit repeat
    end repeat
    delay 3
    set jsSetDB to "(function(){var s=document.querySelector(\"select[name='create_custom_revise[data_source_db]']\");s.value='oms-go-service-kafka-archive';s.dispatchEvent(new Event('change',{bubbles:true}));return 'db-ok';})()"
    set r1 to do JavaScript jsSetDB in myTab
    delay 2
    set jsSetTpl to "(function(){var s=document.querySelector(\"select[name='create_custom_revise[template]']\");s.value='131';s.dispatchEvent(new Event('change',{bubbles:true}));return 'tpl-ok';})()"
    set r2 to do JavaScript jsSetTpl in myTab
    delay 4
    set jsReadQ to "(function(){var t=document.querySelector(\"textarea[name='create_custom_revise[query]']\");var cm=document.querySelector('.CodeMirror');var v=(t&&t.value)||'';if(!v&&cm&&cm.CodeMirror){v=cm.CodeMirror.getValue();}return v.substring(0,2000);})()"
    set r3 to do JavaScript jsReadQ in myTab
    close myTab
    return r1 & " | " & r2 & linefeed & r3
  end tell
end run
AS
