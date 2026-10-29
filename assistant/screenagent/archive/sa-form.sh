#!/usr/bin/env bash
osascript - "$1" <<'AS' 2>&1
on run argv
  set theURL to item 1 of argv
  tell application "Safari"
    if (count of windows) = 0 then make new document with properties {URL:"about:blank"}
    tell front window
      set myTab to make new tab with properties {URL:theURL}
      set current tab to myTab
    end tell
    repeat 10 times
      delay 1
      set loadState to do JavaScript "String(document.readyState)" in myTab
      if loadState is "complete" then exit repeat
    end repeat
    delay 3
    set js to "(function(){var out=[];document.querySelectorAll('form input,form select,form textarea,form button').forEach(function(el,i){out.push(i+' '+el.tagName+' name='+(el.name||'')+' type='+(el.type||'')+' val='+String(el.value||'').substring(0,40));});var cm=document.querySelectorAll('.CodeMirror');out.push('CODEMIRROR='+cm.length);return out.join(String.fromCharCode(10)).substring(0,2500);})()"
    set r to do JavaScript js in myTab
    return "TAB_OK " & r
  end tell
end run
AS
