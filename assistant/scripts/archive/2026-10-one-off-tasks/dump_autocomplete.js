JSON.stringify(
  Array.from(document.querySelectorAll('[class*="popup"], [class*="menu"], [class*="listbox"], [class*="list"], [role="listbox"], [role="option"]')).map(m=>(
    {cls:String(m.className).slice(0,60), text:(m.innerText||'').trim().slice(0,120)}
  )).filter(x=>x.text).slice(0,15)
)
