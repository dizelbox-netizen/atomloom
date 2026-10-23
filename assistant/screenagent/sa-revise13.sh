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
    set r1 to do JavaScript "(function(){var j=window.jQuery;if(!j)return 'no-jq';j(\"select[name='create_custom_revise[data_source_db]']\").val('oms-go-service-kafka-archive').trigger('change');var rad=document.querySelector(\"input[name='create_custom_revise[source]'][value='archive']\");if(rad)rad.checked=true;var t=document.querySelector(\"textarea[name='create_custom_revise[query]']\");var cms=document.querySelectorAll('.CodeMirror');for(var i=0;i<cms.length;i++){if(cms[i].CodeMirror)cms[i].CodeMirror.toTextArea();}t=document.querySelector(\"textarea[name='create_custom_revise[query]']\");if(!t)return 'no-textarea';t.value=\"select\\n  to_json(updated_at) #>> '{}' as saved_at,\\n  topic,\\n  message\\nfrom %schema%.kafka_arc\\nwhere kafka_key = '39710410862'\\n  and message::json ->> 'entity' = 'posting'\\n  and message::json ->> 'id' = '41214814-0147-1'\\norder by saved_at\";t.setAttribute('data-dirty','true');return 'query-set len='+t.value.length;})()" in myTab
    delay 2
    set r2 to do JavaScript "(function(){var f=document.querySelector('form');if(!f)return 'no-form';f.submit();return 'submitted';})()" in myTab
    delay 8
    set u to URL of myTab
    set r3 to do JavaScript "String(document.title)+' :: '+String(document.body.innerText).substring(0,600)" in myTab
    return r1 & " | " & r2 & linefeed & "URL=" & u & linefeed & r3
  end tell
end run
AS
