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
    set r1 to do JavaScript "(function(){var x=new XMLHttpRequest();x.open('GET','/assets/js/theme.js?hash=61fcfdd147adab8c211677c0e36705b2',false);x.send();var t=x.responseText;var i=t.indexOf('customQuery');return 'ST='+x.status+' LEN='+t.length+' i='+i+' :: '+t.substring(Math.max(0,i-1500),i+2500);})()" in myTab
    close myTab
    return r1
  end tell
end run
AS
