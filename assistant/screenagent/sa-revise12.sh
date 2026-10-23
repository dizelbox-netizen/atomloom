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
    set r1 to do JavaScript "(function(){var x=new XMLHttpRequest();x.open('GET','/customQuery/templates',false);x.setRequestHeader('X-Requested-With','XMLHttpRequest');x.send();var d=JSON.parse(x.responseText);var out=[];for(var i=0;i<d.length;i++){if(String(d[i].id)==='131')out.push(JSON.stringify(d[i]));}return out.join('\\n');})()" in myTab
    close myTab
    return r1
  end tell
end run
AS
