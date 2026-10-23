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
    set r0 to do JavaScript "(function(){var scripts=document.querySelectorAll('script');var out=[];for(var i=0;i<scripts.length;i++){var t=scripts[i].src||'';if(t)out.push('SRC '+t);}var inl=document.body.innerHTML.match(/template[^<>]{0,200}/ig)||[];return out.join('\\n').substring(0,800)+'\\nINLINE_MATCHES:\\n'+inl.slice(0,15).join('\\n---\\n').substring(0,1500);})()" in myTab
    close myTab
    return r0
  end tell
end run
AS
