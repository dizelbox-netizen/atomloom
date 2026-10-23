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
    delay 3
    set r1 to do JavaScript "(function(){var j=window.jQuery;if(!j)return 'no-jq';j(\"select[name='create_custom_revise[data_source_db]']\").val('oms-go-service-kafka-archive').trigger('change');return 'db-ok';})()" in myTab
    delay 3
    set r2 to do JavaScript "(function(){window.jQuery(\"select[name='create_custom_revise[template]']\").val('131').trigger('change');return 'tpl-ok';})()" in myTab
    delay 8
    set r3 to do JavaScript "(function(){var t=document.querySelector(\"textarea[name='create_custom_revise[query]']\");var cm=document.querySelector('.CodeMirror');var v=(t&&t.value)||'';if(!v&&cm&&cm.CodeMirror){v=cm.CodeMirror.getValue();}return 'LEN='+v.length+' Q='+v.substring(0,2500);})()" in myTab
    close myTab
    return r1 & " | " & r2 & linefeed & r3
  end tell
end run
AS
