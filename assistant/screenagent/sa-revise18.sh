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
    set r1 to do JavaScript "(function(){var j=window.jQuery;if(!j)return 'no-jq';j(\"select[name='create_custom_revise[data_source_db]']\").val('oms-go-service-kafka-archive').trigger('change');var t=document.querySelector(\"textarea[name='create_custom_revise[query]']\");var cms=document.querySelectorAll('.CodeMirror');for(var i=0;i<cms.length;i++){if(cms[i].CodeMirror)cms[i].CodeMirror.toTextArea();}t=document.querySelector(\"textarea[name='create_custom_revise[query]']\");t.value=\"select to_json(updated_at) #>> '{}' as saved_at, topic, message from %schema%.kafka_arc where kafka_key = '39710410862' and message::json ->> 'entity' = 'posting' and message::json ->> 'id' = '49606500862' order by saved_at\";t.setAttribute('data-dirty','true');f=document.querySelector('form');f.submit();return 'submitted';})()" in myTab
    delay 8
    set u to URL of myTab
    return r1 & " URL=" & u
  end tell
end run
AS
