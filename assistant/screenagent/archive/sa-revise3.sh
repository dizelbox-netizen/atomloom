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
    set r1 to do JavaScript "(function(){var s=document.querySelector(\"select[name='create_custom_revise[data_source_db]']\");s.value='oms-go-service-kafka-archive';s.dispatchEvent(new Event('change',{bubbles:true}));return 'db-ok';})()" in myTab
    delay 3
    set r2 to do JavaScript "(function(){var s=document.querySelector(\"select[name='create_custom_revise[template]']\");var opts=s.querySelectorAll('option');for(var i=0;i<opts.length;i++){if(opts[i].text.indexOf('kafka-archive')>-1){s.value=opts[i].value;s.dispatchEvent(new Event('change',{bubbles:true}));return 'set:'+opts[i].value;}}return 'notfound';})()" in myTab
    delay 12
    set r3 to do JavaScript "(function(){var t=document.querySelector(\"textarea[name='create_custom_revise[query]']\");var cm=document.querySelector('.CodeMirror');var v=(t&&t.value)||'';if(!v&&cm&&cm.CodeMirror){v=cm.CodeMirror.getValue();}return 'LEN='+(t?t.value.length:'no-ta')+' CM='+(cm?'1':'0')+' Q='+v.substring(0,2000);})()" in myTab
    set r4 to do JavaScript "(function(){var x=new XMLHttpRequest();x.open('GET','/reviseCustomTemplate/131',false);x.send();return x.responseText.substring(0,1500);})()" in myTab
    close myTab
    return r1 & " | " & r2 & linefeed & r3 & linefeed & "AJAX:" & linefeed & r4
  end tell
end run
AS
