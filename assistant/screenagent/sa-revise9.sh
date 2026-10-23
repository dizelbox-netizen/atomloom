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
    set r1 to do JavaScript "(function(){var m=document.querySelector('#custom_query_template_modal_edit');if(!m)return 'no-modal';var tas=m.querySelectorAll('textarea');var out=[];for(var i=0;i<tas.length;i++)out.push(i+':'+(tas[i].name||'')+'='+tas[i].value.substring(0,2500));return out.join('\\n');})()" in myTab
    close myTab
    return r1
  end tell
end run
AS
