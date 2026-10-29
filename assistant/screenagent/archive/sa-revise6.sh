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
    set r1 to do JavaScript "(function(){var tk=(document.querySelector(\"input[name='create_custom_revise[_token]']\")||{}).value||'';var x=new XMLHttpRequest();x.open('POST','/customQuery/template/131',false);x.setRequestHeader('X-Requested-With','XMLHttpRequest');x.setRequestHeader('Content-Type','application/x-www-form-urlencoded');x.send('_token='+encodeURIComponent(tk));return 'ST='+x.status+' B='+x.responseText.substring(0,3000);})()" in myTab
    close myTab
    return r1
  end tell
end run
AS
